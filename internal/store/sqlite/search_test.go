package sqlite

import (
	"testing"
	"time"

	"orbit/internal/core"
)

func TestSearchFollowsEveryChange(t *testing.T) {
	s, ctx := open(t), t.Context()
	p, err := s.CreateProject(ctx, core.Project{Name: "Tiny shell", Why: "Understand processes"})
	if err != nil {
		t.Fatal(err)
	}
	task, _ := s.CreateTask(ctx, core.Task{Title: "Revise binary trees", ProjectID: &p.ID})
	s.AddCapture(ctx, core.Capture{Body: "Maybe a robot simulator?", Source: "web", CreatedAt: time.Now()})
	e := core.Event{Source: "git", Kind: "commit", ExternalID: "1", OccurredAt: time.Now(), Title: "Handle pipes", ProjectID: &p.ID}
	s.PutEvents(ctx, []core.Event{e, {Source: "activitywatch", Kind: "app_used", ExternalID: "2", OccurredAt: time.Now(), Title: "Konsole"}})

	find := func(q core.Query) (out []string) {
		t.Helper()
		hits, err := s.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			out = append(out, h.Kind+":"+h.Title)
		}
		return
	}
	expect := func(q core.Query, want ...string) {
		t.Helper()
		got := find(q)
		if len(got) != len(want) {
			t.Fatalf("%+v: got %v, want %v", q, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%+v: got %v, want %v", q, got, want)
			}
		}
	}
	expect(core.Query{Text: "When did I last study a binary tree?", Any: true}, "task:Revise binary trees")
	expect(core.Query{Text: "process"}, "project:Tiny shell")
	expect(core.Query{Text: `robot" OR (`}, "thought:Maybe a robot simulator?")
	expect(core.Query{Text: "konsole"})
	expect(core.Query{Text: "the"})
	expect(core.Query{Kinds: []string{"commit"}, ProjectID: p.ID}, "commit:Handle pipes")
	expect(core.Query{From: time.Now().Add(time.Hour)})

	title := "Revise graphs"
	s.UpdateTask(ctx, task.ID, core.TaskPatch{Title: &title})
	expect(core.Query{Text: "binary"})
	expect(core.Query{Text: "graph"}, "task:Revise graphs")
	e.Title = "Handle pipes and redirects"
	s.PutEvents(ctx, []core.Event{e})
	expect(core.Query{Text: "redirect"}, "commit:Handle pipes and redirects")
	s.DeleteTask(ctx, task.ID)
	expect(core.Query{Text: "graph"})
	if n, err := s.Prune(ctx, time.Now().Add(time.Hour)); n != 2 || err != nil {
		t.Errorf("pruned %d, %v", n, err)
	}
	expect(core.Query{Text: "pipes"})
}
