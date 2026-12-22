package brief

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"orbit/internal/core"
)

// Facts is what Orbit counted about one day. Nothing in it is interpretation.
type Facts struct {
	Counts     Counts   `json:"counts"`
	WorkedOn   []string `json:"worked_on"`
	Finished   []string `json:"finished"`
	Learned    []string `json:"learned"` // problems tried and pages read
	Unfinished []string `json:"unfinished"`
	Noticed    []string `json:"noticed"` // computed observations
	Next       []string `json:"next"`
}

func (f Facts) empty() bool {
	return len(f.WorkedOn)+len(f.Finished)+len(f.Learned)+len(f.Unfinished) == 0
}

// DayFacts computes the facts of one local day.
func (s *Service) DayFacts(ctx context.Context, from time.Time) (Facts, error) {
	to := from.AddDate(0, 0, 1)
	now := s.Clock().In(s.Loc)
	f := Facts{WorkedOn: []string{}, Finished: []string{}, Learned: []string{}, Unfinished: []string{}, Noticed: []string{}, Next: []string{}}
	w, projects, err := s.period(ctx, from, to)
	if err != nil {
		return f, err
	}
	end := to
	if now.Before(to) {
		end = now
	}
	f.Counts = w.count(from, end)
	add := func(list *[]string, text string) {
		if text != "" && !slices.Contains(*list, text) && len(*list) < 8 {
			*list = append(*list, text)
		}
	}
	all := sessions(w.events, w.sessions, projects, end)
	commits := map[string][]string{} // per project, oldest first
	var order []string
	for _, x := range slices.Backward(all) {
		if _, ok := commits[x.Project]; !ok {
			order = append(order, x.Project)
		}
		commits[x.Project] = append(commits[x.Project], x.Commits...)
	}
	for _, name := range order {
		line := name
		if n := len(commits[name]); n > 0 {
			line += ": " + commits[name][n-1]
			if n > 1 {
				line += fmt.Sprintf(", and %s", countText(n-1, "more commit"))
			}
		}
		add(&f.WorkedOn, line)
	}
	for _, m := range w.milestones {
		add(&f.Finished, "Milestone: "+m.Title)
	}
	for _, t := range w.done {
		add(&f.Finished, t.Title)
	}
	titles := map[string]string{}
	for _, p := range w.problems {
		titles[p.ID] = p.Title
	}
	for _, a := range slices.Backward(w.attempts) {
		verb := map[string]string{"solved": "Solved ", "struggled": "Solved with help: ", "failed": "Tried "}[a.Result]
		add(&f.Learned, verb+titles[a.ProblemID])
	}
	for _, e := range slices.Backward(w.events) {
		if e.Kind == "page_read" {
			add(&f.Learned, "Read "+e.Title)
		}
	}
	for _, x := range w.sessions { // newest first
		if x.Outcome != nil && *x.Outcome != "done" {
			line := x.Title
			if x.NextStep != "" {
				line += ". To pick up: " + x.NextStep
				add(&f.Next, x.NextStep)
			}
			add(&f.Unfinished, line)
		}
	}

	if f.Counts.Focus > 0 {
		add(&f.Noticed, fmt.Sprintf("%d minutes of focus in %s.", f.Counts.Focus, countText(len(w.sessions), "session")))
	}
	names := map[string]bool{}
	for _, x := range all {
		names[x.Project] = true
	}
	if len(names) >= 3 {
		add(&f.Noticed, fmt.Sprintf("You worked on %d different projects.", len(names)))
	}
	for id := range projectIDs(w.events) {
		before, err := s.Store.Events(ctx, from.AddDate(0, 0, -120), from, &id, 1)
		if err != nil {
			return f, err
		}
		if len(before) == 1 {
			if days := int(from.Sub(before[0].OccurredAt).Hours() / 24); days >= 7 {
				add(&f.Noticed, fmt.Sprintf("You came back to %s after %d days.", projects[id].Name, days))
			}
		}
	}
	slices.Sort(f.Noticed[min(1, len(f.Noticed)):]) // map order is random

	open, err := s.Store.Tasks(ctx, "open", "")
	if err != nil {
		return f, err
	}
	for _, t := range open {
		if len(f.Next) < 3 && t.DueOn != nil && *t.DueOn >= to.Format(time.DateOnly) && *t.DueOn <= to.AddDate(0, 0, 3).Format(time.DateOnly) {
			add(&f.Next, t.Title)
		}
	}
	for _, t := range open {
		if len(f.Next) < 3 && t.ProjectID != nil && names[projects[*t.ProjectID].Name] {
			add(&f.Next, t.Title)
		}
	}
	return f, nil
}

func projectIDs(events []core.Event) map[string]bool {
	out := map[string]bool{}
	for _, e := range events {
		if e.ProjectID != nil {
			out[*e.ProjectID] = true
		}
	}
	return out
}

func (s *Service) midnight() time.Time {
	now := s.Clock().In(s.Loc)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Loc)
}

// WriteJournal writes an entry for each of the last days that has none, when
// something happened on it. A day is written once it is over, except today
// after nine in the evening, which is completed on the next run.
func (s *Service) WriteJournal(ctx context.Context) error {
	today := s.midnight()
	for back := 7; back >= 0; back-- {
		day := today.AddDate(0, 0, -back)
		if back == 0 && s.Clock().In(s.Loc).Hour() < 21 {
			break
		}
		if back > 1 { // yesterday is always written again, in case it was still going on
			if _, err := s.Store.JournalDay(ctx, day.Format(time.DateOnly)); err == nil {
				continue
			} else if !errors.Is(err, core.ErrNotFound) {
				return err
			}
		}
		if err := s.writeDay(ctx, day); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeDay(ctx context.Context, day time.Time) error {
	f, err := s.DayFacts(ctx, day)
	if err != nil || f.empty() {
		return err
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return s.Store.SaveJournal(ctx, day.Format(time.DateOnly), raw)
}

// Today returns today's entry, writing it first.
func (s *Service) JournalToday(ctx context.Context) error { return s.writeDay(ctx, s.midnight()) }

// Changelog is one week, in the words of release notes.
type Changelog struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Shipped   []string `json:"shipped"`
	Learned   []string `json:"learned"`
	Fixed     []string `json:"fixed"`
	Started   []string `json:"started"`
	Continued []string `json:"continued"`
	Parked    []string `json:"parked"`
	Next      []string `json:"next"`
	Counts    Counts   `json:"counts"`
}

// Changelog covers the week that contains the given day, Monday to Sunday.
func (s *Service) Changelog(ctx context.Context, date string) (Changelog, error) {
	day := s.midnight()
	if date != "" {
		d, err := time.ParseInLocation(time.DateOnly, date, s.Loc)
		if err != nil {
			return Changelog{}, core.InvalidError("Write the date like 2026-01-31.")
		}
		day = d
	}
	from := day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
	to := from.AddDate(0, 0, 7)
	c := Changelog{From: from.Format(time.DateOnly), To: to.AddDate(0, 0, -1).Format(time.DateOnly), Shipped: []string{}, Learned: []string{}, Fixed: []string{},
		Started: []string{}, Continued: []string{}, Parked: []string{}, Next: []string{}}
	w, projects, err := s.period(ctx, from, to)
	if err != nil {
		return c, err
	}
	end := s.Clock()
	if to.Before(end) {
		end = to
	}
	c.Counts = w.count(from, end)
	add := func(list *[]string, text string) {
		if text != "" && !slices.Contains(*list, text) && len(*list) < 12 {
			*list = append(*list, text)
		}
	}
	with := func(text, project string) string {
		if project == "" {
			return text
		}
		return text + " (" + project + ")"
	}
	in := func(t *time.Time) bool { return t != nil && !t.Before(from) && t.Before(to) }
	for _, p := range projects {
		if p.State == core.Completed && in(p.CompletedAt) {
			add(&c.Shipped, "Finished the project "+p.Name)
		}
		if p.State == core.Parked && in(p.StateChangedAt) {
			add(&c.Parked, p.Name)
		}
	}
	for _, m := range w.milestones {
		add(&c.Shipped, with(m.Title, projects[m.ProjectID].Name))
	}
	for _, t := range w.done {
		add(&c.Shipped, with(t.Title, t.ProjectName))
	}
	titles := map[string]string{}
	for _, p := range w.problems {
		titles[p.ID] = p.Title
	}
	for _, a := range slices.Backward(w.attempts) {
		if a.Result != "failed" {
			add(&c.Learned, "Solved "+titles[a.ProblemID])
		}
	}
	for _, e := range slices.Backward(w.events) {
		switch {
		case e.Kind == "release" || e.Kind == "pr_merged":
			add(&c.Shipped, with(e.Title, e.ProjectName))
		case e.Kind == "commit" && fixCommit.MatchString(e.Title):
			add(&c.Fixed, with(e.Title, e.ProjectName))
		case e.Kind == "page_read":
			add(&c.Learned, "Read "+e.Title)
		}
	}
	for id := range projectIDs(w.events) {
		before, err := s.Store.Events(ctx, time.UnixMilli(0), from, &id, 1)
		if err != nil {
			return c, err
		}
		if len(before) == 0 {
			add(&c.Started, projects[id].Name)
		} else {
			add(&c.Continued, projects[id].Name)
		}
	}
	for _, list := range [][]string{c.Started, c.Continued, c.Parked} {
		slices.Sort(list)
	}
	open, err := s.Store.Tasks(ctx, "open", "")
	if err != nil {
		return c, err
	}
	for _, t := range open {
		if len(c.Next) < 5 && (t.DueOn != nil || t.ProjectID != nil && projects[*t.ProjectID].State == core.Active) {
			add(&c.Next, with(t.Title, t.ProjectName))
		}
	}
	return c, nil
}
