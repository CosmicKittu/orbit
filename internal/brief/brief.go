// Package brief assembles the answers on the homepage from stored records.
// It only reports what was observed or confirmed.
package brief

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"orbit/internal/calendar"
	"orbit/internal/core"
	"orbit/internal/github"
	"orbit/internal/practice"
	"orbit/internal/recommend"
)

const (
	maxRemember = 4
	maxWins     = 5
	maxToday    = 12
	winDays     = 14
)

type Store interface {
	core.ProjectStore
	core.TaskStore
	core.IdeaStore
	core.CaptureStore
	core.ActivityStore
	core.RepositoryStore
	core.SettingsStore
	core.FocusStore
	core.PracticeStore
	core.SearchStore
	core.JournalStore
}

type Service struct {
	Store    Store
	Loc      *time.Location
	Clock    func() time.Time
	Practice *practice.Service
	GitHub   *github.Client // may be nil
}

func (s *Service) open() []github.Item {
	if s.GitHub == nil {
		return nil
	}
	return s.GitHub.Open()
}

func New(store Store, loc *time.Location) *Service {
	return &Service{Store: store, Loc: loc, Clock: time.Now,
		Practice: &practice.Service{Store: store, Loc: loc, Clock: time.Now, Client: practice.NewLeetCode()}}
}

type Home struct {
	Now      *recommend.Action `json:"now"`
	LeftOff  *LeftOff          `json:"left_off"`
	Today    Counts            `json:"today"`
	Week     Counts            `json:"week"` // the last seven days, today included
	Wins     []Moment          `json:"wins"`
	Remember []Reminder        `json:"remember"`
	Projects []core.Project    `json:"projects"` // active only
	Timeline []Moment          `json:"timeline"` // today, newest first
	Inbox    int               `json:"inbox"`
	Limit    int               `json:"active_limit"`

	Focus     *core.FocusSession `json:"focus"`
	Energy    *core.Energy       `json:"energy"`
	Practice  PracticeGlance     `json:"practice"`
	AwayDays  int                `json:"away_days"` // 7 or more after a long break, otherwise 0
	Switching *Switching         `json:"switching"`
	Break     string             `json:"break"`  // one idea for a real break
	Coming    *Coming            `json:"coming"` // the next calendar event, when it is soon
}

// Coming is a calendar event in the next hours.
type Coming struct {
	Title   string    `json:"title"`
	At      time.Time `json:"at"`
	Minutes int       `json:"minutes"`
}

// PracticeGlance is the small practice line on the homepage.
type PracticeGlance struct {
	Enabled  bool                `json:"enabled"`
	Today    bool                `json:"today"`
	ThisWeek int                 `json:"this_week"`
	PerWeek  int                 `json:"per_week"`
	Due      *core.Problem       `json:"due"`
	Next     *practice.Suggested `json:"next"`
}

// Switching describes moving between several projects in a short time.
type Switching struct {
	Projects  int     `json:"projects"`
	Name      string  `json:"name"` // where it started
	Objective string  `json:"objective"`
	ProjectID *string `json:"project_id"`
}

type LeftOff struct {
	Project    core.Project      `json:"project"`
	Repository *core.Repository  `json:"repository"`
	Files      []string          `json:"files"`
	FilesFrom  string            `json:"files_from"` // changes | commit | ""
	Commits    []core.CommitInfo `json:"commits"`
	Tasks      []core.Task       `json:"tasks"`
	NextStep   string            `json:"next_step"` // what you wrote when you last stopped
	Pages      []Page            `json:"pages"`     // read around then
}

type Counts struct {
	Commits    int `json:"commits"`
	Problems   int `json:"problems"`
	Focus      int `json:"focus_minutes"`
	Tasks      int `json:"tasks"`
	Milestones int `json:"milestones"`
	Coding     int `json:"coding_minutes"`   // time in editors and terminals, not proof of progress
	Learning   int `json:"learning_minutes"` // time on learning pages, not proof of learning
}

type Moment struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"` // commit | edit | task | milestone | problem | focus | fix | return
	Text      string    `json:"text"`
	Project   string    `json:"project"`
	ProjectID *string   `json:"project_id"`
}

type Reminder struct {
	Kind      string  `json:"kind"` // deadline | quiet | unpushed | uncommitted | idea
	Text      string  `json:"text"`
	Detail    string  `json:"detail"`
	ProjectID *string `json:"project_id"`
	URL       string  `json:"url,omitempty"`
}

// data is one consistent read of what both Home and Now need.
type data struct {
	now        time.Time
	settings   core.Settings
	projects   []core.Project
	open       []core.Task
	milestones []core.Milestone
	repos      []core.Repository
	inbox      int
	pick       *recommend.Action
	focus      *core.FocusSession
	sessions   []core.FocusSession
	energy     *core.Energy
	practice   practice.Summary
	calendar   []core.Event // the next two weeks, soonest first
	coming     *Coming
}

func (s *Service) load(ctx context.Context, minutes int) (d data, err error) {
	d.now = s.Clock().In(s.Loc)
	if d.settings, err = s.Store.Settings(ctx); err != nil {
		return
	}
	if d.projects, err = s.Store.Projects(ctx); err != nil {
		return
	}
	if d.open, err = s.Store.Tasks(ctx, "open", ""); err != nil {
		return
	}
	if d.milestones, err = s.Store.AllMilestones(ctx); err != nil {
		return
	}
	if d.repos, err = s.Store.Repositories(ctx); err != nil {
		return
	}
	if d.inbox, err = s.Store.PendingSuggestions(ctx); err != nil {
		return
	}
	if d.focus, err = s.Store.CurrentFocus(ctx); err != nil {
		return
	}
	if d.sessions, err = s.Store.FocusSince(ctx, d.now.AddDate(0, 0, -14)); err != nil {
		return
	}
	if d.energy, err = s.Store.Energy(ctx); err != nil {
		return
	}
	if d.practice, err = s.Practice.Summary(ctx); err != nil {
		return
	}
	feedback, err := s.Store.FeedbackSince(ctx, d.now.Add(-48*time.Hour))
	if err != nil {
		return
	}
	if d.calendar, err = s.Store.Events(ctx, d.now, d.now.AddDate(0, 0, 14), nil, 500); err != nil {
		return
	}
	d.calendar = slices.DeleteFunc(d.calendar, func(e core.Event) bool { return e.Kind != "calendar" })
	slices.Reverse(d.calendar)
	for _, e := range d.calendar {
		if n := int(e.OccurredAt.Sub(d.now).Minutes()); !detail(e).AllDay && n <= 180 {
			d.coming = &Coming{e.Title, e.OccurredAt, n}
			// Suggest what fits before it, with a few minutes to get there.
			if minutes == 0 && n >= 15 && n <= 95 {
				minutes = n - 5
			}
			break
		}
	}
	energy := ""
	if d.energy != nil {
		energy = d.energy.Level
	}
	d.pick = recommend.Pick(recommend.Input{Energy: energy, Minutes: minutes, Sessions: d.sessions, Practice: &d.practice, Now: d.now, Projects: d.projects, Tasks: d.open, Milestones: d.milestones,
		Repositories: d.repos, Feedback: feedback, PendingInbox: d.inbox})
	return
}

// Now returns the running focus session, if any, and the single
// recommendation, if any. minutes is the time available, or 0.
func (s *Service) Now(ctx context.Context, minutes int) (*core.FocusSession, *recommend.Action, error) {
	d, err := s.load(ctx, minutes)
	return d.focus, d.pick, err
}

func (s *Service) Home(ctx context.Context) (Home, error) {
	d, err := s.load(ctx, 0)
	if err != nil {
		return Home{}, err
	}
	ideas, err := s.Store.Ideas(ctx)
	if err != nil {
		return Home{}, err
	}
	done, err := s.Store.Tasks(ctx, "done", "")
	if err != nil {
		return Home{}, err
	}
	// The last 90 days are enough to notice a return after a long break.
	events, err := s.Store.Events(ctx, d.now.AddDate(0, 0, -90), d.now.Add(time.Minute), nil, 5000)
	if err != nil {
		return Home{}, err
	}
	attempts, err := s.Store.AttemptsSince(ctx, d.now.AddDate(0, 0, -90))
	if err != nil {
		return Home{}, err
	}
	decisions, err := s.Store.Decisions(ctx)
	if err != nil {
		return Home{}, err
	}
	names := map[string]core.Project{}
	h := Home{Now: d.pick, Inbox: d.inbox, Limit: d.settings.ActiveLimit, Projects: []core.Project{}}
	for _, p := range d.projects {
		names[p.ID] = p
		if p.State == core.Active {
			h.Projects = append(h.Projects, p)
		}
	}
	midnight := time.Date(d.now.Year(), d.now.Month(), d.now.Day(), 0, 0, 0, 0, s.Loc)
	if h.LeftOff = leftOff(d); h.LeftOff != nil {
		h.LeftOff.Pages = pagesBefore(events, *h.LeftOff.Project.LastActivityAt)
	}
	work := work{events, done, d.milestones, attempts, d.practice.Problems, d.sessions}
	h.Focus, h.Energy = d.focus, d.energy
	h.Practice = PracticeGlance{Enabled: d.practice.Enabled, Today: d.practice.Today, ThisWeek: d.practice.ThisWeek, PerWeek: d.practice.PerWeek, Next: d.practice.Next}
	if len(d.practice.Due) > 0 {
		h.Practice.Due = &d.practice.Due[0]
	}
	h.Coming = d.coming
	h.AwayDays = awayDays(work, d.now)
	h.Switching = switching(events, names, d.now)
	if n := len(d.settings.Breaks); n > 0 {
		h.Break = d.settings.Breaks[(d.now.YearDay()*24+d.now.Hour())%n]
	}
	h.Today = work.count(midnight, d.now)
	h.Week = work.count(midnight.AddDate(0, 0, -6), d.now)
	h.Wins = wins(work, names, d.now, d.settings.QuietAfterDays)
	h.Timeline = timeline(work, names, midnight, maxToday)
	h.Remember = remember(d, ideas, s.open(), decisions)
	return h, nil
}

// leftOff describes the project with the most recent real activity.
func leftOff(d data) *LeftOff {
	var out *LeftOff
	for _, p := range d.projects { // already newest activity first
		if p.LastActivityAt != nil && p.State != core.Completed {
			out = &LeftOff{Project: p, Files: []string{}, Commits: []core.CommitInfo{}, Tasks: []core.Task{}}
			break
		}
	}
	if out == nil {
		return nil
	}
	for _, r := range d.repos { // also newest first
		if r.ProjectID != nil && *r.ProjectID == out.Project.ID && !r.Ignored {
			out.Repository = &r
			break
		}
	}
	if r := out.Repository; r != nil {
		out.Commits = append(out.Commits, r.Snapshot.MyCommits[:min(3, len(r.Snapshot.MyCommits))]...)
		for _, f := range r.Snapshot.Changed[:min(5, len(r.Snapshot.Changed))] {
			out.Files, out.FilesFrom = append(out.Files, f.Path), "changes"
		}
		if len(out.Files) == 0 && len(r.Snapshot.MyCommits) > 0 {
			files := r.Snapshot.MyCommits[0].Files
			if len(files) > 0 {
				out.Files, out.FilesFrom = append(out.Files, files[:min(5, len(files))]...), "commit"
			}
		}
	}
	for _, f := range d.sessions {
		if f.ProjectID != nil && *f.ProjectID == out.Project.ID && f.EndedAt != nil {
			if *f.Outcome != "done" {
				out.NextStep = f.NextStep
			}
			break
		}
	}
	for _, t := range d.open {
		if t.ProjectID != nil && *t.ProjectID == out.Project.ID && len(out.Tasks) < 3 {
			out.Tasks = append(out.Tasks, t)
		}
	}
	return out
}

// work is everything that counts as having done something.
type work struct {
	events     []core.Event // newest first
	done       []core.Task
	milestones []core.Milestone
	attempts   []core.Attempt // newest first
	problems   []core.Problem
	sessions   []core.FocusSession // newest first
}

// Minutes is how long a session really lasted. A running session counts up
// to now, but never past what was planned.
func Minutes(f core.FocusSession, now time.Time) int {
	end := now
	if f.EndedAt != nil {
		end = *f.EndedAt
	} else if planned := f.StartedAt.Add(time.Duration(f.PlannedMinutes) * time.Minute); planned.Before(now) {
		end = planned
	}
	return max(0, int(end.Sub(f.StartedAt).Minutes()))
}

func (w work) count(since, now time.Time) (c Counts) {
	coding, learning := 0, 0
	for _, e := range w.events {
		if e.OccurredAt.Before(since) {
			continue
		}
		switch e.Kind {
		case "commit":
			c.Commits++
		case "app_used":
			if u := usageOf(e); u.Category == "coding" {
				coding += u.Seconds
			}
		case "page_read":
			learning += usageOf(e).Seconds
		}
	}
	c.Coding, c.Learning = coding/60, learning/60
	for _, t := range w.done {
		if t.CompletedAt != nil && !t.CompletedAt.Before(since) {
			c.Tasks++
		}
	}
	for _, m := range w.milestones {
		if m.CompletedAt != nil && !m.CompletedAt.Before(since) {
			c.Milestones++
		}
	}
	solved := map[string]bool{}
	for _, a := range w.attempts {
		if a.Result != "failed" && !a.At.Before(since) {
			solved[a.ProblemID] = true
		}
	}
	c.Problems = len(solved)
	for _, f := range w.sessions {
		if !f.StartedAt.Before(since) {
			c.Focus += Minutes(f, now)
		}
	}
	return c
}

// awayDays is the length of the current break when it is a week or more and
// something happened before it. Otherwise it is 0.
func awayDays(w work, now time.Time) int {
	var last time.Time
	see := func(t time.Time) {
		if t.After(last) {
			last = t
		}
	}
	for _, e := range w.events {
		// Having a program open is not yet doing something, and calendar
		// entries happen without anyone.
		if e.Kind != "app_used" && e.Kind != "calendar" && e.Source != "phone" || e.ProjectID != nil {
			see(e.OccurredAt)
		}
	}
	for _, a := range w.attempts {
		see(a.At)
	}
	for _, f := range w.sessions {
		see(f.StartedAt)
	}
	for _, t := range w.done {
		if t.CompletedAt != nil {
			see(*t.CompletedAt)
		}
	}
	for _, m := range w.milestones {
		if m.CompletedAt != nil {
			see(*m.CompletedAt)
		}
	}
	if days := int(now.Sub(last).Hours() / 24); !last.IsZero() && days >= 7 {
		return days
	}
	return 0
}

// switching notices four or more moves between at least three projects in
// three hours, and remembers where it began.
func switching(events []core.Event, projects map[string]core.Project, now time.Time) *Switching {
	seen := map[string]bool{}
	moves, last, first := 0, "", ""
	for _, e := range slices.Backward(events) {
		if e.ProjectID == nil || now.Sub(e.OccurredAt) > 3*time.Hour {
			continue
		}
		if first == "" {
			first = *e.ProjectID
		}
		if last != "" && *e.ProjectID != last {
			moves++
		}
		last = *e.ProjectID
		seen[last] = true
	}
	if moves < 4 || len(seen) < 3 {
		return nil
	}
	p := projects[first]
	return &Switching{Projects: len(seen), Name: p.Name, Objective: p.Objective, ProjectID: &p.ID}
}

var fixCommit = regexp.MustCompile(`(?i)^(?:fix(?:es|ed)?|bugfix|hotfix)\b(?:\([^)]*\))?!?:?\s+\S`)

// wins picks recent accomplishments. Every line comes from a completed item,
// a commit message, or a measured gap between two dates.
func wins(w work, projects map[string]core.Project, now time.Time, quietDays int) []Moment {
	since := now.AddDate(0, 0, -winDays)
	var out []Moment
	for _, m := range w.milestones {
		if m.CompletedAt != nil && m.CompletedAt.After(since) {
			out = append(out, Moment{*m.CompletedAt, "milestone", m.Title, projects[m.ProjectID].Name, &m.ProjectID})
		}
	}
	for _, t := range w.done {
		if t.CompletedAt != nil && t.CompletedAt.After(since) {
			out = append(out, Moment{*t.CompletedAt, "task", t.Title, t.ProjectName, t.ProjectID})
		}
	}
	titles := map[string]core.Problem{}
	for _, p := range w.problems {
		titles[p.ID] = p
	}
	for _, a := range w.attempts {
		if a.Result != "failed" && a.At.After(since) {
			p := titles[a.ProblemID]
			label := "LeetCode"
			if p.Difficulty != "" {
				label += ", " + p.Difficulty
			}
			out = append(out, Moment{a.At, "problem", "Solved " + p.Title, label, nil})
		}
	}
	newer := map[string]time.Time{} // per project, the event after the one being read
	for _, e := range w.events {    // newest first
		if e.Kind == "commit" && e.OccurredAt.After(since) && fixCommit.MatchString(e.Title) {
			out = append(out, Moment{e.OccurredAt, "fix", e.Title, e.ProjectName, e.ProjectID})
		}
		if e.Kind == "pr_merged" && e.OccurredAt.After(since) {
			out = append(out, Moment{e.OccurredAt, "merge", e.Title, e.ProjectName, e.ProjectID})
		}
		if e.ProjectID == nil {
			continue
		}
		if next, ok := newer[*e.ProjectID]; ok && next.After(since) {
			if days := int(next.Sub(e.OccurredAt).Hours() / 24); days >= quietDays {
				out = append(out, Moment{next, "return", fmt.Sprintf("Came back after %d days", days), e.ProjectName, e.ProjectID})
			}
		}
		newer[*e.ProjectID] = e.OccurredAt
	}
	rank := map[string]int{"milestone": 0, "return": 1, "problem": 2, "task": 2, "merge": 2, "fix": 3}
	slices.SortStableFunc(out, func(a, b Moment) int {
		return cmp.Or(cmp.Compare(rank[a.Kind], rank[b.Kind]), b.At.Compare(a.At))
	})
	out = out[:min(maxWins, len(out))]
	slices.SortStableFunc(out, func(a, b Moment) int { return b.At.Compare(a.At) })
	return append([]Moment{}, out...)
}

func timeline(w work, projects map[string]core.Project, midnight time.Time, limit int) []Moment {
	out := []Moment{}
	type group struct {
		index int
		files map[string]bool
		first string
	}
	groups := map[string]*group{} // edits in one project and hour become one line
	for _, e := range w.events {
		if e.OccurredAt.Before(midnight) || e.Kind == "app_used" || e.Kind == "calendar" || e.Source == "phone" {
			continue
		}
		if e.Kind != "file_changed" {
			out = append(out, Moment{e.OccurredAt, e.Kind, e.Title, e.ProjectName, e.ProjectID})
			continue
		}
		key := e.ProjectName + e.OccurredAt.Format("15")
		g := groups[key]
		if g == nil {
			g = &group{index: len(out), files: map[string]bool{}, first: path.Base(e.Title)}
			groups[key] = g
			out = append(out, Moment{e.OccurredAt, "edit", "", e.ProjectName, e.ProjectID})
		}
		g.files[e.Title] = true
	}
	for _, g := range groups {
		text := "Edited " + g.first
		if n := len(g.files) - 1; n == 1 {
			text += " and 1 other file"
		} else if n > 1 {
			text += fmt.Sprintf(" and %d other files", n)
		}
		out[g.index].Text = text
	}
	for _, t := range w.done {
		if t.CompletedAt != nil && !t.CompletedAt.Before(midnight) {
			out = append(out, Moment{*t.CompletedAt, "task", "Finished: " + t.Title, t.ProjectName, t.ProjectID})
		}
	}
	for _, m := range w.milestones {
		if m.CompletedAt != nil && !m.CompletedAt.Before(midnight) {
			out = append(out, Moment{*m.CompletedAt, "milestone", "Milestone reached: " + m.Title, projects[m.ProjectID].Name, &m.ProjectID})
		}
	}
	titles := map[string]string{}
	for _, p := range w.problems {
		titles[p.ID] = p.Title
	}
	for _, a := range w.attempts {
		if !a.At.Before(midnight) {
			text := "Worked on " + titles[a.ProblemID]
			if a.Result == "solved" {
				text = "Solved " + titles[a.ProblemID]
			}
			out = append(out, Moment{a.At, "problem", text, "LeetCode", nil})
		}
	}
	for _, f := range w.sessions {
		if f.EndedAt != nil && !f.StartedAt.Before(midnight) {
			if n := Minutes(f, *f.EndedAt); n >= 1 {
				out = append(out, Moment{*f.EndedAt, "focus", fmt.Sprintf("Focused for %d min: %s", n, f.Title), f.ProjectName, f.ProjectID})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Moment) int { return b.At.Compare(a.At) })
	return out[:min(limit, len(out))]
}

// remember lists a few things that are easy to lose track of, most pressing
// first. What is already recommended above is left out.
func remember(d data, ideas []core.Idea, open []github.Item, decisions []core.Decision) []Reminder {
	out := []Reminder{}
	recommended := ""
	if d.pick != nil {
		recommended = d.pick.Key
	}
	for _, t := range d.open { // soonest date first
		if t.DueOn == nil || "task:"+t.ID == recommended || len(out) >= 2 {
			continue
		}
		if days, ok := recommend.DaysUntil(*t.DueOn, d.now); ok && days <= 7 {
			out = append(out, Reminder{"deadline", t.Title, dueText(days), t.ProjectID, ""})
		}
	}
	for _, e := range d.calendar {
		if detail(e).Deadline && len(out) < 3 {
			at := e.OccurredAt.In(d.now.Location())
			if days, ok := recommend.DaysUntil(at.Format(time.DateOnly), d.now); ok && days <= 7 {
				text := strings.Replace(dueText(days), "due ", "", 1)
				out = append(out, Reminder{"event", e.Title, text + ", in your calendar", nil, ""})
			}
		}
	}
	for _, x := range decisions {
		if days, ok := recommend.DaysUntil(deref(x.RevisitOn), d.now); ok && days <= 0 && x.Outcome == "" {
			out = append(out, Reminder{"decision", x.Title, "you wanted to look at this decision again", x.ProjectID, ""})
			break
		}
	}
	projects := map[string]core.Project{}
	quiet := 0
	for _, p := range slices.Backward(d.projects) { // longest quiet first
		projects[p.ID] = p
		if p.State != core.Active || quiet >= 2 {
			continue
		}
		since := p.CreatedAt
		if p.LastActivityAt != nil {
			since = *p.LastActivityAt
		}
		if days := int(d.now.Sub(since).Hours() / 24); days >= d.settings.QuietAfterDays {
			quiet++
			out = append(out, Reminder{"quiet", p.Name, fmt.Sprintf("quiet for %d days", days), &p.ID, ""})
		}
	}
	var unpushed, uncommitted bool
	for _, r := range d.repos {
		if r.Ignored || r.MissingSince != nil || r.ProjectID == nil || r.LastActivityAt == nil {
			continue
		}
		days := int(d.now.Sub(*r.LastActivityAt).Hours() / 24)
		p := projects[*r.ProjectID]
		if !unpushed && r.Snapshot.Ahead > 0 && days >= 2 {
			unpushed = true
			out = append(out, Reminder{"unpushed", p.Name, countText(r.Snapshot.Ahead, "commit") + " not pushed yet", r.ProjectID, ""})
		}
		// Active projects with changes are already offered as an action.
		if !uncommitted && p.State == core.Noticed && days >= d.settings.QuietAfterDays && hasTrackedChange(r) {
			uncommitted = true
			out = append(out, Reminder{"uncommitted", p.Name, fmt.Sprintf("changes left uncommitted %d days ago", days), r.ProjectID, ""})
		}
	}
	for _, i := range open { // the longest waiting pull request comes last
		if days := int(d.now.Sub(i.UpdatedAt).Hours() / 24); i.Kind == "pull" && days >= 3 {
			out = append(out, Reminder{"github", i.Title, fmt.Sprintf("open pull request in %s, no news for %d days", i.Repo, days), nil, i.URL})
			break
		}
	}
	// One parked idea resurfaces each week, in turn.
	var old []core.Idea
	for _, i := range ideas {
		if d.now.Sub(i.CreatedAt) >= 7*24*time.Hour {
			old = append(old, i)
		}
	}
	if len(old) > 0 {
		_, week := d.now.ISOWeek()
		i := old[week%len(old)]
		out = append(out, Reminder{"idea", i.Title, "an idea from " + i.CreatedAt.In(d.now.Location()).Format("2 January"), i.ProjectID, ""})
	}
	return out[:min(maxRemember, len(out))]
}

func hasTrackedChange(r core.Repository) bool {
	return slices.ContainsFunc(r.Snapshot.Changed, func(f core.ChangedFile) bool { return f.Status != "untracked" })
}

func dueText(days int) string {
	switch {
	case days < -1:
		return fmt.Sprintf("the date passed %d days ago", -days)
	case days == -1:
		return "the date was yesterday"
	case days == 0:
		return "due today"
	case days == 1:
		return "due tomorrow"
	}
	return fmt.Sprintf("due in %d days", days)
}

func countText(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Export gathers every stored record for a JSON download.
func (s *Service) Export(ctx context.Context) (map[string]any, error) {
	out := map[string]any{"exported_at": s.Clock().UTC(), "format": 1}
	var err error
	put := func(key string, v any, e error) {
		out[key] = v
		if err == nil {
			err = e
		}
	}
	projects, e := s.Store.Projects(ctx)
	put("projects", projects, e)
	milestones, e := s.Store.AllMilestones(ctx)
	put("milestones", milestones, e)
	tasks, e := s.Store.Tasks(ctx, "", "")
	put("tasks", tasks, e)
	ideas, e := s.Store.Ideas(ctx)
	put("ideas", ideas, e)
	captures, e := s.Store.Captures(ctx, false, -1)
	put("captures", captures, e)
	repos, e := s.Store.Repositories(ctx)
	put("repositories", repos, e)
	events, e := s.Store.Events(ctx, time.UnixMilli(0), s.Clock().AddDate(1, 0, 0), nil, -1)
	put("activity", events, e)
	focus, e := s.Store.FocusSince(ctx, time.UnixMilli(0))
	put("focus_sessions", focus, e)
	problems, e := s.Store.Problems(ctx)
	put("problems", problems, e)
	attempts, e := s.Store.AttemptsSince(ctx, time.UnixMilli(0))
	put("problem_attempts", attempts, e)
	journal, e := s.Store.Journal(ctx, -1)
	put("journal", journal, e)
	decisions, e := s.Store.Decisions(ctx)
	put("decisions", decisions, e)
	settings, e := s.Store.Settings(ctx)
	put("settings", settings, e)
	return out, err
}

func detail(e core.Event) (d calendar.Detail) {
	_ = json.Unmarshal(e.Payload, &d)
	return d
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
