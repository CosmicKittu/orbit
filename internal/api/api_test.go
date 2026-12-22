package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/brief"
	"orbit/internal/gitwatch"
	"orbit/internal/schedule"
	"orbit/internal/store/sqlite"
)

type server struct {
	t *testing.T
	h http.Handler
}

func start(t *testing.T) *server {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	log := slog.New(slog.DiscardHandler)
	a := &API{Store: store, Brief: brief.New(store, time.UTC), Watcher: gitwatch.New(store, log), Scheduler: schedule.New(log), Log: log, Version: "test"}
	return &server{t, a.Handler(http.NotFoundHandler())}
}

func (s *server) raw(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:4747"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

// call expects a status and returns the decoded body.
func (s *server) call(want int, method, path, body string) map[string]any {
	s.t.Helper()
	w := s.raw(method, "/api/v1"+path, body, nil)
	if w.Code != want {
		s.t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
	}
	out := map[string]any{}
	if strings.HasPrefix(w.Body.String(), "[") {
		var list []any
		json.Unmarshal(w.Body.Bytes(), &list)
		out["list"] = list
	} else {
		json.Unmarshal(w.Body.Bytes(), &out)
	}
	return out
}

func TestOtherWebsitesAreKeptOut(t *testing.T) {
	s := start(t)
	body := `{"title":"x"}`
	for name, h := range map[string]map[string]string{
		"rebound host":    {"Host": "evil.example"},
		"rebound port":    {"Host": "evil.example:4747"},
		"foreign origin":  {"Origin": "https://evil.example"},
		"cross-site":      {"Sec-Fetch-Site": "cross-site"},
		"other localhost": {"Origin": "http://localhost:3000"},
	} {
		if w := s.raw("POST", "/api/v1/tasks", body, h); w.Code != http.StatusForbidden {
			t.Errorf("%s: got %d", name, w.Code)
		}
	}
	if w := s.raw("GET", "/api/v1/home", "", map[string]string{"Host": "evil.example"}); w.Code != http.StatusForbidden {
		t.Errorf("reading through a rebound host: got %d", w.Code)
	}
	if w := s.raw("POST", "/api/v1/tasks", body, map[string]string{"Content-Type": "text/plain"}); w.Code != http.StatusBadRequest {
		t.Errorf("form-like body: got %d", w.Code)
	}
	if w := s.raw("GET", "/api/v1/home", "", nil); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("no other origin may read answers")
	}
	for _, host := range []string{"localhost:4747", "127.0.0.1:4747", "[::1]:4747"} {
		if w := s.raw("POST", "/api/v1/tasks", body, map[string]string{"Host": host, "Origin": "http://" + host}); w.Code != http.StatusOK {
			t.Errorf("%s: got %d", host, w.Code)
		}
	}
}

func TestADayWithOrbit(t *testing.T) {
	s := start(t)
	if a := s.call(200, "GET", "/now", ""); a["action"] != nil {
		t.Fatalf("a new Orbit has nothing to recommend, got %v", a)
	}
	home := s.call(200, "GET", "/home", "")
	for _, k := range []string{"wins", "remember", "projects", "timeline"} {
		if _, ok := home[k].([]any); !ok {
			t.Errorf("%s should be an empty list, got %v", k, home[k])
		}
	}

	id := "0198c1de-0000-7000-8000-000000000001"
	for range 2 { // the browser retries after losing the first answer
		s.call(200, "POST", "/captures", `{"id":"`+id+`","body":"Fix login tomorrow. Maybe learn Rust."}`)
	}
	list := s.call(200, "GET", "/captures?pending=true", "")["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("want one capture, got %d", len(list))
	}
	first := list[0].(map[string]any)["suggestions"].([]any)[0].(map[string]any)

	project := s.call(200, "POST", "/projects", `{"name":"API"}`)["id"].(string)
	s.call(200, "POST", "/suggestions/"+first["id"].(string)+"/accept", `{"project_id":"`+project+`"}`)
	action := s.call(200, "GET", "/now", "")["action"].(map[string]any)
	if action["title"] != "Fix login" || action["project_name"] != "API" {
		t.Fatalf("got %v", action)
	}
	key := action["key"].(string)
	started := s.call(200, "POST", "/now/feedback", `{"key":"`+key+`","response":"start"}`)["action"].(map[string]any)
	if started["started_at"] == nil {
		t.Error("the started time is missing")
	}
	s.call(200, "POST", "/now/feedback", `{"key":"`+key+`","response":"done"}`)

	m := s.call(200, "POST", "/projects/"+project+"/milestones", `{"title":"Login works"}`)["id"].(string)
	s.call(200, "PATCH", "/milestones/"+m, `{"completed":true}`)
	home = s.call(200, "GET", "/home", "")
	today := home["today"].(map[string]any)
	if today["tasks"] != 1.0 || today["milestones"] != 1.0 || today["commits"] != 0.0 {
		t.Errorf("today: %v", today)
	}
	if n := len(home["wins"].([]any)); n != 2 {
		t.Errorf("%d wins, want the task and the milestone", n)
	}
	detail := s.call(200, "GET", "/projects/"+project, "")
	if detail["project"].(map[string]any)["progress"] != 100.0 {
		t.Errorf("project: %v", detail["project"])
	}
	export := s.call(200, "GET", "/export", "")
	if len(export["tasks"].([]any)) != 1 || len(export["captures"].([]any)) != 1 {
		t.Error("the export is incomplete")
	}
}

func TestErrors(t *testing.T) {
	s := start(t)
	s.call(404, "GET", "/projects/nope", "")
	s.call(404, "GET", "/nothing", "")
	s.call(400, "POST", "/tasks", `{"title":""}`)
	s.call(400, "POST", "/tasks", `{"title":"x","colour":"red"}`)
	s.call(400, "POST", "/tasks", `{"title":"x","project_id":"nope"}`)
	s.call(400, "POST", "/captures", `{"body":"  "}`)
	s.call(400, "POST", "/now/feedback", `{"key":"shell:rm","response":"start"}`)
	s.call(404, "POST", "/now/feedback", `{"key":"task:gone","response":"start"}`)
	for range 3 {
		s.call(200, "POST", "/projects", `{"name":"p"}`)
	}
	if e := s.call(409, "POST", "/projects", `{"name":"p"}`)["error"].(map[string]any); e["code"] != "active_limit" {
		t.Errorf("got %v", e)
	}
	s.call(400, "PATCH", "/settings", `{"scan_roots":["relative"]}`)
	s.call(400, "PATCH", "/settings", `{"scan_roots":["/"]}`)
	s.call(400, "PATCH", "/settings", `{"active_limit":0}`)
	if set := s.call(200, "PATCH", "/settings", `{"scan_roots":["~"],"active_limit":4}`); set["active_limit"] != 4.0 {
		t.Errorf("got %v", set)
	}
	s.call(200, "POST", "/projects", `{"name":"fourth fits now"}`)
}
