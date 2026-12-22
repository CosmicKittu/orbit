package brief

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

var now = time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*Service, map[string]string) {
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ids := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		p, err := store.CreateProject(t.Context(), core.Project{Name: n, Objective: "finish " + n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = p.ID
	}
	s := New(store, time.UTC)
	s.Clock = func() time.Time { return now }
	s.Practice.Clock = s.Clock
	return s, ids
}

func (s *Service) event(t *testing.T, kind, project, title string, ago time.Duration) {
	t.Helper()
	err := s.Store.PutEvents(t.Context(), []core.Event{{Source: "git", Kind: kind, ExternalID: core.NewID(), OccurredAt: now.Add(-ago), ProjectID: &project, Title: title}})
	if err != nil {
		t.Fatal(err)
	}
}

func home(t *testing.T, s *Service) Home {
	t.Helper()
	h, err := s.Home(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

const day = 24 * time.Hour

func TestAwayDays(t *testing.T) {
	s, ids := setup(t)
	if h := home(t, s); h.AwayDays != 0 {
		t.Error("someone new hasn't been away")
	}
	s.event(t, "commit", ids["a"], "x", 9*day)
	if h := home(t, s); h.AwayDays != 9 {
		t.Errorf("got %d", h.AwayDays)
	}
	s.event(t, "commit", ids["a"], "y", time.Hour)
	if h := home(t, s); h.AwayDays != 0 {
		t.Error("any activity ends the break")
	}
}

func TestSwitching(t *testing.T) {
	s, ids := setup(t)
	for i, p := range []string{"a", "b", "a", "b", "a"} {
		s.event(t, "file_changed", ids[p], "f", time.Duration(100-i*10)*time.Minute)
	}
	if home(t, s).Switching != nil {
		t.Error("going between two projects is normal")
	}
	s.event(t, "file_changed", ids["c"], "f", 5*time.Minute)
	if sw := home(t, s).Switching; sw == nil || sw.Projects != 3 || sw.Name != "a" || sw.Objective != "finish a" {
		t.Errorf("got %+v", sw)
	}
}

func TestTimelineAndWinsReportOnlyWhatHappened(t *testing.T) {
	s, ids := setup(t)
	s.event(t, "file_changed", ids["a"], "src/x.go", 10*time.Minute)
	s.event(t, "file_changed", ids["a"], "src/y.go", 12*time.Minute)
	s.event(t, "commit", ids["a"], "fix: crash on start", time.Hour)
	s.event(t, "commit", ids["a"], "fixture cleanup", 2*time.Hour)
	s.event(t, "commit", ids["a"], "older", 30*day)
	h := home(t, s)
	if len(h.Timeline) != 3 || h.Timeline[0].Text != "Edited x.go and 1 other file" {
		t.Errorf("timeline: %+v", h.Timeline)
	}
	kinds := map[string]int{}
	for _, w := range h.Wins {
		kinds[w.Kind]++
	}
	if kinds["fix"] != 1 || kinds["return"] != 1 || len(h.Wins) != 2 {
		t.Errorf("wins: %+v", h.Wins)
	}
	if h.Today.Commits != 2 || h.Week.Commits != 2 {
		t.Errorf("counts: %+v %+v", h.Today, h.Week)
	}
}

func TestRememberIsShortAndNotBlaming(t *testing.T) {
	s, _ := setup(t)
	for range 6 {
		due := "2026-12-20"
		if _, err := s.Store.CreateTask(t.Context(), core.Task{Title: "x", DueOn: &due}); err != nil {
			t.Fatal(err)
		}
	}
	if r := home(t, s).Remember; len(r) > maxRemember || len(r) < 2 || r[0].Detail != "the date passed 2 days ago" {
		t.Errorf("%+v", r)
	}
}

func TestMinutesNeverCountsAForgottenTimer(t *testing.T) {
	f := core.FocusSession{StartedAt: now.Add(-5 * time.Hour), PlannedMinutes: 25}
	if m := Minutes(f, now); m != 25 {
		t.Errorf("got %d", m)
	}
}
