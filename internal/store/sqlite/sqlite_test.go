package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/core"
)

var ctx = context.Background()

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "a folder", "orbit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ptr[T any](v T) *T { return &v }

func TestOpenSetsUpTheFile(t *testing.T) {
	s := open(t)
	var mode string
	var fk int
	s.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if mode != "wal" || fk != 1 {
		t.Errorf("journal_mode=%s foreign_keys=%d", mode, fk)
	}
	if info, _ := os.Stat(s.path); info.Mode().Perm() != 0o600 {
		t.Errorf("the database is readable by others: %v", info.Mode())
	}
	if _, err := s.db.Exec(`CREATE VIRTUAL TABLE temp.f USING fts5(x)`); err != nil {
		t.Errorf("FTS5 is needed later: %v", err)
	}
	s.Close()
	again, err := Open(ctx, s.path)
	if err != nil {
		t.Fatal("reopening must not repeat migrations:", err)
	}
	again.db.Exec(`INSERT INTO schema_migrations VALUES (999, 'future', 0)`)
	again.Close()
	if _, err := Open(ctx, s.path); err == nil {
		t.Error("a database from a newer Orbit must be refused")
	}
}

func TestProgressComesOnlyFromMilestones(t *testing.T) {
	s := open(t)
	p := must[core.Project](t)(s.CreateProject(ctx, core.Project{Name: "Compiler"}))
	if p.Progress != nil {
		t.Fatal("no milestones must mean no percentage")
	}
	var ids []string
	for _, title := range []string{"Lexer", "Parser", "Codegen"} {
		ids = append(ids, must[core.Milestone](t)(s.AddMilestone(ctx, p.ID, title)).ID)
	}
	must[core.Milestone](t)(s.UpdateMilestone(ctx, ids[0], core.MilestonePatch{Completed: ptr(true)}))
	must[core.Milestone](t)(s.UpdateMilestone(ctx, ids[2], core.MilestonePatch{Position: ptr(1)}))
	p = must[core.Project](t)(s.Project(ctx, p.ID))
	if p.Progress == nil || *p.Progress != 33 {
		t.Errorf("got %v", p.Progress)
	}
	if m := must[[]core.Milestone](t)(s.Milestones(ctx, p.ID)); m[0].Title != "Codegen" || m[1].Title != "Lexer" {
		t.Errorf("order: %+v", m)
	}
}

func TestActiveLimitAndAutoManage(t *testing.T) {
	s := open(t)
	now := time.Now()
	auto := func(name string, ago time.Duration) string {
		p := must[core.Project](t)(s.CreateProject(ctx, core.Project{Name: name, State: core.Noticed, StateSource: "auto"}))
		at := now.Add(-ago)
		if err := s.SaveRepository(ctx, core.Repository{ID: core.NewID(), Path: "/" + name, Name: name, ProjectID: &p.ID, LastActivityAt: &at, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	state := func(id string) core.ProjectState { return must[core.Project](t)(s.Project(ctx, id)).State }
	a, b, c, d, old := auto("a", time.Hour), auto("b", 2*time.Hour), auto("c", 3*time.Hour), auto("d", 4*time.Hour), auto("old", 900*time.Hour)
	manage := func() {
		t.Helper()
		if err := s.AutoManage(ctx, now.AddDate(0, 0, -14)); err != nil {
			t.Fatal(err)
		}
	}
	manage()
	if state(a) != core.Active || state(b) != core.Active || state(c) != core.Active || state(d) != core.Noticed || state(old) != core.Noticed {
		t.Fatal("the three most recent should be active")
	}
	// Editing the old project makes it mine, and pushes out the least recent.
	must[core.Project](t)(s.UpdateProject(ctx, old, core.ProjectPatch{Why: ptr("fun")}))
	manage()
	if state(old) != core.Active || state(c) != core.Noticed || state(b) != core.Active {
		t.Error("a claimed project should take a place")
	}
	must[core.Project](t)(s.UpdateProject(ctx, a, core.ProjectPatch{State: ptr(core.Parked)}))
	manage()
	if state(a) != core.Parked {
		t.Error("Orbit must not undo my choice")
	}
	for _, id := range []string{b, c} {
		must[core.Project](t)(s.UpdateProject(ctx, id, core.ProjectPatch{State: ptr(core.Active)}))
	}
	if _, err := s.UpdateProject(ctx, d, core.ProjectPatch{State: ptr(core.Active)}); !errors.Is(err, core.ErrActiveLimit) {
		t.Errorf("a fourth active project: %v", err)
	}
	if _, err := s.CreateProject(ctx, core.Project{Name: "fifth"}); !errors.Is(err, core.ErrActiveLimit) {
		t.Errorf("creating past the limit: %v", err)
	}
}

func TestSuggestionsStayGuessesUntilAccepted(t *testing.T) {
	s := open(t)
	c := must[core.Capture](t)(s.AddCapture(ctx, core.Capture{ID: core.NewID(), Body: "x", Source: "web", Suggestions: []core.Suggestion{
		{Kind: "task", Title: "Pay rent", DueOn: ptr("2027-01-01"), Method: "rules"}, {Kind: "project", Title: "Shell", Method: "rules"}, {Kind: "idea", Title: "z", Method: "rules"}}}))
	if n := len(must[[]core.Task](t)(s.Tasks(ctx, "", ""))); n != 0 {
		t.Fatal("a guess became a task")
	}
	for range 2 { // a double click
		g := must[core.Suggestion](t)(s.AcceptSuggestion(ctx, c.Suggestions[0].ID, core.AcceptOverrides{}))
		if g.Status != "accepted" || *g.ResultType != "task" {
			t.Errorf("%+v", g)
		}
	}
	tasks := must[[]core.Task](t)(s.Tasks(ctx, "", ""))
	if len(tasks) != 1 || *tasks[0].DueOn != "2027-01-01" {
		t.Errorf("%+v", tasks)
	}
	must[core.Suggestion](t)(s.AcceptSuggestion(ctx, c.Suggestions[1].ID, core.AcceptOverrides{}))
	if p := must[[]core.Project](t)(s.Projects(ctx)); len(p) != 1 || p[0].State != core.Parked {
		t.Errorf("a project from an idea should start parked: %+v", p)
	}
	if _, err := s.AcceptSuggestion(ctx, c.Suggestions[2].ID, core.AcceptOverrides{Kind: ptr("nonsense")}); err == nil {
		t.Error("accepted an unknown kind")
	}
	if n := must[int](t)(s.PendingSuggestions(ctx)); n != 1 {
		t.Errorf("%d pending", n)
	}
	// Deleting the thought leaves what was accepted from it.
	if err := s.DeleteCapture(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(must[[]core.Task](t)(s.Tasks(ctx, "", ""))); n != 1 {
		t.Error("the accepted task disappeared")
	}
}

func TestEventsAreIdempotent(t *testing.T) {
	s := open(t)
	e := core.Event{Source: "git", Kind: "commit", ExternalID: "1", OccurredAt: time.Now(), Title: "first"}
	for _, title := range []string{"first", "amended"} {
		e.Title = title
		if err := s.PutEvents(ctx, []core.Event{e}); err != nil {
			t.Fatal(err)
		}
	}
	got := must[[]core.Event](t)(s.Events(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), nil, 10))
	if len(got) != 1 || got[0].Title != "amended" {
		t.Errorf("%+v", got)
	}
}

func TestDeleteLeavesATraceAndIgnoresTheRepository(t *testing.T) {
	s := open(t)
	p := must[core.Project](t)(s.CreateProject(ctx, core.Project{Name: "x"}))
	m := must[core.Milestone](t)(s.AddMilestone(ctx, p.ID, "one"))
	r := core.Repository{ID: core.NewID(), Path: "/x", Name: "x", ProjectID: &p.ID, CreatedAt: time.Now()}
	if err := s.SaveRepository(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[core.Repository](t)(s.Repository(ctx, r.ID)); !got.Ignored {
		t.Error("the next scan would bring the project back")
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM deletions WHERE id IN (?, ?)`, p.ID, m.ID).Scan(&n)
	if n != 2 {
		t.Errorf("%d deletions recorded, want project and milestone", n)
	}
	if err := s.DeleteProject(ctx, p.ID); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestBackupCanBeOpened(t *testing.T) {
	s := open(t)
	must[core.Task](t)(s.CreateTask(ctx, core.Task{Title: "keep me"}))
	path := filepath.Join(t.TempDir(), "b.db")
	if err := s.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got := must[[]core.Task](t)(b.Tasks(ctx, "", "")); len(got) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestTaskFields(t *testing.T) {
	s := open(t)
	if _, err := s.CreateTask(ctx, core.Task{Title: "  "}); err == nil {
		t.Error("blank title accepted")
	}
	if _, err := s.CreateTask(ctx, core.Task{Title: "x", DueOn: ptr("2026-02-30")}); err == nil {
		t.Error("impossible date accepted")
	}
	task := must[core.Task](t)(s.CreateTask(ctx, core.Task{Title: "x", DueOn: ptr("2026-02-20"), EstimateMinutes: ptr(20)}))
	task = must[core.Task](t)(s.UpdateTask(ctx, task.ID, core.TaskPatch{DueOn: ptr(""), EstimateMinutes: ptr(0), Status: ptr("done")}))
	if task.DueOn != nil || task.EstimateMinutes != nil || task.CompletedAt == nil {
		t.Errorf("%+v", task)
	}
	if task = must[core.Task](t)(s.UpdateTask(ctx, task.ID, core.TaskPatch{Status: ptr("open")})); task.CompletedAt != nil {
		t.Error("reopening should clear the finish time")
	}
}
