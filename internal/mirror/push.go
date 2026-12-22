package mirror

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"orbit/internal/capture"
	"orbit/internal/core"
	"orbit/internal/source"
)

type LaptopStore interface {
	Settings(ctx context.Context) (core.Settings, error)
	AddCapture(ctx context.Context, c core.Capture) (core.Capture, error)
	CopyForServer(ctx context.Context, path string) error
}

// Client runs on the laptop.
type Client struct {
	source.Tracker
	Store LaptopStore
	Key   func() string
	Loc   *time.Location
	Dir   string // for the temporary file
	http  *http.Client
}

func NewClient(store LaptopStore, key func() string, loc *time.Location, dir string) *Client {
	c := &Client{Store: store, Key: key, Loc: loc, Dir: dir, http: &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	c.Off("Not set up.")
	return c
}

// UseHTTP replaces the connection, for tests.
func (c *Client) UseHTTP(h *http.Client) { c.http = h }

// CheckURL accepts only encrypted addresses, except on this computer.
func CheckURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return "", core.InvalidError("Write the address like https://my-orbit.onrender.com.")
	}
	return u.Scheme + "://" + u.Host, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// Erase deletes everything on the copy. It does nothing when there is none.
func (c *Client) Erase(ctx context.Context) error {
	set, err := c.Store.Settings(ctx)
	if err != nil {
		return err
	}
	key := c.Key()
	if set.CopyURL == "" || key == "" {
		return nil
	}
	if err := c.call(ctx, "DELETE", set.CopyURL+"/copy/v1/copy", key, nil, nil, nil); err != nil {
		return core.InvalidError("The copy on the web was not deleted. " + err.Error() + " To go on without it, remove its address first.")
	}
	return nil
}

// Sync brings home what was typed on the copy, then replaces the copy.
func (c *Client) Sync(ctx context.Context) error {
	set, err := c.Store.Settings(ctx)
	if err != nil {
		return err
	}
	key := c.Key()
	if set.CopyURL == "" || key == "" {
		c.Off("Not set up.")
		return nil
	}
	if err := c.sync(ctx, set.CopyURL, key); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.Problem(err.Error())
		return nil // shown on the Integrations page
	}
	c.Good(time.Now(), "")
	return nil
}

func (c *Client) sync(ctx context.Context, base, key string) error {
	var waiting []Thought
	if err := c.call(ctx, "GET", base+"/copy/v1/thoughts", key, nil, nil, &waiting); err != nil {
		return err
	}
	got := []string{}
	for _, t := range waiting {
		if strings.TrimSpace(t.Body) != "" {
			_, err := c.Store.AddCapture(ctx, core.Capture{ID: t.ID, Body: t.Body, Source: "web", CreatedAt: t.At, Suggestions: capture.Suggest(t.Body, t.At.In(c.Loc))})
			if err != nil {
				return err
			}
		}
		got = append(got, t.ID)
	}

	dir, err := os.MkdirTemp(c.Dir, "copy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "copy.db")
	if err := c.Store.CopyForServer(ctx, path); err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	z := gzip.NewWriter(&body)
	z.Write(raw)
	if err := z.Close(); err != nil {
		return err
	}
	_, offset := time.Now().In(c.Loc).Zone()
	ids, _ := json.Marshal(got)
	return c.call(ctx, "POST", base+"/copy/v1/push", key, &body, map[string]string{"X-Orbit-Offset": strconv.Itoa(offset), "X-Orbit-Got": string(ids)}, nil)
}

func (c *Client) call(ctx context.Context, method, target, key string, body io.Reader, headers map[string]string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+pushToken(key))
	req.Header.Set("Content-Type", "application/octet-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return errors.New("Your copy can't be reached. It may be waking up, so Orbit tries again soon.")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errors.New("Your copy has another key. Put the key from here into ORBIT_COPY_KEY there.")
	case res.StatusCode >= 300:
		return fmt.Errorf("Your copy answered with an error (%d). Look at its log.", res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 20<<20)).Decode(out); err != nil {
		return errors.New("Something else than Orbit answers at that address.")
	}
	return nil
}
