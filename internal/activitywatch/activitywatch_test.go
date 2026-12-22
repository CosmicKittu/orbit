package activitywatch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

var noon = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

// SAMPLE DATA in the shape ActivityWatch's REST API returns.
type fake struct {
	windows, idle []map[string]any
	down          bool
}

func at(minute int) string {
	return noon.Add(time.Duration(minute) * time.Minute).Format(time.RFC3339Nano)
}

func window(minute int, minutes float64, app, title string) map[string]any {
	return map[string]any{"id": minute, "timestamp": at(minute), "duration": minutes * 60, "data": map[string]any{"app": app, "title": title}}
}

func status(minute int, minutes float64, s string) map[string]any {
	return map[string]any{"id": minute, "timestamp": at(minute), "duration": minutes * 60, "data": map[string]any{"status": s}}
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case f.down:
		http.Error(w, "down", http.StatusInternalServerError)
	case r.URL.Path == "/api/0/buckets/":
		json.NewEncoder(w).Encode(map[string]any{
			"aw-watcher-window_box": map[string]any{"id": "aw-watcher-window_box", "type": "currentwindow"},
			"aw-watcher-afk_box":    map[string]any{"id": "aw-watcher-afk_box", "type": "afkstatus"},
		})
	case strings.HasPrefix(r.URL.Path, "/api/0/buckets/"):
		list := f.windows
		if strings.Contains(r.URL.Path, "afk") {
			list = f.idle
		}
		from, _ := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
		to, _ := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
		out := []map[string]any{}
		for _, e := range list {
			t, _ := time.Parse(time.RFC3339Nano, e["timestamp"].(string))
			if t.Add(time.Duration(e["duration"].(float64)*float64(time.Second))).After(from) && t.Before(to) {
				out = append(out, e)
			}
		}
		json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

func setup(t *testing.T, f *fake, now time.Time) (*Client, *sqlite.Store, core.Project) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	p, err := store.CreateProject(ctx, core.Project{Name: "tasklane-api"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := New(store, time.UTC)
	c.URL, c.Clock = srv.URL, func() time.Time { return now }
	return c, store, p
}

// used returns seconds per "App" or "App@project".
func used(t *testing.T, s *sqlite.Store) map[string]int {
	t.Helper()
	events, err := s.Events(context.Background(), noon.AddDate(0, 0, -30), noon.AddDate(0, 0, 30), nil, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, e := range events {
		var u Use
		json.Unmarshal(e.Payload, &u)
		k := e.Title
		if e.ProjectID != nil {
			k += "@" + e.ProjectName
		}
		out[k] += u.Seconds
	}
	return out
}

func TestCountsOnlyTimeSpentPresent(t *testing.T) {
	f := &fake{
		windows: []map[string]any{
			window(0, 30, "code", "session.go - tasklane-api - Visual Studio Code"),
			window(30, 20, "firefox", "tasklane-api docs — Mozilla Firefox"),
			window(50, 5, "firefox", "secret — Mozilla Firefox Private Browsing"),
			window(55, 0.5, "org.kde.dolphin", "Home"),
			window(56, 20, "org.keepassxc.KeePassXC", "vault"),
		},
		idle: []map[string]any{status(0, 20, "not-afk"), status(20, 10, "afk"), status(30, 60, "not-afk")},
	}
	c, store, _ := setup(t, f, noon.Add(90*time.Minute))
	set, _ := store.Settings(context.Background())
	set.ExcludedApps = []string{"org.keepassxc.KeePassXC"}
	store.SaveSettings(context.Background(), set)
	for range 2 { // a second sync must not add anything
		if err := c.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if s := c.Status(); !s.OK {
		t.Fatalf("status: %+v", s)
	}
	got := used(t, store)
	want := map[string]int{"VS Code@tasklane-api": 20 * 60, "Firefox": 20 * 60}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %d s, want %d s", k, got[k], v)
		}
	}
	raw, _ := store.Events(context.Background(), noon.AddDate(0, 0, -1), noon.AddDate(0, 0, 1), nil, 100)
	all, _ := json.Marshal(raw)
	if strings.Contains(string(all), "session.go") || strings.Contains(string(all), "docs") {
		t.Error("a window title was stored")
	}
}

func TestPausedTimeIsNeverReadLater(t *testing.T) {
	f := &fake{windows: []map[string]any{window(0, 55, "code", "x")}, idle: []map[string]any{status(0, 55, "not-afk")}}
	now := noon.Add(10 * time.Minute)
	c, store, _ := setup(t, f, now)
	c.Clock = func() time.Time { return now }
	ctx := context.Background()
	c.Sync(ctx)
	set, _ := store.Settings(ctx)
	until := noon.Add(40 * time.Minute)
	set.PausedUntil = &until
	store.SaveSettings(ctx, set)
	now = noon.Add(39 * time.Minute)
	c.Sync(ctx)
	now = noon.Add(50 * time.Minute)
	c.Sync(ctx)
	if got := used(t, store)["VS Code"]; got != (10+11)*60 {
		t.Errorf("got %d minutes, want 21", got/60)
	}
}

func TestMissingActivityWatchIsNotAnError(t *testing.T) {
	c, _, _ := setup(t, &fake{}, noon)
	c.URL = "http://127.0.0.1:1"
	if err := c.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(); s.Enabled || s.Message == "" {
		t.Errorf("status: %+v", s)
	}
}

func TestNames(t *testing.T) {
	for app, want := range map[string][2]string{
		"org.kde.konsole": {"Konsole", "coding"}, "code": {"VS Code", "coding"}, "firefox": {"Firefox", "browsing"},
		"jetbrains-goland": {"Jetbrains goland", "coding"}, "spotify": {"Spotify", "other"}, "google-chrome": {"Google chrome", "browsing"},
	} {
		if n, c := Name(app), Category(app); n != want[0] || c != want[1] {
			t.Errorf("%s: got %q %q", app, n, c)
		}
	}
	if hasWord("tasklane-api-old - code", "tasklane-api") || !hasWord("main.go - orbit - code", "orbit") {
		t.Error("whole names only")
	}
}
