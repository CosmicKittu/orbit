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

	"orbit/internal/activitywatch"
	"orbit/internal/ai"
	"orbit/internal/brief"
	"orbit/internal/calendar"
	"orbit/internal/github"
	"orbit/internal/gitwatch"
	"orbit/internal/mirror"
	"orbit/internal/schedule"
	"orbit/internal/secret"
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
	keys := &secret.File{Path: filepath.Join(t.TempDir(), "keys.json")}
	apps := activitywatch.New(store, time.UTC)
	apps.URL = "http://127.0.0.1:1"
	a := &API{Copy: mirror.NewClient(store, func() string { return keys.Get("copy") }, time.UTC, t.TempDir()), Calendar: calendar.New(store, func() string { return keys.Get("calendar") }, time.UTC), AI: ai.New(store, keys.Get, time.UTC), Apps: apps, GitHub: github.New(store, func() string { return keys.Get("github") }), Keys: keys, RemoveBackups: func() error { return nil },
		Store: store, Brief: brief.New(store, time.UTC), Watcher: gitwatch.New(store, log), Scheduler: schedule.New(log), Log: log, Version: "test"}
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
	s.call(200, "PATCH", "/settings", `{"practice":false}`)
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
	focus := s.call(200, "POST", "/now/feedback", `{"key":"`+key+`","response":"start","minutes":2,"step":"Open it"}`)["focus"].(map[string]any)
	if focus["title"] != "Open it" || focus["goal"] != "Fix login" || focus["planned_minutes"] != 2.0 {
		t.Errorf("focus: %v", focus)
	}
	if f := s.call(200, "POST", "/focus/extend", `{"minutes":20}`); f["title"] != "Fix login" || f["goal"] != "" {
		t.Errorf("going on should mean the full task: %v", f)
	}
	s.call(200, "POST", "/focus/end", `{"outcome":"stopped","next_step":"Check the cookie flag"}`)
	again := s.call(200, "GET", "/now", "")
	if again["focus"] != nil || again["action"].(map[string]any)["small_step"] != "Check the cookie flag" {
		t.Errorf("after stopping: %v", again)
	}
	s.call(200, "POST", "/now/feedback", `{"key":"`+key+`","response":"start"}`)
	s.call(200, "POST", "/focus/end", `{"outcome":"done"}`)
	s.call(404, "POST", "/focus/end", `{"outcome":"done"}`)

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

func TestPracticeByHand(t *testing.T) {
	s := start(t)
	first := s.call(200, "GET", "/now", "")["action"].(map[string]any)
	if first["kind"] != "practice" || !strings.HasPrefix(first["url"].(string), "https://leetcode.com/problems/") {
		t.Fatalf("got %v", first)
	}
	p := s.call(200, "POST", "/practice/attempts", `{"problem":"https://leetcode.com/problems/two-sum/description/?x=1","result":"solved"}`)
	if p["title"] != "Two Sum" || p["difficulty"] != "easy" || p["review_on"] == nil {
		t.Errorf("got %v", p)
	}
	sum := s.call(200, "GET", "/practice", "")
	if sum["this_week"] != 1.0 || sum["today"] != true || sum["next"].(map[string]any)["slug"] != "contains-duplicate" {
		t.Errorf("got %v", sum)
	}
	if a := s.call(200, "GET", "/now", "")["action"]; a != nil {
		t.Errorf("one problem a day is enough, got %v", a)
	}
	s.call(400, "POST", "/practice/attempts", `{"problem":"//","result":"solved"}`)
	s.call(400, "POST", "/practice/attempts", `{"problem":"x","result":"won"}`)
	s.call(200, "PATCH", "/practice/problems/two-sum", `{"review_on":""}`)
	s.call(204, "DELETE", "/practice/problems/two-sum", "")
	if set := s.call(200, "PATCH", "/settings", `{"leetcode_username":"https://leetcode.com/u/someone/"}`); set["leetcode_username"] != "someone" {
		t.Errorf("got %v", set)
	}
	s.call(200, "PUT", "/energy", `{"level":"low"}`)
	s.call(400, "PUT", "/energy", `{"level":"zero"}`)
}

func TestTimelineSearchPauseAndWipe(t *testing.T) {
	s := start(t)
	p := s.call(200, "POST", "/projects", `{"name":"Tiny shell"}`)["id"].(string)
	id := s.call(200, "POST", "/tasks", `{"title":"Handle pipes","project_id":"`+p+`"}`)["id"].(string)
	s.call(200, "PATCH", "/tasks/"+id, `{"status":"done"}`)
	day := s.call(200, "GET", "/timeline", "")
	if m := day["moments"].([]any); len(m) != 1 || day["counts"].(map[string]any)["tasks"] != 1.0 {
		t.Errorf("day: %v", day)
	}
	s.call(400, "GET", "/timeline?date=yesterday", "")
	if hits := s.call(200, "GET", "/search?q=pipe&kind=task", "")["list"].([]any); len(hits) != 1 {
		t.Errorf("hits: %v", hits)
	}
	s.call(400, "POST", "/projects/"+p+"/open", `{}`) // no folder

	if v := s.call(200, "POST", "/pause", `{"minutes":30}`)["paused_until"]; v == nil {
		t.Error("not paused")
	}
	if v := s.call(200, "DELETE", "/pause", ""); v["paused_until"] != nil {
		t.Error("still paused")
	}
	if v := s.call(200, "PUT", "/keys/github", `{"value":"sample-secret"}`); v["github"] != true {
		t.Errorf("keys: %v", v)
	}
	for _, path := range []string{"/status", "/export", "/settings", "/export.csv"} {
		if b := s.raw("GET", "/api/v1"+path, "", nil).Body.String(); strings.Contains(b, "sample-secret") {
			t.Errorf("%s gives the key away", path)
		}
	}
	s.call(404, "PUT", "/keys/other", `{"value":"x"}`)
	s.call(400, "POST", "/wipe", `{"confirm":"yes"}`)
	s.call(204, "POST", "/wipe", `{"confirm":"delete everything"}`)
	if v := s.call(200, "GET", "/status", ""); v["keys"].(map[string]any)["github"] != false {
		t.Error("the key survived")
	}
	if hits := s.call(200, "GET", "/search?q=pipe", "")["list"].([]any); len(hits) != 0 {
		t.Error("search still finds deleted things")
	}
	if list := s.call(200, "GET", "/projects", "")["list"].([]any); len(list) != 0 {
		t.Error("projects survived")
	}
}

func TestAIIsOffUntilTurnedOnAndShowsWhatItSends(t *testing.T) {
	s := start(t)
	id := s.call(200, "POST", "/tasks", `{"title":"Implement login"}`)["id"].(string)
	if e := s.call(409, "POST", "/ai/steps", `{"id":"`+id+`"}`)["error"].(map[string]any); e["code"] != "ai_off" {
		t.Errorf("error: %v", e)
	}
	s.call(200, "PUT", "/keys/gemini", `{"value":"sample-key"}`)
	s.call(200, "PATCH", "/settings", `{"ai":true}`)
	p := s.call(200, "POST", "/ai/steps", `{"id":"`+id+`"}`)["preview"].(map[string]any)
	if p["label"] != "Google Gemini" || !strings.Contains(p["messages"].([]any)[1].(map[string]any)["content"].(string), "Implement login") {
		t.Errorf("preview: %v", p)
	}
	if set := s.call(200, "PATCH", "/settings", `{"ai_provider":"nvidia"}`); set["ai"] != false {
		t.Error("another service has other terms, so it must be turned on again")
	}
	if a := s.call(200, "POST", "/ask", `{"question":"what did I do today"}`); a["text"] == "" || a["by"] != "" {
		t.Errorf("answer: %v", a)
	}
	s.call(400, "PUT", "/keys/calendar", `{"value":"http://insecure.example/x.ics"}`)
	d := s.call(200, "POST", "/decisions", `{"title":"Use SQLite","why":"One file"}`)
	s.call(200, "PUT", "/decisions/"+d["id"].(string), `{"title":"Use SQLite","outcome":"Good"}`)
	s.call(204, "DELETE", "/decisions/"+d["id"].(string), "")
	s.call(200, "GET", "/journal", "")
	s.call(200, "GET", "/changelog", "")
}
