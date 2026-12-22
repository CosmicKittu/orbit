package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

// mock stands in for NVIDIA and Gemini. Its answers are SAMPLE DATA in the
// OpenAI chat format that both services document. No live service is called.
type mock struct {
	status int
	header map[string]string
	text   string
	raw    string
	calls  []map[string]any
	auth   string
}

func (m *mock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.auth = r.Header.Get("Authorization")
	if strings.HasSuffix(r.URL.Path, "/models") {
		fmt.Fprint(w, `{"data":[{"id":"models/sample-b"},{"id":"sample-a"}]}`)
		return
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	m.calls = append(m.calls, body)
	for k, v := range m.header {
		w.Header().Set(k, v)
	}
	if m.status != 0 {
		w.WriteHeader(m.status)
	}
	if m.raw != "" {
		fmt.Fprint(w, m.raw)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": m.text}, "finish_reason": "stop"}}, "usage": map[string]int{"total_tokens": 100}})
}

var now = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

func setup(t *testing.T, change func(*core.Settings)) (*Service, *mock, *sqlite.Store) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	m := &mock{text: "Fine."}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	s := New(store, func(string) string { return "sample-key" }, time.UTC)
	s.Clock = func() time.Time { return now }
	for i := range s.Providers {
		s.Providers[i].URL = srv.URL
	}
	set, _ := store.Settings(ctx)
	set.AI = true
	if change != nil {
		change(&set)
	}
	store.SaveSettings(ctx, set)
	return s, m, store
}

func TestSendsOnlyThePreviewAndNoSecrets(t *testing.T) {
	s, m, store := setup(t, nil)
	r := Request{Purpose: "x", System: "Do it.", Data: map[string]any{"notes": []string{"password: hunter22", "mail me at a.b@example.com", "due 2026-03-05"}}}
	p, err := s.Preview(t.Context(), r)
	if err != nil || len(m.calls) != 0 {
		t.Fatalf("a preview must not send anything: %v", err)
	}
	if _, err := s.Do(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(p.Messages)
	got, _ := json.Marshal(m.calls[0]["messages"])
	var a, b any
	json.Unmarshal(want, &a)
	json.Unmarshal(got, &b)
	if fmt.Sprint(a) != fmt.Sprint(b) {
		t.Errorf("sent something other than the preview:\n%s\n%s", got, want)
	}
	for _, bad := range []string{"hunter22", "example.com", "sample-key"} {
		if strings.Contains(string(got), bad) {
			t.Errorf("%s was sent", bad)
		}
	}
	if !strings.Contains(string(got), "2026-03-05") {
		t.Error("the date should have stayed")
	}
	if m.auth != "Bearer sample-key" {
		t.Error("the key belongs in the header")
	}
	list, _ := store.AIRequests(t.Context(), now.Add(-time.Hour), 10)
	if len(list) != 1 || list[0].Tokens != 100 || strings.Contains(list[0].Sent, "sample-key") {
		t.Errorf("record: %+v", list)
	}
}

func TestSameQuestionIsAskedOnce(t *testing.T) {
	s, m, _ := setup(t, nil)
	for range 3 {
		if a, err := s.Do(t.Context(), Request{System: "a", Data: 1}); err != nil || a.Text != "Fine." {
			t.Fatal(a, err)
		}
	}
	if len(m.calls) != 1 {
		t.Errorf("%d calls", len(m.calls))
	}
}

func TestLimitsAndBackoff(t *testing.T) {
	off := func(err error, part string) {
		t.Helper()
		var o ErrOff
		if !errors.As(err, &o) || !strings.Contains(err.Error(), part) {
			t.Errorf("got %v, want %q", err, part)
		}
	}
	do := func(s *Service, n int) error { _, err := s.Do(t.Context(), Request{System: "a", Data: n}); return err }

	s, m, _ := setup(t, func(c *core.Settings) { c.AIRequests = 2 })
	do(s, 1)
	do(s, 2)
	off(do(s, 3), "limit is used up")
	if len(m.calls) != 2 {
		t.Errorf("%d calls", len(m.calls))
	}

	s, m, _ = setup(t, nil)
	m.status, m.header = 429, map[string]string{"Retry-After": "120"}
	off(do(s, 1), "free limit")
	m.status = 0
	off(do(s, 1), "asked for a pause")
	s.Clock = func() time.Time { return now.Add(119 * time.Second) }
	off(do(s, 1), "asked for a pause")
	s.Clock = func() time.Time { return now.Add(121 * time.Second) }
	if err := do(s, 1); err != nil {
		t.Error("should work again:", err)
	}

	s, m, _ = setup(t, nil)
	at := now
	s.Clock = func() time.Time { return at }
	m.status = 503
	var waits []time.Duration
	for i := range 3 {
		do(s, i)
		waits = append(waits, s.resting.Sub(at))
		at = s.resting
	}
	if waits[0] != 30*time.Second || waits[1] != time.Minute || waits[2] != 2*time.Minute {
		t.Errorf("waits: %v", waits)
	}

	for status, part := range map[int]string{401: "key", 410: "isn't available any more"} {
		s, m, _ = setup(t, nil)
		m.status = status
		off(do(s, 1), part)
	}
	s, m, _ = setup(t, nil)
	m.status, m.raw = 400, `[{"error":{"code":400,"message":"Please pass a valid API key"}}]` // what Gemini really answers
	off(do(s, 1), "key")
	s, m, _ = setup(t, func(c *core.Settings) { c.AI = false })
	off(do(s, 1), "turned off")
	if len(m.calls) != 0 {
		t.Error("called while off")
	}
}

func TestModels(t *testing.T) {
	s, _, _ := setup(t, nil)
	got, err := s.Models(t.Context(), "gemini")
	if err != nil || fmt.Sprint(got) != "[sample-a sample-b]" {
		t.Errorf("%v %v", got, err)
	}
}

func TestSortedThoughtCannotAddDates(t *testing.T) {
	due := "2026-03-05"
	rules := []core.Suggestion{{Kind: "task", Title: "Revise binary trees", DueOn: &due}}
	got, err := SortedThought(Answer{Text: "Sure!\n```json\n" + `{"items":[
		{"kind":"task","title":"Revise binary trees","due_on":"2030-01-01"},{"kind":"learning","title":"Learn ROS 2"},
		{"kind":"command","title":"rm -rf"},{"kind":"idea","title":" "}]}` + "\n```", By: "Sample"}, rules)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if *got[0].DueOn != due || got[1].DueOn != nil || got[0].Method != "Sample" {
		t.Errorf("%+v", got)
	}
	for _, bad := range []string{"", "no", `{"items":[]}`, `{"items":`} {
		if _, err := SortedThought(Answer{Text: bad}, rules); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestAnswersMustPointToRealRecords(t *testing.T) {
	records := []Record{{N: 1}, {N: 2}}
	for _, c := range []struct {
		text, want string
		facts, bad bool
	}{
		{"You solved it [1, 2].", "You solved it [1][2].", false, false},
		{"You solved it [7].", "", false, true},
		{"You surely did.", "", false, true},
		{"Two of four milestones.", "Two of four milestones.", true, false},
		{"NOT RECORDED", "", false, false},
	} {
		got, _, err := CheckAsk(Answer{Text: c.text}, records, c.facts)
		if got != c.want || (err != nil) != c.bad {
			t.Errorf("%q: got %q, %v", c.text, got, err)
		}
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"token ghp_abcdefghijklmnop1234":               "token [secret]",
		"API key: AIzaSyA1234567890abcdef":             "API key: [secret]",
		"see postgres://me:pw@host/db":                 "see postgres://[secret]@host/db",
		"call +91 98765 43210 tomorrow":                "call [number] tomorrow",
		"/home/someone/Projects/x":                     "~/Projects/x",
		"Finish by 2026-03-05":                         "Finish by 2026-03-05",
		"Implement password hashing for the login":     "Implement password hashing for the login",
		"wifi password tiger99":                        "wifi password [secret]",
		"Learn ROS 2 after Go, 3 problems":             "Learn ROS 2 after Go, 3 problems",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abc": "[secret]",
	} {
		if got := Redact(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
