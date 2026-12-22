package brief

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

// history builds SAMPLE DATA: a project worked on two weeks ago and again on
// Wednesday 4 March 2026.
func history(t *testing.T) (*Service, *sqlite.Store, core.Project) {
	t.Helper()
	ctx := t.Context()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	at := func(day, hour int) time.Time { return time.Date(2026, 3, day, hour, 0, 0, 0, time.UTC) }
	p, err := store.CreateProject(ctx, core.Project{Name: "Tiny shell", Why: "Understand processes", Objective: "Make pipes work"})
	if err != nil {
		t.Fatal(err)
	}
	store.AddMilestone(ctx, p.ID, "Runs one command")
	store.PutEvents(ctx, []core.Event{
		{Source: "git", Kind: "commit", ExternalID: "1", OccurredAt: at(-10, 9), Title: "First prompt", ProjectID: &p.ID},
		{Source: "git", Kind: "commit", ExternalID: "2", OccurredAt: at(4, 9), Title: "Fix crash on empty line", ProjectID: &p.ID},
		{Source: "git", Kind: "commit", ExternalID: "3", OccurredAt: at(4, 10), Title: "Add pipes", ProjectID: &p.ID},
	})
	q, _ := store.SaveProblem(ctx, core.Problem{Slug: "invert-binary-tree", Title: "Invert Binary Tree", Topics: []string{"Trees"}})
	store.AddAttempt(ctx, core.Attempt{ProblemID: q.ID, At: at(4, 12), Result: "solved", Source: "manual"})
	s := New(store, time.UTC)
	s.Clock = func() time.Time { return at(5, 8) }
	return s, store, p
}

func TestJournalStatesFacts(t *testing.T) {
	s, store, _ := history(t)
	if err := s.WriteJournal(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, _ := store.Journal(t.Context(), 10)
	if len(list) != 1 || list[0].Day != "2026-03-04" {
		t.Fatalf("entries: %+v", list)
	}
	var f Facts
	json.Unmarshal(list[0].Facts, &f)
	if strings.Join(f.WorkedOn, "|") != "Tiny shell: Add pipes, and 1 more commit" || strings.Join(f.Learned, "|") != "Solved Invert Binary Tree" ||
		strings.Join(f.Noticed, "|") != "You came back to Tiny shell after 13 days." {
		t.Errorf("facts: %+v", f)
	}
	store.SetJournalNote(t.Context(), "2026-03-04", "A good day")
	store.SetReflection(t.Context(), "2026-03-04", "text", "Sample")
	s.WriteJournal(t.Context())
	if j, _ := store.JournalDay(t.Context(), "2026-03-04"); j.Note != "A good day" || j.Reflection != "text" {
		t.Error("writing the facts again must keep the words")
	}
}

func TestChangelog(t *testing.T) {
	s, store, p := history(t)
	c, err := s.Changelog(t.Context(), "2026-03-08")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal([]any{c.From, c.To, c.Fixed, c.Learned, c.Started, c.Continued})
	if want := `["2026-03-02","2026-03-08",["Fix crash on empty line (Tiny shell)"],["Solved Invert Binary Tree"],[],["Tiny shell"]]`; string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	parked := core.Parked
	store.UpdateProject(t.Context(), p.ID, core.ProjectPatch{State: &parked})
	if c, _ := s.Changelog(t.Context(), time.Now().UTC().Format(time.DateOnly)); len(c.Parked) != 1 {
		t.Errorf("parked: %+v", c.Parked)
	}
}

func TestAskWithoutAI(t *testing.T) {
	s, _, _ := history(t)
	for q, want := range map[string]string{
		"Why did I start tiny shell?":                     "You wrote: “Understand processes”",
		"What was I doing before I abandoned Tiny Shell?": "You last worked on Tiny shell on Wednesday 4 March 2026. Your last commit then was “Add pipes”. You were trying to: Make pipes work.",
		"Which projects are closest to completion?":       "Closest to done: Tiny shell, 0 of 1 milestones.",
		"When did I last study binary trees?":             "The latest record is from Wednesday 4 March 2026: Invert Binary Tree.",
		"What skills have I practiced recently?":          "On LeetCode in the last 30 days you practised Trees (1).",
		"What did I learn yesterday?":                     "Yesterday: 1 LeetCode problem. You solved Invert Binary Tree.",
		"What did I learn last month?":                    "Nothing like that is recorded last month.",
		"What did I do this week?":                        "This week: 1 LeetCode problem, 2 commits. You worked on Tiny shell.",
		"When did I last go sailing?":                     "",
		"What is the capital of France":                   "",
	} {
		f, err := s.Look(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if f.Text != want {
			t.Errorf("%s\n got %q\nwant %q", q, f.Text, want)
		}
	}
	f, _ := s.Look(t.Context(), "What can I accomplish in 20 minutes?")
	if f.Text == "" {
		t.Error("no suggestion for 20 minutes")
	}
	if f, _ := s.Look(t.Context(), "When did I last go sailing?"); len(f.Records) != 0 {
		t.Errorf("records: %+v", f.Records)
	}
}
