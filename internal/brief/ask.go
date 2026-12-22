package brief

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/core"
)

// Found is what Orbit's own records say about a question. Text is an answer
// Orbit is sure of, or empty when it can only show what might be relevant.
type Found struct {
	Text    string     `json:"text"`
	Records []core.Hit `json:"records"`
	Facts   []string   `json:"facts"` // computed, for an AI to use as well
}

var (
	inMinutes = regexp.MustCompile(`(\d+)\s*(?:min|minute|hour|hr|h\b)`)
	isHour    = regexp.MustCompile(`\d+\s*(?:hour|hr|h\b)`)
)

func has(q string, words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(q, w) })
}

// span reads a period such as "last month" from a question.
func (s *Service) span(q string) (from, to time.Time, name string) {
	today := s.midnight()
	week := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, s.Loc)
	switch {
	case has(q, "yesterday"):
		return today.AddDate(0, 0, -1), today, "yesterday"
	case has(q, "today"):
		return today, today.AddDate(0, 0, 1), "today"
	case has(q, "last week"):
		return week.AddDate(0, 0, -7), week, "last week"
	case has(q, "this week"):
		return week, week.AddDate(0, 0, 7), "this week"
	case has(q, "last month"):
		return month.AddDate(0, -1, 0), month, "last month"
	case has(q, "this month"):
		return month, month.AddDate(0, 1, 0), "this month"
	case has(q, "recently", "lately"):
		return today.AddDate(0, 0, -30), today.AddDate(0, 0, 1), "in the last 30 days"
	}
	return
}

// Look answers a question from stored records with plain rules.
func (s *Service) Look(ctx context.Context, question string) (Found, error) {
	q := strings.ToLower(strings.TrimSpace(question))
	out := Found{Records: []core.Hit{}, Facts: []string{}}
	projects, err := s.Store.Projects(ctx)
	if err != nil {
		return out, err
	}
	var about *core.Project
	for i, p := range projects { // the longest name wins
		if containsWord(q, strings.ToLower(p.Name)) && (about == nil || len(p.Name) > len(about.Name)) {
			about = &projects[i]
		}
	}
	from, to, period := s.span(q)
	search := core.Query{Text: question, Any: true, From: from, To: to, Limit: 25}
	if about != nil {
		search.ProjectID = about.ID
		search.Text = strings.ReplaceAll(q, strings.ToLower(about.Name), " ")
	}
	if out.Records, err = s.Store.Search(ctx, search); err != nil {
		return out, err
	}
	if about != nil && len(out.Records) < 10 { // the project itself is the subject
		more, err := s.Store.Search(ctx, core.Query{ProjectID: about.ID, From: from, To: to, Limit: 20})
		if err != nil {
			return out, err
		}
		for _, h := range more {
			if !slices.ContainsFunc(out.Records, func(x core.Hit) bool { return x.Kind == h.Kind && x.Ref == h.Ref }) {
				out.Records = append(out.Records, h)
			}
		}
	}

	switch {
	case about != nil && has(q, "why") && has(q, "start", "begin", "began", "do i", "did i", "doing"):
		if about.Why != "" {
			out.Text = fmt.Sprintf("You wrote: “%s”", about.Why)
		} else {
			out.Text = "You haven't written down why you started " + about.Name + ". You can add it on its page."
		}
	case about != nil && has(q, "what was i", "where did i", "left off", "leave off", "abandon", "stopped"):
		out.Text, err = s.lastWork(ctx, *about)
	case has(q, "closest to", "nearly done", "almost done", "closest"):
		out.Text = closest(projects)
	case has(q, "can i", "could i", "should i") && inMinutes.MatchString(q):
		n, _ := strconv.Atoi(inMinutes.FindStringSubmatch(q)[1])
		if isHour.MatchString(q) {
			n *= 60
		}
		_, a, e := s.Now(ctx, max(1, min(n, 600)))
		err = e
		if a != nil && a.Minutes <= n {
			out.Text = fmt.Sprintf("%s. It takes about %d minutes. %s", a.Title, a.Minutes, a.Reason)
		} else if a != nil {
			out.Text = fmt.Sprintf("Nothing fits completely, but you could begin: %s", a.SmallStep)
		}
	case has(q, "skill", "topics", "practic") && !has(q, "last"):
		if period == "" {
			from, to, period = s.midnight().AddDate(0, 0, -30), s.midnight().AddDate(0, 0, 1), "in the last 30 days"
		}
		out.Text, err = s.topics(ctx, from, to, period)
	case period != "" && has(q, "learn", "study", "studied", "solve"):
		out.Text, err = s.summary(ctx, from, to, period, true)
	case period != "" && has(q, "what did i", "what have i", "what was i", "how much", "how many", "summar", "accomplish", "finish", "do "):
		out.Text, err = s.summary(ctx, from, to, period, false)
	case has(q, "when did i", "when was the last", "last time"):
		if len(out.Records) > 0 {
			newest := slices.MaxFunc(out.Records, func(a, b core.Hit) int { return a.At.Compare(b.At) })
			// Only certain when every meaningful word is in it.
			sure, e := s.Store.Search(ctx, core.Query{Text: strings.NewReplacer("study", "", "studied", "", "when", "", "time", "", "work", "", "worked", "").Replace(q), Limit: 25})
			err = e
			if len(sure) > 0 {
				newest = slices.MaxFunc(sure, func(a, b core.Hit) int { return a.At.Compare(b.At) })
				out.Text = fmt.Sprintf("The latest record is from %s: %s.", newest.At.In(s.Loc).Format("Monday 2 January 2006"), newest.Title)
			}
		}
	}
	if out.Text != "" {
		out.Facts = append(out.Facts, out.Text)
	}
	return out, err
}

func containsWord(s, word string) bool {
	i := strings.Index(s, word)
	if i < 0 || word == "" {
		return false
	}
	letter := func(b byte) bool { return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' }
	end := i + len(word)
	return (i == 0 || !letter(s[i-1])) && (end == len(s) || !letter(s[end]))
}

func (s *Service) lastWork(ctx context.Context, p core.Project) (string, error) {
	now := s.Clock()
	events, err := s.Store.Events(ctx, now.AddDate(-5, 0, 0), now, &p.ID, 100)
	if err != nil {
		return "", err
	}
	focus, err := s.Store.FocusSince(ctx, now.AddDate(-5, 0, 0))
	if err != nil {
		return "", err
	}
	all := sessions(events, slices.DeleteFunc(focus, func(f core.FocusSession) bool { return f.ProjectID == nil || *f.ProjectID != p.ID }), map[string]core.Project{p.ID: p}, now)
	if len(all) == 0 {
		return "Orbit has no record of work on " + p.Name + ".", nil
	}
	last := all[0]
	text := fmt.Sprintf("You last worked on %s on %s.", p.Name, last.From.In(s.Loc).Format("Monday 2 January 2006"))
	if n := len(last.Commits); n > 0 {
		text += fmt.Sprintf(" Your last commit then was “%s”.", last.Commits[n-1])
	} else if last.Files > 0 {
		text += fmt.Sprintf(" You edited %s without committing.", countText(last.Files, "file"))
	}
	for _, f := range focus {
		if f.ProjectID != nil && *f.ProjectID == p.ID && f.NextStep != "" {
			text += fmt.Sprintf(" You left yourself this note: “%s”.", f.NextStep)
			break
		}
	}
	if p.Objective != "" {
		text += fmt.Sprintf(" You were trying to: %s.", strings.TrimRight(p.Objective, "."))
	}
	return text, nil
}

func closest(projects []core.Project) string {
	list := slices.DeleteFunc(slices.Clone(projects), func(p core.Project) bool { return p.Progress == nil || p.State == core.Completed })
	if len(list) == 0 {
		return "None of your open projects has milestones yet, so Orbit can't tell. Add a few on a project's page."
	}
	slices.SortStableFunc(list, func(a, b core.Project) int { return cmp.Compare(*b.Progress, *a.Progress) })
	var lines []string
	for _, p := range list[:min(3, len(list))] {
		lines = append(lines, fmt.Sprintf("%s, %d of %d milestones", p.Name, p.MilestonesDone, p.MilestonesTotal))
	}
	return "Closest to done: " + strings.Join(lines, "; ") + "."
}

func (s *Service) topics(ctx context.Context, from, to time.Time, period string) (string, error) {
	w, _, err := s.period(ctx, from, to)
	if err != nil {
		return "", err
	}
	topics := map[string][]string{}
	for _, p := range w.problems {
		topics[p.ID] = p.Topics
	}
	count := map[string]int{}
	for _, a := range w.attempts {
		for _, t := range topics[a.ProblemID] {
			count[t]++
		}
	}
	if len(count) == 0 {
		return "No practice is recorded " + period + ".", nil
	}
	var names []string
	for t := range count {
		names = append(names, t)
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(count[b]-count[a], cmp.Compare(a, b)) })
	for i, t := range names[:min(6, len(names))] {
		names[i] = fmt.Sprintf("%s (%d)", t, count[t])
	}
	return "On LeetCode " + period + " you practised " + strings.Join(names[:min(6, len(names))], ", ") + ".", nil
}

func (s *Service) summary(ctx context.Context, from, to time.Time, period string, learning bool) (string, error) {
	w, projects, err := s.period(ctx, from, to)
	if err != nil {
		return "", err
	}
	c := w.count(from, s.Clock())
	var parts []string
	add := func(n int, one string) {
		if n > 0 {
			parts = append(parts, countText(n, one))
		}
	}
	add(c.Problems, "LeetCode problem")
	if learning {
		add(c.Learning, "minute")
		if c.Learning > 0 {
			parts[len(parts)-1] += " on learning pages"
		}
	} else {
		add(c.Milestones, "milestone")
		add(c.Tasks, "finished task")
		add(c.Commits, "commit")
		add(c.Focus, "minute")
		if c.Focus > 0 {
			parts[len(parts)-1] += " of focus"
		}
	}
	if len(parts) == 0 {
		return "Nothing like that is recorded " + strings.TrimPrefix(period, "in ") + ".", nil
	}
	text := strings.ToUpper(period[:1]) + period[1:] + ": " + strings.Join(parts, ", ") + "."
	if !learning {
		var names []string
		for id := range projectIDs(w.events) {
			names = append(names, projects[id].Name)
		}
		slices.Sort(names)
		if len(names) > 0 {
			text += " You worked on " + strings.Join(names, ", ") + "."
		}
	} else {
		var done []string
		for _, p := range w.problems {
			if slices.ContainsFunc(w.attempts, func(a core.Attempt) bool { return a.ProblemID == p.ID && a.Result != "failed" }) {
				done = append(done, p.Title)
			}
		}
		if len(done) > 0 {
			text += " You solved " + strings.Join(done[:min(8, len(done))], ", ") + "."
		}
	}
	return text, nil
}
