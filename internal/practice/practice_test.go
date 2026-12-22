package practice

import (
	"context"
	"encoding/json"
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

var now = time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

// mock answers like LeetCode did when this was written. SAMPLE DATA.
type mock struct {
	submissions []submission
	status      int
}

func (m *mock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query     string
		Variables map[string]any
	}
	json.NewDecoder(r.Body).Decode(&in)
	switch {
	case m.status != 0:
		w.WriteHeader(m.status)
		fmt.Fprint(w, "<html>blocked</html>")
	case in.Variables["username"] == "nobody":
		fmt.Fprint(w, `{"errors":[{"message":"That user does not exist."}],"data":{"matchedUser":null}}`)
	case strings.Contains(in.Query, "recentAcSubmissionList"):
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"matchedUser": map[string]string{"username": "x"}, "recentAcSubmissionList": m.submissions}})
	default:
		fmt.Fprint(w, `{"data":{"question":{"difficulty":"Medium","topicTags":[{"name":"Tree"}]}}}`)
	}
}

func setup(t *testing.T, m *mock) *Service {
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	set := core.DefaultSettings()
	set.LeetCodeUsername = "x"
	store.SaveSettings(t.Context(), set)
	return &Service{Store: store, Loc: time.UTC, Clock: func() time.Time { return now }, Client: &LeetCode{URL: server.URL, HTTP: server.Client()}}
}

func sub(id, slug string, ago time.Duration) submission {
	return submission{ID: id, Title: strings.ToUpper(slug), TitleSlug: slug, Timestamp: fmt.Sprint(now.Add(-ago).Unix())}
}

func TestSync(t *testing.T) {
	day := 24 * time.Hour
	m := &mock{submissions: []submission{sub("4", "new-one", time.Hour), sub("3", "old-c", 20*day), sub("2", "old-b", 30*day), sub("1", "old-a", 40*day)}}
	s := setup(t, m)
	for range 2 {
		if err := s.Sync(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := s.Store.Problems(t.Context())
	due := map[string]string{}
	for _, p := range all {
		if p.Attempts != 1 || p.Difficulty != "medium" || p.Topics[0] != "Tree" {
			t.Errorf("%+v", p)
		}
		due[p.Slug] = *p.ReviewOn
	}
	want := map[string]string{"new-one": "2026-12-25", "old-a": "2026-12-23", "old-b": "2026-12-24", "old-c": "2026-12-25"}
	if fmt.Sprint(due) != fmt.Sprint(want) {
		t.Errorf("old solves should come back one a day: %v", due)
	}
	// Solving it again on the day it is due is the review.
	s.Clock = func() time.Time { return now.Add(3 * day) }
	m.submissions = append([]submission{sub("5", "new-one", -3*day)}, m.submissions...)
	s.Sync(t.Context())
	if p, _ := s.Store.Problem(t.Context(), "new-one"); p.ReviewStage != 2 || *p.ReviewOn != "2027-01-01" {
		t.Errorf("%+v %s", p, *p.ReviewOn)
	}
}

func TestSyncFailuresAreExplainedAndHarmless(t *testing.T) {
	m := &mock{status: 403}
	s := setup(t, m)
	if err := s.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := s.Client.Status(); st.OK || !strings.Contains(st.Message, "403") || !strings.Contains(st.Message, "by hand") {
		t.Errorf("%+v", st)
	}
	m.status = 0
	set, _ := s.Store.Settings(t.Context())
	set.LeetCodeUsername = "nobody"
	s.Store.SaveSettings(t.Context(), set)
	s.Sync(t.Context())
	if st := s.Client.Status(); !strings.Contains(st.Message, "no public profile") {
		t.Errorf("%+v", st)
	}
}

func TestSchedule(t *testing.T) {
	p := core.Problem{}
	var gaps []int
	for {
		stage, days := Schedule(p, "solved")
		p.ReviewStage = stage
		if days == nil {
			break
		}
		gaps = append(gaps, *days)
	}
	if fmt.Sprint(gaps) != "[3 7 16 35 80]" {
		t.Errorf("gaps %v", gaps)
	}
	if stage, days := Schedule(core.Problem{ReviewStage: 3}, "struggled"); stage != 3 || *days != 16 {
		t.Errorf("struggled: %d %d", stage, *days)
	}
	if stage, days := Schedule(core.Problem{ReviewStage: 3}, "failed"); stage != 0 || *days != 1 {
		t.Errorf("failed: %d %d", stage, *days)
	}
}

func TestDueListStaysShort(t *testing.T) {
	s := setup(t, &mock{})
	for i := range 12 {
		if _, err := s.Record(t.Context(), fmt.Sprintf("p-%d", i), "failed", ""); err != nil {
			t.Fatal(err)
		}
	}
	s.Clock = func() time.Time { return now.AddDate(0, 0, 60) }
	sum, err := s.Summary(t.Context())
	if err != nil || len(sum.Due) != 3 || sum.DueTotal != 12 {
		t.Errorf("%v %d of %d", err, len(sum.Due), sum.DueTotal)
	}
}
