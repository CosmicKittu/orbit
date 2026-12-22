// Package recommend picks one thing to do now. It is a pure function of its
// input: no clock, no database, no randomness, so every choice can be
// explained and tested.
package recommend

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"orbit/internal/core"
	"orbit/internal/practice"
)

type Input struct {
	Now          time.Time // in the user's timezone
	Projects     []core.Project
	Tasks        []core.Task      // open tasks
	Milestones   []core.Milestone // every milestone
	Repositories []core.Repository
	Feedback     []core.Feedback // oldest first, at least the last two days
	PendingInbox int
	Energy       string              // low, medium, high, or empty when not said
	Minutes      int                 // time available, 0 when not said
	Sessions     []core.FocusSession // recent focus sessions, newest first
	Practice     *practice.Summary
}

type Action struct {
	Key         string  `json:"key"`
	Kind        string  `json:"kind"` // task | milestone | repo | practice | inbox
	Title       string  `json:"title"`
	SmallStep   string  `json:"small_step"` // a start that takes about two minutes
	Reason      string  `json:"reason"`
	Minutes     int     `json:"minutes"`
	Estimated   bool    `json:"estimated"` // true when Minutes is the user's own estimate
	ProjectID   *string `json:"project_id"`
	ProjectName string  `json:"project_name"`
	URL         string  `json:"url,omitempty"` // where the work happens, when it is a web page

	score float64
}

const (
	skipFor      = 4 * time.Hour
	recentWork   = 48 * time.Hour
	unfinishedIn = 72 * time.Hour // a session put down this recently is worth picking up
)

// Pick returns the single best action, or nil when there is nothing honest
// to suggest.
func Pick(in Input) *Action {
	list := candidates(in)
	if len(list) == 0 {
		return nil
	}
	best := slices.MaxFunc(list, func(a, b Action) int {
		// Equal scores fall back to the key, so the answer never flickers.
		return cmp.Or(cmp.Compare(a.score, b.score), cmp.Compare(b.Key, a.Key))
	})
	return &best
}

func candidates(in Input) []Action {
	projects := map[string]core.Project{}
	var current string // the project worked on most recently
	var currentAt time.Time
	for _, p := range in.Projects {
		projects[p.ID] = p
		if p.State == core.Active && p.LastActivityAt != nil && p.LastActivityAt.After(currentAt) {
			current, currentAt = p.ID, *p.LastActivityAt
		}
	}
	if in.Now.Sub(currentAt) > recentWork {
		current = ""
	}

	history := summarize(in.Feedback, in.Now)
	unfinished := map[string]core.FocusSession{}
	for _, f := range in.Sessions {
		if _, ok := unfinished[f.ActionKey]; !ok && f.ActionKey != "" && f.EndedAt != nil {
			unfinished[f.ActionKey] = f // newest first, so the first one counts
		}
	}
	var out []Action
	add := func(a Action, why reasons) {
		h := history[a.Key]
		if h.hidden {
			return
		}
		if f, ok := unfinished[a.Key]; ok && *f.Outcome != "done" && in.Now.Sub(*f.EndedAt) < unfinishedIn {
			why.add(14, "you already started it")
			if f.NextStep != "" {
				a.SmallStep = f.NextStep // the user's own note on where to pick up
			}
		}
		if !a.Estimated && a.Minutes > 10 && in.Energy == "low" && a.Kind != "practice" {
			a.Minutes = 10
		}
		switch {
		case in.Energy == "low" && a.Minutes <= 15:
			why.add(10, "it is small enough for low energy")
		case in.Energy == "low" && a.Minutes > 30:
			why.add(-14, "")
		case in.Energy == "high" && a.Minutes >= 35:
			why.add(9, "you have the energy for it")
		}
		if in.Minutes > 0 && a.Minutes > in.Minutes {
			if a.Estimated || a.Kind == "practice" {
				why.add(-25, "")
			} else {
				a.Minutes = in.Minutes
			}
		} else if in.Minutes > 0 {
			why.add(4, "it fits the time you have")
		}
		a.score = why.total - 6*float64(h.skips)
		a.Reason = why.sentence()
		out = append(out, a)
	}
	projectReasons := func(p core.Project, why *reasons) {
		if p.ID == current {
			why.add(18, fmt.Sprintf("you worked on %s last", p.Name))
		}
		if p.Importance == 3 {
			why.add(12, fmt.Sprintf("you marked %s as important", p.Name))
		} else if p.Importance == 1 {
			why.add(-6, "")
		}
		if p.Progress != nil && *p.Progress >= 60 && *p.Progress < 100 {
			left := p.MilestonesTotal - p.MilestonesDone
			why.add(float64(*p.Progress)/10, fmt.Sprintf("only %s left in %s", plural(left, "milestone"), p.Name))
		}
	}

	hasTask := map[string]bool{}
	for _, t := range in.Tasks {
		if t.Status != "open" {
			continue
		}
		why := reasons{total: 24}
		if t.ProjectID != nil {
			p := projects[*t.ProjectID]
			// Work in a parked project waits, unless it has a deadline.
			if p.State != core.Active && t.DueOn == nil {
				continue
			}
			hasTask[p.ID] = true
			projectReasons(p, &why)
		}
		if t.DueOn != nil {
			dueReason(*t.DueOn, in.Now, &why)
		}
		if t.EstimateMinutes != nil && *t.EstimateMinutes <= 15 {
			why.add(5, "it is quick")
		}
		a := Action{Key: "task:" + t.ID, Kind: "task", Title: t.Title, SmallStep: t.StartingStep,
			Minutes: 25, ProjectID: t.ProjectID, ProjectName: t.ProjectName}
		if a.SmallStep == "" {
			a.SmallStep = smallStep(t.Title, t.ProjectName)
		}
		if t.EstimateMinutes != nil {
			a.Minutes, a.Estimated = *t.EstimateMinutes, true
		}
		add(a, why)
	}

	// Unfinished edits are the easiest thing to return to: the context is
	// already on disk.
	for _, r := range in.Repositories {
		if r.Ignored || r.MissingSince != nil || r.ProjectID == nil || r.Snapshot.ChangedCount == 0 {
			continue
		}
		p := projects[*r.ProjectID]
		if p.State != core.Active {
			continue
		}
		why := reasons{total: 16}
		why.add(4, fmt.Sprintf("there %s you haven't committed", isAre(r.Snapshot.ChangedCount, "changed file")))
		projectReasons(p, &why)
		a := Action{Key: "repo:" + r.ID, Kind: "repo", Title: "Pick up your unfinished changes in " + p.Name,
			SmallStep: "Open " + p.Name + " and read through what you changed.", Minutes: 25,
			ProjectID: r.ProjectID, ProjectName: p.Name}
		if len(r.Snapshot.Changed) > 0 && r.Snapshot.Changed[0].Status != "deleted" {
			a.SmallStep = fmt.Sprintf("Open %s and look at %s.", p.Name, path.Base(r.Snapshot.Changed[0].Path))
		}
		add(a, why)
	}

	// The next milestone, but only when nothing smaller is written down.
	next := map[string]core.Milestone{}
	for _, m := range in.Milestones {
		if m.CompletedAt != nil {
			continue
		}
		if old, ok := next[m.ProjectID]; !ok || m.Position < old.Position {
			next[m.ProjectID] = m
		}
	}
	for id, m := range next {
		p, ok := projects[id]
		if !ok || p.State != core.Active || hasTask[id] {
			continue
		}
		why := reasons{total: 14}
		why.add(2, "it is the next milestone")
		projectReasons(p, &why)
		add(Action{Key: "milestone:" + m.ID, Kind: "milestone", Title: m.Title, SmallStep: smallStep(m.Title, p.Name),
			Minutes: 25, ProjectID: &m.ProjectID, ProjectName: p.Name}, why)
	}

	if p := in.Practice; p != nil && p.Enabled && !p.Today && p.ThisWeek < p.PerWeek {
		planned := fmt.Sprintf("it would be number %d of the %d you planned this week", p.ThisWeek+1, p.PerWeek)
		if len(p.Due) > 0 {
			d := p.Due[0]
			why := reasons{total: 23}
			why.add(3, "going back to a problem now is what makes it stick")
			add(Action{Key: "practice:" + d.Slug, Kind: "practice", Title: "Solve " + d.Title + " again", ProjectName: "LeetCode",
				SmallStep: "Say out loud how you solved " + d.Title + ". Don't write code yet.", Minutes: 15, URL: problemURL(d.Slug)}, why)
		} else if n := p.Next; n != nil {
			why := reasons{total: 21}
			why.add(3, planned)
			add(Action{Key: "practice:" + n.Slug, Kind: "practice", Title: "Try " + n.Title, ProjectName: "LeetCode",
				SmallStep: "Open the problem and say it back in your own words.",
				Minutes:   map[string]int{"easy": 20, "medium": 35, "hard": 45}[n.Difficulty], URL: problemURL(n.Slug)}, why)
		}
	}

	if in.PendingInbox > 0 {
		why := reasons{total: 4}
		why.add(1, "nothing more pressing is waiting")
		add(Action{Key: "inbox", Kind: "inbox", Title: "Sort the thoughts you captured", SmallStep: "Sort just one of them.",
			Minutes: 5}, why)
	}
	return out
}

func problemURL(slug string) string { return "https://leetcode.com/problems/" + slug + "/" }

type past struct {
	hidden bool
	skips  int
}

func summarize(feedback []core.Feedback, now time.Time) map[string]past {
	out := map[string]past{}
	for _, f := range feedback {
		h := out[f.ActionKey]
		age := now.Sub(f.CreatedAt)
		switch f.Response {
		case "start", "stop":
			h.hidden = false
		case "skip":
			h.hidden = age < skipFor
			h.skips++
		case "done":
			h.hidden = age < skipFor
		}
		out[f.ActionKey] = h
	}
	return out
}

type reason struct {
	weight float64
	text   string
}

type reasons struct {
	total float64
	list  []reason
}

func (r *reasons) add(weight float64, text string) {
	r.total += weight
	if text != "" {
		r.list = append(r.list, reason{weight, text})
	}
}

// sentence names the two reasons that counted most.
func (r *reasons) sentence() string {
	slices.SortStableFunc(r.list, func(a, b reason) int { return cmp.Compare(b.weight, a.weight) })
	var parts []string
	for _, x := range r.list[:min(2, len(r.list))] {
		parts = append(parts, x.text)
	}
	if len(parts) == 0 {
		return "It is on your list, and nothing has a closer deadline."
	}
	s := strings.Join(parts, ", and ")
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:] + "."
}

// DaysUntil counts calendar days from today to a YYYY-MM-DD date.
func DaysUntil(due string, now time.Time) (int, bool) {
	d, err := time.Parse(time.DateOnly, due)
	if err != nil {
		return 0, false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return int(d.Sub(today).Hours() / 24), true
}

func dueReason(due string, now time.Time, why *reasons) {
	days, ok := DaysUntil(due, now)
	switch {
	case !ok:
	case days < 0:
		why.add(48, "its date has passed, so finish it or move it")
	case days == 0:
		why.add(50, "it is due today")
	case days == 1:
		why.add(40, "it is due tomorrow")
	case days <= 3:
		why.add(26, fmt.Sprintf("it is due in %d days", days))
	case days <= 7:
		why.add(12, fmt.Sprintf("it is due in %d days", days))
	}
}

// smallStep makes a two-minute start from the first word of a title. The
// user's own starting step always wins over this.
func smallStep(title, project string) string {
	open := "Open it"
	if project != "" {
		open = "Open " + project
	}
	first, _, _ := strings.Cut(strings.ToLower(title), " ")
	switch first {
	case "implement", "build", "create", "add", "make", "write", "design", "develop", "set":
		if project == "" {
			return "Open a blank file and write one rough line."
		}
		return open + " and create the file you would start in."
	case "fix", "debug", "solve", "investigate":
		return open + " and make the problem happen once."
	case "learn", "study", "read", "revise", "review", "practice", "practise", "understand":
		return "Open the material and read the first paragraph."
	case "refactor", "clean", "remove", "update", "test":
		return open + " and find the place you would change first."
	case "call", "email", "message", "ask", "reply", "send":
		return "Open the conversation and write the first sentence."
	}
	return open + " and write down the first thing you would do."
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func isAre(n int, noun string) string {
	if n == 1 {
		return "is " + plural(n, noun)
	}
	return "are " + plural(n, noun)
}
