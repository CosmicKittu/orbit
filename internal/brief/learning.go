package brief

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"orbit/internal/core"
)

// Learning shows what the records say about someone's skills. It counts what
// happened and gives no grades, because nothing here can measure ability.
type Learning struct {
	Languages []Skill     `json:"languages"`
	Topics    []Skill     `json:"topics"`
	Sources   []Skill     `json:"sources"` // places read or watched
	Want      []core.Idea `json:"want"`
	Weeks     []Week      `json:"weeks"` // oldest first
}

type Skill struct {
	Name     string     `json:"name"`
	Count    int        `json:"count"`   // commits, problems solved or minutes
	Due      int        `json:"due"`     // problems worth another look
	LastAt   *time.Time `json:"last_at"` // the last sign of it
	Projects []Ref      `json:"projects"`
	Examples []Page     `json:"examples"` // problems or pages, newest first
}

type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Week struct {
	From   string `json:"from"`
	Counts Counts `json:"counts"`
}

const (
	weeksShown    = 12
	learningSpan  = 365
	shownExamples = 4
)

func (s *Service) Learning(ctx context.Context) (Learning, error) {
	out := Learning{Languages: []Skill{}, Topics: []Skill{}, Sources: []Skill{}, Want: []core.Idea{}, Weeks: []Week{}}
	today := s.today()
	now := s.Clock()
	w, projects, err := s.period(ctx, today.AddDate(0, 0, -learningSpan), today.AddDate(0, 0, 1))
	if err != nil {
		return out, err
	}
	monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	for i := weeksShown - 1; i >= 0; i-- {
		from := monday.AddDate(0, 0, -7*i)
		out.Weeks = append(out.Weeks, Week{from.Format(time.DateOnly), w.within(from, from.AddDate(0, 0, 7)).count(from, now)})
	}

	commits, last := map[string]int{}, map[string]time.Time{}
	for _, e := range w.events {
		if e.Kind != "commit" || e.ProjectID == nil {
			continue
		}
		commits[*e.ProjectID]++
		if e.OccurredAt.After(last[*e.ProjectID]) {
			last[*e.ProjectID] = e.OccurredAt
		}
	}
	repos, err := s.Store.Repositories(ctx)
	if err != nil {
		return out, err
	}
	languages := newSkills()
	for _, r := range repos {
		if r.Ignored || !r.HasMyWork || r.ProjectID == nil {
			continue
		}
		p := projects[*r.ProjectID]
		for _, l := range r.Snapshot.Languages {
			k := languages.at(l)
			if !slices.Contains(k.Projects, Ref{p.ID, p.Name}) {
				k.Projects = append(k.Projects, Ref{p.ID, p.Name})
				k.Count += commits[p.ID]
			}
			at := last[p.ID]
			if at.IsZero() && r.LastActivityAt != nil {
				at = *r.LastActivityAt
			}
			k.touch(at)
		}
	}
	out.Languages = languages.list(func(k *Skill) int { return len(k.Projects)*1000 + k.Count })

	solved := map[string]bool{}
	for _, a := range w.attempts {
		solved[a.ProblemID] = solved[a.ProblemID] || a.Result != "failed"
	}
	topics := newSkills()
	day := today.Format(time.DateOnly)
	for _, p := range w.problems {
		if !solved[p.ID] {
			continue
		}
		for _, t := range p.Topics {
			k := topics.at(t)
			k.Count++
			if p.ReviewOn != nil && *p.ReviewOn <= day {
				k.Due++
			}
			if p.LastTriedAt != nil {
				k.touch(*p.LastTriedAt)
			}
			if len(k.Examples) < shownExamples {
				k.Examples = append(k.Examples, Page{p.Title, "https://leetcode.com/problems/" + p.Slug + "/"})
			}
		}
	}
	out.Topics = topics.list(func(k *Skill) int { return k.Count })

	sources := newSkills()
	for _, e := range slices.Backward(w.events) {
		if e.Kind != "page_read" {
			continue
		}
		u, err := url.Parse(usageOf(e).URL)
		if err != nil || u.Host == "" {
			continue
		}
		k := sources.at(strings.TrimPrefix(u.Hostname(), "www."))
		k.Count += usageOf(e).Seconds
		k.touch(e.OccurredAt)
		if page := (Page{e.Title, u.String()}); len(k.Examples) < shownExamples && !slices.Contains(k.Examples, page) {
			k.Examples = append(k.Examples, page)
		}
	}
	for _, k := range sources.byName {
		k.Count /= 60
	}
	out.Sources = sources.list(func(k *Skill) int { return k.Count })

	ideas, err := s.Store.Ideas(ctx)
	if err != nil {
		return out, err
	}
	for _, i := range ideas {
		if i.Kind == "learning" {
			out.Want = append(out.Want, i)
		}
	}
	return out, nil
}

type skills struct{ byName map[string]*Skill }

func newSkills() skills { return skills{map[string]*Skill{}} }

func (s skills) at(name string) *Skill {
	if s.byName[name] == nil {
		s.byName[name] = &Skill{Name: name, Projects: []Ref{}, Examples: []Page{}}
	}
	return s.byName[name]
}

func (k *Skill) touch(at time.Time) {
	if !at.IsZero() && (k.LastAt == nil || at.After(*k.LastAt)) {
		k.LastAt = &at
	}
}

func (s skills) list(weight func(*Skill) int) []Skill {
	out := []Skill{}
	for _, k := range s.byName {
		out = append(out, *k)
	}
	slices.SortFunc(out, func(a, b Skill) int { return cmp.Or(weight(&b)-weight(&a), cmp.Compare(a.Name, b.Name)) })
	return out[:min(len(out), 12)]
}

// within keeps the part of w between two times.
func (w work) within(from, to time.Time) (out work) {
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	for _, e := range w.events {
		if in(e.OccurredAt) {
			out.events = append(out.events, e)
		}
	}
	for _, t := range w.done {
		if in(*t.CompletedAt) {
			out.done = append(out.done, t)
		}
	}
	for _, m := range w.milestones {
		if in(*m.CompletedAt) {
			out.milestones = append(out.milestones, m)
		}
	}
	for _, a := range w.attempts {
		if in(a.At) {
			out.attempts = append(out.attempts, a)
		}
	}
	for _, f := range w.sessions {
		if in(f.StartedAt) {
			out.sessions = append(out.sessions, f)
		}
	}
	return out
}

// Portfolio writes up projects as Markdown, from the user's own words and
// what is recorded. What isn't known is left out, not made up.
func (s *Service) Portfolio(ctx context.Context, ids []string) (string, error) {
	list, err := s.Store.Projects(ctx)
	if err != nil {
		return "", err
	}
	repos, err := s.Store.Repositories(ctx)
	if err != nil {
		return "", err
	}
	milestones, err := s.Store.AllMilestones(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, id := range ids {
		i := slices.IndexFunc(list, func(p core.Project) bool { return p.ID == id })
		if i < 0 {
			return "", core.ErrNotFound
		}
		p := list[i]
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "## %s\n", oneLine(p.Name))
		para := func(label, text string) {
			if text = strings.TrimSpace(text); text != "" {
				fmt.Fprintf(&b, "\n%s%s\n", label, text)
			}
		}
		para("", p.Outcome)
		para("**The problem.** ", p.Problem)
		para("**Why I made it.** ", p.Why)
		para("**What I learned.** ", p.Learn)
		var langs, links []string
		for _, r := range repos {
			if r.ProjectID == nil || *r.ProjectID != p.ID || r.Ignored {
				continue
			}
			for _, l := range r.Snapshot.Languages {
				if !slices.Contains(langs, l) {
					langs = append(langs, l)
				}
			}
			if link := webAddress(r.RemoteURL); link != "" && !slices.Contains(links, link) {
				links = append(links, link)
			}
		}
		if len(langs) > 0 {
			fmt.Fprintf(&b, "\n**Built with** %s.\n", strings.Join(langs, ", "))
		}
		done := ""
		for _, m := range milestones {
			if m.ProjectID == p.ID && m.CompletedAt != nil {
				done += "- " + oneLine(m.Title) + "\n"
			}
		}
		if done != "" {
			fmt.Fprintf(&b, "\n**What works**\n\n%s", done)
		}
		if p.CompletedAt != nil {
			fmt.Fprintf(&b, "\nFinished in %s.\n", p.CompletedAt.In(s.Loc).Format("January 2006"))
		}
		for _, l := range links {
			fmt.Fprintf(&b, "\n%s\n", l)
		}
	}
	return b.String(), nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// webAddress turns a remote like git@github.com:me/x.git into its page.
func webAddress(remote string) string {
	if at := strings.Index(remote, "@"); at >= 0 && !strings.Contains(remote, "://") {
		host, path, ok := strings.Cut(remote[at+1:], ":")
		if !ok {
			return ""
		}
		remote = "https://" + host + "/" + path
	}
	u, err := url.Parse(remote)
	if err != nil || !slices.Contains([]string{"github.com", "gitlab.com", "codeberg.org", "bitbucket.org"}, u.Hostname()) {
		return ""
	}
	return "https://" + u.Hostname() + strings.TrimSuffix(u.Path, ".git")
}
