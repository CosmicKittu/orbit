// Package activitywatch turns what ActivityWatch recorded on this computer
// into time spent per application and project.
//
// Window titles can hold private things, so they are only read to recognise a
// project and are never stored.
package activitywatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"orbit/internal/core"
	"orbit/internal/source"
)

const (
	Source    = "activitywatch"
	catchUp   = 14 * 24 * time.Hour // how far back the first sync looks
	chunk     = 6 * time.Hour       // how much is asked for at once
	minUse    = time.Minute         // shorter glances are noise
	watermark = "activitywatch"
	floorKey  = "activitywatch from"
)

type Store interface {
	core.ProjectStore
	core.RepositoryStore
	core.SettingsStore
	core.StateStore
	PutEvents(ctx context.Context, events []core.Event) error
}

type Client struct {
	source.Tracker
	URL   string
	Store Store
	Loc   *time.Location
	Clock func() time.Time
	HTTP  *http.Client
}

func New(store Store, loc *time.Location) *Client {
	return &Client{URL: "http://127.0.0.1:5600", Store: store, Loc: loc, Clock: time.Now, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

type bucket struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type event struct {
	Timestamp time.Time `json:"timestamp"`
	Duration  float64   `json:"duration"`
	Data      struct {
		App    string `json:"app"`
		Title  string `json:"title"`
		Status string `json:"status"`
	} `json:"data"`
}

func (e event) end() time.Time {
	return e.Timestamp.Add(time.Duration(e.Duration * float64(time.Second)))
}

var errDown = errors.New("ActivityWatch isn't running")

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+"/api/0"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errDown
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("ActivityWatch answered with status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(out); err != nil {
		return errors.New("ActivityWatch's answer can't be read")
	}
	return nil
}

// Sync reads everything since the last time. The current hour is read again,
// because it isn't over.
func (c *Client) Sync(ctx context.Context) error {
	set, err := c.Store.Settings(ctx)
	if err != nil {
		return err
	}
	switch {
	case !set.AppTracking:
		c.Off("Turned off in Settings.")
		return nil
	case set.Paused(c.Clock()):
		c.Off("Tracking is paused.")
		return c.Forget(ctx)
	}
	if err := c.sync(ctx, set); err != nil {
		switch {
		case ctx.Err() != nil:
		case errors.Is(err, errDown):
			c.Off("ActivityWatch isn't running, so Orbit only sees your Git work. See the setup guide to install it.")
		default:
			c.Problem(err.Error())
		}
	}
	return nil
}

// Forget makes sure nothing before this moment is read later. It is called
// during a pause and at its end.
func (c *Client) Forget(ctx context.Context) error {
	return c.Store.SetState(ctx, floorKey, c.Clock().UTC().Format(time.RFC3339))
}

func (c *Client) state(ctx context.Context, key string) (time.Time, error) {
	raw, err := c.Store.State(ctx, key)
	at, _ := time.Parse(time.RFC3339, raw) // zero when never set
	return at, err
}

func (c *Client) sync(ctx context.Context, set core.Settings) error {
	var all map[string]bucket
	if err := c.get(ctx, "/buckets/", &all); err != nil {
		return err
	}
	var windows, idle []string
	for id, b := range all {
		if b.ID == "" {
			b.ID = id
		}
		switch b.Type {
		case "currentwindow":
			windows = append(windows, b.ID)
		case "afkstatus":
			idle = append(idle, b.ID)
		}
	}
	if len(windows) == 0 {
		c.Problem("ActivityWatch is running but doesn't see any windows. On Wayland it needs awatcher.")
		return nil
	}
	if len(idle) == 0 {
		c.Problem("ActivityWatch doesn't report when you are away, so Orbit can't tell real use from an open window.")
		return nil
	}
	match, err := c.matcher(ctx)
	if err != nil {
		return err
	}
	now := c.Clock()
	from := now.Add(-catchUp)
	last, err := c.state(ctx, watermark)
	if err != nil {
		return err
	}
	floor, err := c.state(ctx, floorKey)
	if err != nil {
		return err
	}
	from = later(later(from, last).Truncate(time.Hour), floor)
	for start := from; start.Before(now); {
		end := earlier(start.Truncate(time.Hour).Add(chunk), now)
		w, err := c.events(ctx, windows, start, end)
		if err != nil {
			return err
		}
		a, err := c.events(ctx, idle, start, end)
		if err != nil {
			return err
		}
		if err := c.Store.PutEvents(ctx, usage(w, a, floor, start, end, set.ExcludedApps, match)); err != nil {
			return err
		}
		if err := c.Store.SetState(ctx, watermark, end.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		start = end
	}
	c.Good(now, "")
	return nil
}

func (c *Client) events(ctx context.Context, buckets []string, from, to time.Time) ([]event, error) {
	var out []event
	q := url.Values{"start": {from.UTC().Format(time.RFC3339)}, "end": {to.UTC().Format(time.RFC3339)}, "limit": {"-1"}}
	for _, b := range buckets {
		var got []event
		if err := c.get(ctx, "/buckets/"+url.PathEscape(b)+"/events?"+q.Encode(), &got); err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	slices.SortFunc(out, func(a, b event) int { return a.Timestamp.Compare(b.Timestamp) })
	return out, nil
}

type span struct{ from, to time.Time }

// present returns when someone was at the computer, merged and in order.
func present(events []event) []span {
	var out []span
	for _, e := range events {
		if e.Data.Status != "not-afk" || e.Duration <= 0 {
			continue
		}
		if n := len(out); n > 0 && !e.Timestamp.After(out[n-1].to) {
			if e.end().After(out[n-1].to) {
				out[n-1].to = e.end()
			}
			continue
		}
		out = append(out, span{e.Timestamp, e.end()})
	}
	return out
}

// Use is stored with each event.
type Use struct {
	Seconds  int    `json:"seconds"`
	Category string `json:"category"` // coding | browsing | other
}

// usage adds up time per hour, application and project. One row per hour keeps
// repeated syncs idempotent and the database small.
func usage(windows, idle []event, floor, from, to time.Time, excluded []string, match func(app, title string) *string) []core.Event {
	active := present(idle)
	type key struct {
		hour    time.Time
		app, id string
	}
	type total struct {
		first, last time.Time
		used        time.Duration
	}
	sums := map[key]*total{}
	for i, w := range windows {
		app := strings.TrimSpace(w.Data.App)
		if app == "" || private(w.Data.Title) || slices.ContainsFunc(excluded, func(x string) bool { return strings.EqualFold(x, app) }) {
			continue
		}
		s := span{w.Timestamp, w.end()}
		if i+1 < len(windows) && windows[i+1].Timestamp.Before(s.to) {
			s.to = windows[i+1].Timestamp // two watchers must not count the same minute twice
		}
		if s.from.Before(from) {
			s.from = from
		}
		if s.to.After(to) {
			s.to = to
		}
		id := ""
		if p := match(app, w.Data.Title); p != nil {
			id = *p
		}
		for _, a := range active {
			lo, hi := later(s.from, a.from), earlier(s.to, a.to)
			for lo.Before(hi) {
				hour := lo.Truncate(time.Hour)
				stop := earlier(hi, hour.Add(time.Hour))
				k := key{later(hour, floor), app, id} // after a pause, the hour starts a new row
				t := sums[k]
				if t == nil {
					t = &total{first: lo}
					sums[k] = t
				}
				t.used += stop.Sub(lo)
				t.last = later(t.last, stop)
				lo = stop
			}
		}
	}
	var out []core.Event
	for k, t := range sums {
		if t.used < minUse {
			continue
		}
		payload, _ := json.Marshal(Use{Seconds: int(t.used.Seconds()), Category: Category(k.app)})
		e := core.Event{Source: Source, Kind: "app_used", ExternalID: k.hour.UTC().Format("2006-01-02T15:04") + "|" + k.app + "|" + k.id,
			OccurredAt: t.first.UTC(), Title: Name(k.app), Payload: payload}
		last := t.last.UTC()
		e.EndedAt = &last
		if k.id != "" {
			id := k.id
			e.ProjectID = &id
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b core.Event) int { return a.OccurredAt.Compare(b.OccurredAt) })
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func private(title string) bool {
	t := strings.ToLower(title)
	return strings.Contains(t, "private browsing") || strings.Contains(t, "incognito") || strings.Contains(t, "inprivate") || strings.Contains(t, "(private)")
}

var (
	coding = []string{"code", "vscode", "codium", "vscodium", "cursor", "zed", "kate", "kwrite", "jetbrains", "idea", "goland", "pycharm", "clion", "webstorm", "rider",
		"android-studio", "studio", "nvim", "neovim", "vim", "emacs", "sublime_text", "helix", "lapce", "konsole", "kitty", "alacritty", "ghostty", "foot", "wezterm", "gnome-terminal", "ptyxis", "xterm", "yakuake", "terminal", "qtcreator", "kdevelop", "arduino"}
	browsers = []string{"firefox", "chromium", "chrome", "brave", "vivaldi", "librewolf", "zen", "opera", "edge", "falkon", "epiphany", "floorp", "waterfox", "tor", "cachy-browser"}
)

// Category sorts an application id such as "org.kde.konsole".
func Category(app string) string {
	parts := strings.FieldsFunc(strings.ToLower(app), func(r rune) bool { return !unicode.IsLetter(r) && r != '_' })
	has := func(list []string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return slices.Contains(list, p) }) || slices.Contains(list, strings.ToLower(app))
	}
	switch {
	case has(browsers): // first, because of names such as "google-chrome-code"
		return "browsing"
	case has(coding):
		return "coding"
	}
	return "other"
}

// Name makes an application id readable: "org.kde.konsole" becomes "Konsole".
func Name(app string) string {
	n := app
	if strings.Count(n, ".") >= 2 && !strings.Contains(n, " ") {
		n = n[strings.LastIndex(n, ".")+1:]
	}
	n = strings.ReplaceAll(strings.ReplaceAll(n, "-", " "), "_", " ")
	if strings.EqualFold(n, "code") {
		return "VS Code"
	}
	r := []rune(n)
	if len(r) == 0 {
		return app
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// matcher recognises a project by its name or folder in a window title.
// Browsers are left out: a page that mentions a project is not work on it.
func (c *Client) matcher(ctx context.Context) (func(app, title string) *string, error) {
	projects, err := c.Store.Projects(ctx)
	if err != nil {
		return nil, err
	}
	repos, err := c.Store.Repositories(ctx)
	if err != nil {
		return nil, err
	}
	type name struct {
		text string
		id   string
	}
	var names []name
	add := func(text, id string) {
		if text = strings.ToLower(text); len(text) >= 3 {
			names = append(names, name{text, id})
		}
	}
	for _, r := range repos {
		if r.ProjectID != nil && !r.Ignored {
			add(r.Name, *r.ProjectID)
		}
	}
	for _, p := range projects {
		if p.State != core.Completed {
			add(p.Name, p.ID)
		}
	}
	slices.SortStableFunc(names, func(a, b name) int { return len(b.text) - len(a.text) })
	return func(app, title string) *string {
		if Category(app) != "coding" {
			return nil
		}
		title = strings.ToLower(title)
		for _, n := range names {
			if hasWord(title, n.text) {
				return &n.id
			}
		}
		return nil
	}, nil
}

func hasWord(s, word string) bool {
	part := func(r byte) bool {
		return r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
	}
	for i := 0; ; {
		at := strings.Index(s[i:], word)
		if at < 0 {
			return false
		}
		at += i
		end := at + len(word)
		if (at == 0 || !part(s[at-1])) && (end == len(s) || !part(s[end])) {
			return true
		}
		i = at + 1
	}
}
