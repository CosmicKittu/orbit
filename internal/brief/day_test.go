package brief

import (
	"encoding/json"
	"testing"
	"time"

	"orbit/internal/core"
)

func TestSessionsMergeRelatedWork(t *testing.T) {
	at := func(m int) time.Time {
		return time.Date(2026, 3, 4, 14, 0, 0, 0, time.UTC).Add(time.Duration(m) * time.Minute)
	}
	a, b := "a", "b"
	app := func(from, to, seconds int, project *string) core.Event {
		end := at(to)
		raw, _ := json.Marshal(Usage{Seconds: seconds, Category: "coding"})
		return core.Event{Kind: "app_used", Title: "VS Code", OccurredAt: at(from), EndedAt: &end, ProjectID: project, Payload: raw}
	}
	events := []core.Event{ // newest first, as the store returns them
		{Kind: "commit", Title: "Later work", OccurredAt: at(200), ProjectID: &a},
		{Kind: "commit", Title: "Other project", OccurredAt: at(50), ProjectID: &b},
		{Kind: "commit", Title: "Add login", OccurredAt: at(45), ProjectID: &a},
		{Kind: "page_read", Title: "net/http docs", OccurredAt: at(20)},
		{Kind: "file_changed", Title: "auth.go", OccurredAt: at(10), ProjectID: &a},
		app(0, 40, 1800, &a),
		app(100, 110, 600, nil), // not tied to any project
	}
	got := sessions(events, nil, map[string]core.Project{"a": {Name: "api"}, "b": {Name: "site"}}, at(300))
	if len(got) != 3 {
		t.Fatalf("got %d sessions: %+v", len(got), got)
	}
	s := got[2]
	if s.Project != "api" || s.Minutes != 30 || len(s.Commits) != 1 || s.Files != 1 || len(s.Pages) != 1 || !s.To.Equal(at(45)) {
		t.Errorf("first session: %+v", s)
	}
}
