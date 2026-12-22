package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/core"
	"orbit/internal/practice"
)

// PracticeJob is the scheduler's name for the LeetCode sync.
const PracticeJob = "leetcode sync"

func (a *API) focusRoutes(route func(string, handler)) {
	route("POST /api/v1/focus", a.startFocus)
	route("POST /api/v1/focus/extend", a.extendFocus)
	route("POST /api/v1/focus/end", a.endFocus)
	route("PUT /api/v1/energy", a.setEnergy)
	route("GET /api/v1/practice", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Brief.Practice.Summary(r.Context())
	})
	route("POST /api/v1/practice/attempts", a.addAttempt)
	route("PATCH /api/v1/practice/problems/{slug}", a.patchProblem)
	route("DELETE /api/v1/practice/problems/{slug}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, a.Store.DeleteProblem(r.Context(), r.PathValue("slug"))
	})
	route("POST /api/v1/practice/sync", a.syncPractice)
}

func (a *API) now(_ http.ResponseWriter, r *http.Request) (any, error) {
	minutes := 0
	if raw := r.URL.Query().Get("minutes"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 600 {
			return nil, core.InvalidError("Minutes must be a number from 1 to 600.")
		}
		minutes = n
	}
	focus, action, err := a.Brief.Now(r.Context(), minutes)
	return map[string]any{"focus": focus, "action": action}, err
}

// target is what a recommendation key points at.
type target struct {
	title   string
	project *string
}

func (a *API) resolve(ctx context.Context, key string) (target, error) {
	kind, id, _ := strings.Cut(key, ":")
	switch kind {
	case "task":
		t, err := a.Store.Task(ctx, id)
		return target{t.Title, t.ProjectID}, err
	case "milestone":
		all, err := a.Store.AllMilestones(ctx)
		if err != nil {
			return target{}, err
		}
		for _, m := range all {
			if m.ID == id {
				return target{m.Title, &m.ProjectID}, nil
			}
		}
		return target{}, core.ErrNotFound
	case "repo":
		r, err := a.Store.Repository(ctx, id)
		return target{"Unfinished changes in " + r.Name, r.ProjectID}, err
	case "practice":
		_, title, err := practice.Slug(id)
		if err != nil {
			return target{}, err
		}
		if p, err := a.Store.Problem(ctx, id); err == nil {
			title = p.Title
		}
		return target{title, nil}, nil
	case "inbox":
		return target{"Sort my thoughts", nil}, nil
	}
	return target{}, core.InvalidError("That isn't something Orbit recommended.")
}

// complete marks the thing behind a key as finished. Only ever called because
// the user said so.
func (a *API) complete(ctx context.Context, key, result string) error {
	kind, id, _ := strings.Cut(key, ":")
	yes, done := true, "done"
	var err error
	switch kind {
	case "task":
		_, err = a.Store.UpdateTask(ctx, id, core.TaskPatch{Status: &done})
	case "milestone":
		_, err = a.Store.UpdateMilestone(ctx, id, core.MilestonePatch{Completed: &yes})
	case "practice":
		if result == "" {
			result = "solved"
		}
		_, err = a.Brief.Practice.Record(ctx, id, result, "")
	}
	if err != nil {
		return err
	}
	return a.Store.AddFeedback(ctx, core.Feedback{ActionKey: key, Response: "done", CreatedAt: time.Now()})
}

func (a *API) feedback(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Key      string `json:"key"`
		Response string `json:"response"`
		Minutes  int    `json:"minutes"`
		Step     string `json:"step"` // start with only this small step
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"start", "skip", "smaller", "done"}, in.Response) {
		return nil, core.InvalidError("The response must be start, skip, smaller or done.")
	}
	ctx := r.Context()
	t, err := a.resolve(ctx, in.Key)
	if err != nil {
		return nil, err
	}
	if in.Response == "done" {
		if err := a.complete(ctx, in.Key, ""); err != nil {
			return nil, err
		}
		if f, err := a.Store.CurrentFocus(ctx); err != nil {
			return nil, err
		} else if f != nil && f.ActionKey == in.Key {
			if _, err := a.Store.EndFocus(ctx, "done", ""); err != nil {
				return nil, err
			}
		}
		return a.now(nil, r)
	}
	if in.Response == "start" {
		if in.Minutes == 0 {
			in.Minutes = 25
		}
		f := core.FocusSession{ActionKey: in.Key, Title: t.title, ProjectID: t.project, PlannedMinutes: in.Minutes}
		if step := strings.TrimSpace(in.Step); step != "" {
			f.Title, f.Goal = step, t.title
		}
		if _, err := a.Store.StartFocus(ctx, f); err != nil {
			return nil, err
		}
	}
	if err := a.Store.AddFeedback(ctx, core.Feedback{ActionKey: in.Key, Response: in.Response, CreatedAt: time.Now()}); err != nil {
		return nil, err
	}
	return a.now(nil, r)
}

func (a *API) startFocus(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title     string  `json:"title"`
		ProjectID *string `json:"project_id"`
		Minutes   int     `json:"minutes"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Minutes == 0 {
		in.Minutes = 25
	}
	return a.Store.StartFocus(r.Context(), core.FocusSession{Title: in.Title, ProjectID: in.ProjectID, PlannedMinutes: in.Minutes})
}

func (a *API) extendFocus(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	f, err := a.Store.ExtendFocus(r.Context(), in.Minutes)
	if err == nil && f == nil {
		err = core.ErrNotFound
	}
	return f, err
}

func (a *API) endFocus(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Outcome  string `json:"outcome"`
		NextStep string `json:"next_step"`
		Result   string `json:"result"` // for practice: solved, struggled or failed
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Outcome != "done" && in.Outcome != "stopped" {
		return nil, core.InvalidError("The outcome must be done or stopped.")
	}
	ctx := r.Context()
	f, err := a.Store.CurrentFocus(ctx)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, core.ErrNotFound
	}
	if in.Outcome == "done" && f.ActionKey != "" {
		// The thing may have been deleted meanwhile; the session still ends.
		if err := a.complete(ctx, f.ActionKey, in.Result); err != nil && err != core.ErrNotFound {
			return nil, err
		}
	}
	return a.Store.EndFocus(ctx, in.Outcome, in.NextStep)
}

func (a *API) setEnergy(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Level string `json:"level"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := a.Store.SetEnergy(r.Context(), in.Level); err != nil {
		return nil, err
	}
	return a.now(nil, r)
}

func (a *API) addAttempt(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Problem string `json:"problem"` // name, slug or link
		Result  string `json:"result"`
		Notes   string `json:"notes"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Brief.Practice.Record(r.Context(), in.Problem, in.Result, in.Notes)
}

func (a *API) patchProblem(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Notes      *string `json:"notes"`
		Difficulty *string `json:"difficulty"`
		ReviewOn   *string `json:"review_on"` // "" means no more reviews
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p, err := a.Store.Problem(r.Context(), r.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if in.Notes != nil {
		p.Notes = strings.TrimSpace(*in.Notes)
	}
	if in.Difficulty != nil {
		if !slices.Contains([]string{"", "easy", "medium", "hard"}, *in.Difficulty) {
			return nil, core.InvalidError("Difficulty is easy, medium or hard.")
		}
		p.Difficulty = *in.Difficulty
	}
	if in.ReviewOn != nil {
		p.ReviewOn = in.ReviewOn
	}
	return a.Store.SaveProblem(r.Context(), p)
}

func (a *API) syncPractice(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.Brief.Practice.Sync(r.Context()); err != nil {
		return nil, err
	}
	return a.Brief.Practice.Client.Status(), nil
}
