package recommend

import (
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/practice"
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
}

func TestAPutDownSessionComesBackWithMyNote(t *testing.T) {
	in := Input{Now: now, Tasks: []core.Task{task("x", "", ""), task("y", "", "")}, Sessions: []core.FocusSession{
		{ActionKey: "task:y", EndedAt: ptr(now.Add(-time.Hour)), Outcome: ptr("stopped"), NextStep: "Write the empty test"}}}
	if a := Pick(in); a.Key != "task:y" || a.SmallStep != "Write the empty test" {
		t.Errorf("got %+v", a)
	}
}

func TestEnergyAndTime(t *testing.T) {
	big, small := task("big", "", ""), task("small", "", "")
	big.EstimateMinutes, small.EstimateMinutes = ptr(90), ptr(10)
	in := Input{Tasks: []core.Task{big, small}, Energy: "low"}
	if k := pickKey(t, in); k != "task:small" {
		t.Errorf("low energy: %s", k)
	}
	in.Energy = "high"
	if k := pickKey(t, in); k != "task:big" {
		t.Errorf("high energy: %s", k)
	}
	in.Minutes = 20
	if k := pickKey(t, in); k != "task:small" {
		t.Errorf("only 20 minutes: %s", k)
	}
	// Low energy never hides a real deadline.
	in = Input{Tasks: []core.Task{big, small}, Energy: "low"}
	in.Tasks[0].DueOn = ptr("2026-12-22")
	if k := pickKey(t, in); k != "task:big" {
		t.Errorf("due today with low energy: %s", k)
	}
}

func TestPractice(t *testing.T) {
	sum := &practice.Summary{Enabled: true, PerWeek: 3, Next: &practice.Suggested{Slug: "two-sum", Title: "Two Sum", Difficulty: "easy"}}
	in := Input{Practice: sum}
	if k := pickKey(t, in); k != "practice:two-sum" {
		t.Errorf("got %s", k)
	}
	sum.Due = []core.Problem{{Slug: "3sum", Title: "3Sum"}}
	if k := pickKey(t, in); k != "practice:3sum" {
		t.Errorf("a due review comes first, got %s", k)
	}
	in.Tasks = []core.Task{task("x", "", "2026-12-23")}
	if k := pickKey(t, in); k != "task:x" {
		t.Errorf("a deadline comes first, got %s", k)
	}
	in.Tasks = nil
	sum.ThisWeek = 3
	if k := pickKey(t, in); k != "" {
		t.Errorf("enough for this week, got %s", k)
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
