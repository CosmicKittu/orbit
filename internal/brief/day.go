package brief

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"orbit/internal/core"
)

const sessionGap = 90 * time.Minute // a longer pause starts a new session; commits alone can be an hour apart

// Usage is the payload of app and page events.
type Usage struct {
	Seconds  int    `json:"seconds"`
	Category string `json:"category"` // coding | browsing | learning | other
	URL      string `json:"url"`
	Count    int    `json:"count"`  // launches or pickups
	Choice   string `json:"choice"` // at a pause: back | open
}

// Usage reads the time spent from an event, if it has any.
func (s *Service) Usage(e core.Event) Usage { return usageOf(e) }

func usageOf(e core.Event) (u Usage) {
	_ = json.Unmarshal(e.Payload, &u) // other events simply have none
	return u
}

// Session is related work on one project, however many programs it took.
type Session struct {
	From      time.Time `json:"from"`
	To        time.Time `json:"to"`
	ProjectID string    `json:"project_id"`
	Project   string    `json:"project"`
	Minutes   int       `json:"minutes"` // measured in applications; 0 without ActivityWatch
	Commits   []string  `json:"commits"`
	Files     int       `json:"files"`
	Apps      []string  `json:"apps"`
	Pages     []string  `json:"pages"` // read during the session
	Focus     int       `json:"focus_minutes"`

	seconds int
	files   map[string]bool
}

type AppTime struct {
	App      string `json:"app"`
	Category string `json:"category"`
	Minutes  int    `json:"minutes"`
}

type Day struct {
	Date     string    `json:"date"`
	Counts   Counts    `json:"counts"`
	Sessions []Session `json:"sessions"` // newest first
	Moments  []Moment  `json:"moments"`  // newest first
	Apps     []AppTime `json:"apps"`     // most used first
	Phone    *Phone    `json:"phone"`    // nil without a paired phone
}

// Phone is one day on the phone, stated neutrally.
type Phone struct {
	Minutes     int       `json:"minutes"`
	Distracting int       `json:"distracting_minutes"`
	Pickups     int       `json:"pickups"`
	Launches    int       `json:"launches"`
	WentBack    int       `json:"went_back"` // chose to go back at the pause
	Opened      int       `json:"opened"`    // chose to open anyway
	Apps        []AppTime `json:"apps"`
}

func phone(events []core.Event) *Phone {
	var p *Phone
	sums := map[string]*AppTime{}
	total, distracting := 0, 0
	for _, e := range events {
		if e.Source != "phone" {
			continue
		}
		if p == nil {
			p = &Phone{Apps: []AppTime{}}
		}
		u := usageOf(e)
		switch e.Kind {
		case "phone_used":
			total += u.Seconds
			p.Launches += u.Count
			if u.Category == "distracting" {
				distracting += u.Seconds
			}
			if sums[e.Title] == nil {
				sums[e.Title] = &AppTime{App: e.Title, Category: u.Category}
			}
			sums[e.Title].Minutes += u.Seconds // seconds until the end
		case "phone_pickups":
			p.Pickups += u.Count
		case "phone_pause":
			if u.Choice == "back" {
				p.WentBack++
			} else {
				p.Opened++
			}
		}
	}
	if p == nil {
		return nil
	}
	p.Minutes, p.Distracting = total/60, distracting/60
	for _, a := range sums {
		if a.Minutes /= 60; a.Minutes > 0 {
			p.Apps = append(p.Apps, *a)
		}
	}
	slices.SortFunc(p.Apps, func(a, b AppTime) int { return cmp.Or(b.Minutes-a.Minutes, cmp.Compare(a.App, b.App)) })
	return p
}

// sessions groups events by project and time.
func sessions(events []core.Event, focus []core.FocusSession, projects map[string]core.Project, now time.Time) []Session {
	type item struct {
		from, to time.Time
		event    *core.Event
		focus    *core.FocusSession
		project  string
	}
	var items []item
	for i := range events {
		e := &events[i]
		x := item{from: e.OccurredAt, to: e.OccurredAt, event: e}
		if e.EndedAt != nil {
			x.to = *e.EndedAt
		}
		if e.ProjectID != nil {
			x.project = *e.ProjectID
		} else if e.Kind != "page_read" {
			continue
		}
		items = append(items, x)
	}
	for i := range focus {
		f := &focus[i]
		if f.ProjectID != nil {
			items = append(items, item{f.StartedAt, f.StartedAt.Add(time.Duration(Minutes(*f, now)) * time.Minute), nil, f, *f.ProjectID})
		}
	}
	slices.SortStableFunc(items, func(a, b item) int { return a.from.Compare(b.from) })

	var out []*Session
	open := map[string]*Session{}
	for _, x := range items {
		if x.project == "" {
			continue
		}
		s := open[x.project]
		if s == nil || x.from.Sub(s.To) > sessionGap {
			s = &Session{From: x.from, To: x.to, ProjectID: x.project, Project: projects[x.project].Name, Commits: []string{}, Apps: []string{}, Pages: []string{}, files: map[string]bool{}}
			open[x.project] = s
			out = append(out, s)
		}
		if x.to.After(s.To) {
			s.To = x.to
		}
		switch {
		case x.focus != nil:
			s.Focus += Minutes(*x.focus, now)
		case x.event.Kind == "commit":
			s.Commits = append(s.Commits, x.event.Title)
		case x.event.Kind == "file_changed":
			s.files[x.event.Title] = true
		case x.event.Kind == "app_used":
			s.seconds += usageOf(*x.event).Seconds
			if !slices.Contains(s.Apps, x.event.Title) {
				s.Apps = append(s.Apps, x.event.Title)
			}
		}
	}
	// Reading belongs to the work it happened in the middle of.
	for _, x := range items {
		if x.project != "" {
			continue
		}
		for _, s := range out {
			if !x.from.Before(s.From.Add(-10*time.Minute)) && !x.from.After(s.To.Add(10*time.Minute)) {
				if !slices.Contains(s.Pages, x.event.Title) {
					s.Pages = append(s.Pages, x.event.Title)
				}
				break
			}
		}
	}
	list := []Session{}
	for _, s := range out {
		s.Minutes, s.Files = s.seconds/60, len(s.files)
		list = append(list, *s)
	}
	slices.SortStableFunc(list, func(a, b Session) int { return b.From.Compare(a.From) })
	return list
}

func appTimes(events []core.Event) []AppTime {
	type key struct{ app, category string }
	sums := map[key]int{}
	for _, e := range events {
		if e.Kind == "app_used" {
			u := usageOf(e)
			sums[key{e.Title, u.Category}] += u.Seconds
		}
	}
	out := []AppTime{}
	for k, s := range sums {
		if s >= 60 {
			out = append(out, AppTime{k.app, k.category, s / 60})
		}
	}
	slices.SortFunc(out, func(a, b AppTime) int { return cmp.Or(b.Minutes-a.Minutes, cmp.Compare(a.App, b.App)) })
	return out
}

func (s *Service) period(ctx context.Context, from, to time.Time) (w work, projects map[string]core.Project, err error) {
	list, err := s.Store.Projects(ctx)
	if err != nil {
		return
	}
	projects = map[string]core.Project{}
	for _, p := range list {
		projects[p.ID] = p
	}
	if w.events, err = s.Store.Events(ctx, from, to, nil, 20000); err != nil {
		return
	}
	done, err := s.Store.Tasks(ctx, "done", "")
	if err != nil {
		return
	}
	in := func(t *time.Time) bool { return t != nil && !t.Before(from) && t.Before(to) }
	for _, t := range done {
		if in(t.CompletedAt) {
			w.done = append(w.done, t)
		}
	}
	all, err := s.Store.AllMilestones(ctx)
	if err != nil {
		return
	}
	for _, m := range all {
		if in(m.CompletedAt) {
			w.milestones = append(w.milestones, m)
		}
	}
	attempts, err := s.Store.AttemptsSince(ctx, from)
	if err != nil {
		return
	}
	for _, a := range attempts {
		if in(&a.At) {
			w.attempts = append(w.attempts, a)
		}
	}
	if w.problems, err = s.Store.Problems(ctx); err != nil {
		return
	}
	focus, err := s.Store.FocusSince(ctx, from)
	if err != nil {
		return
	}
	for _, f := range focus {
		if in(&f.StartedAt) {
			w.sessions = append(w.sessions, f)
		}
	}
	return
}

// Day describes one calendar day, given as YYYY-MM-DD, or today when empty.
func (s *Service) Day(ctx context.Context, date string) (Day, error) {
	now := s.Clock().In(s.Loc)
	if date == "" {
		date = now.Format(time.DateOnly)
	}
	from, err := time.ParseInLocation(time.DateOnly, date, s.Loc)
	if err != nil {
		return Day{}, core.InvalidError("Write the date like 2026-01-31.")
	}
	w, projects, err := s.period(ctx, from, from.AddDate(0, 0, 1))
	if err != nil {
		return Day{}, err
	}
	return Day{Date: date, Counts: w.count(from, now), Sessions: sessions(w.events, w.sessions, projects, now),
		Moments: timeline(w, projects, from, 300), Apps: appTimes(w.events), Phone: phone(w.events)}, nil
}

// Page is something read in the browser.
type Page struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// pagesBefore returns what was read shortly before a moment of work.
func pagesBefore(events []core.Event, at time.Time) []Page {
	out := []Page{}
	for _, e := range events { // newest first
		if e.Kind != "page_read" || e.OccurredAt.After(at.Add(15*time.Minute)) || at.Sub(e.OccurredAt) > 3*time.Hour {
			continue
		}
		p := Page{e.Title, usageOf(e).URL}
		if !slices.Contains(out, p) && len(out) < 4 {
			out = append(out, p)
		}
	}
	return out
}
