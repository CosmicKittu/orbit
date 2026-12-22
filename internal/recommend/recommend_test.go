package recommend

import (
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
)

var now = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func project(id string, st core.ProjectState, activeAgo time.Duration) core.Project {
	return core.Project{ID: id, Name: id, State: st, Importance: 2, LastActivityAt: ptr(now.Add(-activeAgo))}
}

func task(id, proj string, due string) core.Task {
	t := core.Task{ID: id, Title: "Implement " + id, Status: "open"}
	if proj != "" {
		t.ProjectID, t.ProjectName = &proj, proj
	}
	if due != "" {
		t.DueOn = &due
	}
	return t
}

func pickKey(t *testing.T, in Input) string {
	t.Helper()
	in.Now = now
	a := Pick(in)
	if a == nil {
		return ""
	}
	if a.Reason == "" || a.SmallStep == "" || a.Minutes <= 0 {
		t.Errorf("incomplete recommendation: %+v", a)
	}
	return a.Key
}

func TestNothingToDoIsHonest(t *testing.T) {
	if k := pickKey(t, Input{}); k != "" {
		t.Errorf("got %q from no data", k)
	}
}

func TestPriorities(t *testing.T) {
	a, b := project("a", core.Active, time.Hour), project("b", core.Active, 100*time.Hour)
	parked := project("p", core.Parked, time.Minute)
	in := Input{Projects: []core.Project{a, b, parked}, Tasks: []core.Task{task("ta", "a", ""), task("tb", "b", ""), task("tp", "p", "")}}
	if k := pickKey(t, in); k != "task:ta" {
		t.Errorf("the current project should win, got %s", k)
	}
	in.Tasks[1].DueOn = ptr("2026-12-23")
	if k := pickKey(t, in); k != "task:tb" {
		t.Errorf("a deadline tomorrow should win, got %s", k)
	}
	in.Tasks = in.Tasks[2:]
	if k := pickKey(t, in); k != "" {
		t.Errorf("work in a parked project should wait, got %s", k)
	}
	in.Tasks[0].DueOn = ptr("2026-12-22")
	if k := pickKey(t, in); k != "task:tp" {
		t.Errorf("a deadline counts even in a parked project, got %s", k)
	}
}

func TestMilestoneOnlyWithoutTasksAndInOrder(t *testing.T) {
	in := Input{Projects: []core.Project{project("a", core.Active, time.Hour)}, Milestones: []core.Milestone{
		{ID: "m1", ProjectID: "a", Title: "done", Position: 1, CompletedAt: &now},
		{ID: "m3", ProjectID: "a", Title: "third", Position: 3}, {ID: "m2", ProjectID: "a", Title: "second", Position: 2}}}
	if k := pickKey(t, in); k != "milestone:m2" {
		t.Errorf("got %s", k)
	}
	in.Tasks = []core.Task{task("t", "a", "")}
	if k := pickKey(t, in); k != "task:t" {
		t.Errorf("got %s", k)
	}
}

func TestFeedback(t *testing.T) {
	in := Input{Tasks: []core.Task{task("x", "", "2026-12-22"), task("y", "", "")}}
	say := func(key, response string, ago time.Duration) {
		in.Feedback = append(in.Feedback, core.Feedback{ActionKey: key, Response: response, CreatedAt: now.Add(-ago)})
	}
	say("task:x", "skip", time.Hour)
	if k := pickKey(t, in); k != "task:y" {
		t.Errorf("a skipped task should make room, got %s", k)
	}
	in.Feedback = nil
	say("task:x", "skip", 5*time.Hour)
	if k := pickKey(t, in); k != "task:x" {
		t.Errorf("a skip should wear off, got %s", k)
	}
	say("task:y", "start", time.Minute)
	if a := Pick(Input{Now: now, Tasks: in.Tasks, Feedback: in.Feedback}); a.Key != "task:y" || a.StartedAt == nil {
		t.Errorf("a started task should stay in front, got %+v", a)
	}
	say("task:x", "start", 0)
	if a := Pick(Input{Now: now, Tasks: in.Tasks, Feedback: in.Feedback}); a.Key != "task:x" {
		t.Errorf("the latest start should win, got %s", a.Key)
	}
}

func TestSmallStep(t *testing.T) {
	tk := task("auth", "api", "")
	in := Input{Now: now, Projects: []core.Project{project("api", core.Active, time.Hour)}, Tasks: []core.Task{tk}}
	if s := Pick(in).SmallStep; s != "Open api and create the file you would start in." {
		t.Errorf("got %q", s)
	}
	in.Tasks[0].StartingStep = "Write the test name"
	if s := Pick(in).SmallStep; s != "Write the test name" {
		t.Errorf("the user's own step must win, got %q", s)
	}
}

func TestPassedDateIsNotBlaming(t *testing.T) {
	a := Pick(Input{Now: now, Tasks: []core.Task{task("x", "", "2026-12-01")}})
	if a == nil || strings.Contains(strings.ToLower(a.Reason), "overdue") || strings.Contains(a.Reason, "late") {
		t.Errorf("got %+v", a)
	}
}

func TestAWrittenTaskBeatsLooseChanges(t *testing.T) {
	p := "a"
	in := Input{Projects: []core.Project{project("a", core.Active, time.Hour)}, Tasks: []core.Task{task("t", "a", "")},
		Repositories: []core.Repository{{ID: "r", ProjectID: &p, Snapshot: core.Snapshot{ChangedCount: 2, Changed: []core.ChangedFile{{Path: "x/y.go"}}}}}}
	if k := pickKey(t, in); k != "task:t" {
		t.Errorf("got %s", k)
	}
	in.Tasks = nil
	if a := Pick(Input{Now: now, Projects: in.Projects, Repositories: in.Repositories}); a.Key != "repo:r" || a.SmallStep != "Open a and look at y.go." {
		t.Errorf("got %+v", a)
	}
}
