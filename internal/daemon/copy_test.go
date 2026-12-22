package daemon

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/mirror"
	"orbit/internal/store/sqlite"
)

// memory stands in for PostgreSQL. ORBIT_TEST_POSTGRES runs the same test
// against a real one.
type memory struct {
	snapshot []byte
	at       time.Time
	thoughts map[string][]byte
}

func (m *memory) Save(_ context.Context, s []byte, at time.Time) error {
	m.snapshot, m.at = s, at
	return nil
}
func (m *memory) Load(context.Context) ([]byte, time.Time, error) { return m.snapshot, m.at, nil }
func (m *memory) AddThought(_ context.Context, id string, s []byte) error {
	m.thoughts[id] = s
	return nil
}
func (m *memory) Thoughts(context.Context) (map[string][]byte, error) {
	return maps.Clone(m.thoughts), nil
}
func (m *memory) Forget(_ context.Context, ids []string) error {
	for _, id := range ids {
		delete(m.thoughts, id)
	}
	return nil
}
func (m *memory) Clear(context.Context) error {
	m.snapshot, m.thoughts = nil, map[string][]byte{}
	return nil
}

const password = "a long sample password"

func TestCopy(t *testing.T) {
	ctx := context.Background()
	var storage mirror.Storage = &memory{thoughts: map[string][]byte{}}
	if u := os.Getenv("ORBIT_TEST_POSTGRES"); u != "" {
		pg, err := mirror.OpenPostgres(ctx, u)
		if err != nil {
			t.Fatal(err)
		}
		defer pg.Close()
		if err := pg.Clear(ctx); err != nil {
			t.Fatal(err)
		}
		storage = pg
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key := mirror.NewKey()
	serve := func(key string) *httptest.Server {
		s := &mirror.Server{Key: key, Password: password, Storage: storage, Log: slog.New(slog.DiscardHandler), Dir: t.TempDir(),
			Open: func(ctx context.Context, path string, at time.Time, loc *time.Location) (mirror.View, error) {
				return openView(ctx, path, at, loc, "test", slog.New(slog.DiscardHandler))
			}}
		must(s.Start(ctx))
		h := httptest.NewTLSServer(s.Handler())
		t.Cleanup(h.Close)
		return h
	}
	web := serve(key)
	browser := func(s *httptest.Server) *http.Client {
		c := s.Client()
		c.Jar, _ = cookiejar.New(nil)
		return c
	}
	ask := func(c *http.Client, method, link, body string) (int, string) {
		t.Helper()
		r, _ := http.NewRequest(method, link, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		res, err := c.Do(r)
		must(err)
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(raw)
	}

	// The laptop.
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	must(err)
	defer store.Close()
	_, err = store.CreateTask(ctx, core.Task{Title: "Write the lab report"})
	must(err)
	_, err = store.AddDevice(ctx, "Phone", "phone", "secret-token-hash")
	must(err)
	set, err := store.Settings(ctx)
	must(err)
	set.GitEmails = []string{"me@private.example"}
	set.CopyURL = web.URL
	must(store.SaveSettings(ctx, set))
	laptop := mirror.NewClient(store, func() string { return key }, time.UTC, t.TempDir())
	laptop.UseHTTP(web.Client())

	c := browser(web)
	for _, path := range []string{"/api/v1/tasks", "/api/v1/export", "/api/device/v1/context"} {
		if code, _ := ask(c, "GET", web.URL+path, ""); code != 401 {
			t.Errorf("%s without signing in: %d", path, code)
		}
	}
	if code, _ := ask(c, "GET", web.URL+"/copy/v1/thoughts", ""); code != 401 {
		t.Error("the laptop's door is open:", code)
	}
	if res, err := c.PostForm(web.URL+"/login", url.Values{"password": {"wrong"}}); err != nil || res.StatusCode != 401 {
		t.Error("a wrong password:", res, err)
	}
	res, err := c.PostForm(web.URL+"/login", url.Values{"password": {password}})
	must(err)
	if raw, _ := io.ReadAll(res.Body); !strings.Contains(string(raw), "Nothing has arrived") {
		t.Errorf("before the first copy: %s", raw)
	}

	must(laptop.Sync(ctx))
	if h := laptop.Status(); !h.OK {
		t.Fatal(h.Message)
	}
	if code, body := ask(c, "GET", web.URL+"/api/v1/tasks", ""); code != 200 || !strings.Contains(body, "Write the lab report") {
		t.Fatal("reading:", code, body)
	}
	_, export := ask(c, "GET", web.URL+"/api/v1/export", "")
	_, settings := ask(c, "GET", web.URL+"/api/v1/settings", "")
	_, devices := ask(c, "GET", web.URL+"/api/v1/devices", "")
	if strings.Contains(export+settings, "private.example") || strings.Contains(devices, "Phone") {
		t.Error("the copy has something it should not have")
	}
	for _, x := range [][2]string{{"POST", "/api/v1/tasks"}, {"PATCH", "/api/v1/settings"}, {"POST", "/api/v1/wipe"}, {"GET", "/api/v1/ai/models"}, {"POST", "/api/v1/copy/key"}} {
		if code, _ := ask(c, x[0], web.URL+x[1], `{}`); code != 403 {
			t.Errorf("%s %s on the copy: %d", x[0], x[1], code)
		}
	}

	// A thought typed on the copy survives a restart and comes home once.
	if code, body := ask(c, "POST", web.URL+"/api/v1/captures", `{"body":"Buy a notebook tomorrow"}`); code != 200 || !strings.Contains(body, "Buy a notebook") {
		t.Fatal("saving a thought:", code, body)
	}
	kept, _, err := storage.Load(ctx)
	must(err)
	thoughts, err := storage.Thoughts(ctx)
	must(err)
	for _, sealed := range thoughts {
		kept = append(kept, sealed...)
	}
	if strings.Contains(string(kept), "notebook") || strings.Contains(string(kept), "SQLite format") {
		t.Error("the database provider could read it")
	}
	again := serve(key)
	c2 := browser(again)
	_, err = c2.PostForm(again.URL+"/login", url.Values{"password": {password}})
	must(err)
	if _, body := ask(c2, "GET", again.URL+"/api/v1/captures", ""); !strings.Contains(body, "Buy a notebook") {
		t.Error("after a restart the thought is gone:", body)
	}
	for range 2 {
		must(laptop.Sync(ctx))
	}
	list, err := store.Captures(ctx, false, 10)
	must(err)
	if len(list) != 1 || list[0].Body != "Buy a notebook tomorrow" {
		t.Errorf("on the laptop: %+v", list)
	}
	if left, _ := storage.Thoughts(ctx); len(left) != 0 {
		t.Error("still waiting:", len(left))
	}

	// Another key gets nothing, and another password ends no session silently.
	stranger := mirror.NewClient(store, mirror.NewKey, time.UTC, t.TempDir())
	stranger.UseHTTP(web.Client())
	must(stranger.Sync(ctx))
	if h := stranger.Status(); h.OK || !strings.Contains(h.Message, "another key") {
		t.Errorf("another key: %+v", h)
	}
	must(laptop.Erase(ctx))
	if s, _, _ := storage.Load(ctx); s != nil {
		t.Error("the copy is still stored")
	}
	if _, body := ask(c, "GET", web.URL+"/api/v1/tasks", ""); strings.Contains(body, "lab report") {
		t.Error("the copy still answers")
	}
	for range 12 {
		res, err = c.PostForm(web.URL+"/login", url.Values{"password": {"guess"}})
		must(err)
	}
	if res.StatusCode != 429 {
		t.Error("guessing goes on for ever:", res.StatusCode)
	}
}

func TestCopyNeedsGoodSecrets(t *testing.T) {
	for _, s := range []*mirror.Server{{Key: "short", Password: password}, {Key: mirror.NewKey(), Password: "short"}} {
		if s.Start(context.Background()) == nil {
			t.Error("started with weak secrets")
		}
	}
	for _, u := range []string{"http://my-orbit.example", "ftp://x", "https://me:pw@x.example", "x"} {
		if _, err := mirror.CheckURL(u); err == nil {
			t.Error("accepted", u)
		}
	}
}
