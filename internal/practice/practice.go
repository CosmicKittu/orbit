// Package practice keeps track of coding problems: what was solved, when to
// look at it again, and which one to try next.
package practice

import (
	"context"
	"regexp"
	"strings"
	"time"

	"orbit/internal/core"
)

// intervals are the days until the next review after each success. Growing
// gaps are what makes review stick; see docs/research.md.
var intervals = []int{3, 7, 16, 35, 80}

type Service struct {
	Store interface {
		core.PracticeStore
		core.SettingsStore
	}
	Loc    *time.Location
	Clock  func() time.Time
	Client *LeetCode
}

func (s *Service) day(offset int) *string {
	d := s.Clock().In(s.Loc).AddDate(0, 0, offset).Format(time.DateOnly)
	return &d
}

// Schedule decides the next review from the result of an attempt. The date is
// nil once a problem has been recalled at the longest gap.
func Schedule(p core.Problem, result string) (stage int, days *int) {
	gap := func(n int) *int { return &n }
	switch result {
	case "failed": // looked at the answer: see it again tomorrow
		return 0, gap(1)
	case "struggled": // same gap again
		return p.ReviewStage, gap(intervals[max(0, min(p.ReviewStage-1, len(intervals)-1))])
	}
	if p.ReviewStage >= len(intervals) {
		return p.ReviewStage, nil
	}
	return p.ReviewStage + 1, gap(intervals[p.ReviewStage])
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Slug accepts a problem link, a slug or a plain title.
func Slug(input string) (slug, title string, err error) {
	text := strings.TrimSpace(input)
	if _, after, ok := strings.Cut(text, "/problems/"); ok {
		text, _, _ = strings.Cut(after, "/")
		text, _, _ = strings.Cut(text, "?")
	}
	slug = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(text), "-"), "-")
	if !slugPattern.MatchString(slug) || len(slug) > 120 {
		return "", "", core.InvalidError("Write the problem's name or paste its LeetCode link.")
	}
	if text != slug {
		return slug, text, nil
	}
	words := strings.Split(slug, "-")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return slug, strings.Join(words, " "), nil
}

// Record saves an attempt made by hand and plans the next review.
func (s *Service) Record(ctx context.Context, input, result, notes string) (core.Problem, error) {
	switch result {
	case "solved", "struggled", "failed":
	default:
		return core.Problem{}, core.InvalidError("The result must be solved, struggled or failed.")
	}
	slug, title, err := Slug(input)
	if err != nil {
		return core.Problem{}, err
	}
	p, err := s.Store.Problem(ctx, slug)
	if err == core.ErrNotFound {
		p = core.Problem{Slug: slug, Title: title}
		if known, ok := bySlug[slug]; ok {
			p.Title, p.Difficulty, p.Topics = known.Title, known.Difficulty, []string{known.Topic}
		}
	} else if err != nil {
		return p, err
	}
	if n := strings.TrimSpace(notes); n != "" {
		p.Notes = n
	}
	s.plan(&p, result)
	if p, err = s.Store.SaveProblem(ctx, p); err != nil {
		return p, err
	}
	if _, err := s.Store.AddAttempt(ctx, core.Attempt{ProblemID: p.ID, At: s.Clock(), Result: result, Source: "manual"}); err != nil {
		return p, err
	}
	return s.Store.Problem(ctx, slug)
}

func (s *Service) plan(p *core.Problem, result string) {
	stage, days := Schedule(*p, result)
	p.ReviewStage, p.ReviewOn = stage, nil
	if days != nil {
		p.ReviewOn = s.day(*days)
	}
}

// Summary is what the practice page and the recommendation need.
type Summary struct {
	Next      *Suggested     `json:"next"` // one new problem
	Due       []core.Problem `json:"due"`  // at most a few, so a break never builds a wall
	DueTotal  int            `json:"due_total"`
	ThisWeek  int            `json:"this_week"` // different problems worked on in the last seven days
	PerWeek   int            `json:"per_week"`
	Today     bool           `json:"today"` // already practised today
	Solved    map[string]int `json:"solved"`
	Problems  []core.Problem `json:"problems"`
	Enabled   bool           `json:"enabled"`
	PathDone  int            `json:"path_done"`
	PathTotal int            `json:"path_total"`
}

type Suggested struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Difficulty string `json:"difficulty"`
	Topic      string `json:"topic"`
}

const showDue = 3

func (s *Service) Summary(ctx context.Context) (Summary, error) {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return Summary{}, err
	}
	out := Summary{PerWeek: set.PracticePerWeek, Enabled: set.Practice, Due: []core.Problem{}, PathTotal: len(path), Solved: map[string]int{}}
	if out.Problems, err = s.Store.Problems(ctx); err != nil {
		return out, err
	}
	now := s.Clock().In(s.Loc)
	today := now.Format(time.DateOnly)
	seen := map[string]bool{}
	for _, p := range out.Problems {
		seen[p.Slug] = true
		if p.ReviewStage > 0 { // recalled or solved at least once since the last miss
			out.Solved[p.Difficulty]++
		}
		if p.ReviewOn != nil && *p.ReviewOn <= today {
			out.DueTotal++
			// The most recently learned is the most likely to fade, and is
			// listed first already.
			if len(out.Due) < showDue {
				out.Due = append(out.Due, p)
			}
		}
	}
	for i := range path {
		if seen[path[i].Slug] {
			out.PathDone++
		} else if out.Next == nil {
			out.Next = &path[i]
		}
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.Loc)
	attempts, err := s.Store.AttemptsSince(ctx, midnight.AddDate(0, 0, -6))
	if err != nil {
		return out, err
	}
	week := map[string]bool{}
	for _, a := range attempts {
		week[a.ProblemID] = true
		out.Today = out.Today || !a.At.Before(midnight)
	}
	out.ThisWeek = len(week)
	return out, nil
}
