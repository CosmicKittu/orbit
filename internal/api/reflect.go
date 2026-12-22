package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"orbit/internal/ai"
	"orbit/internal/brief"
	"orbit/internal/calendar"
	"orbit/internal/capture"
	"orbit/internal/core"
)

const (
	CalendarJob = "calendar sync"
	JournalJob  = "journal"
	SortJob     = "sort thoughts with AI"
)

func (a *API) reflectRoutes(route func(string, handler)) {
	route("GET /api/v1/journal", a.journal)
	route("PATCH /api/v1/journal/{day}", a.patchJournal)
	route("GET /api/v1/changelog", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Brief.Changelog(r.Context(), r.URL.Query().Get("date"))
	})
	route("GET /api/v1/decisions", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Decisions(r.Context()) })
	route("POST /api/v1/decisions", a.saveDecision)
	route("PUT /api/v1/decisions/{id}", a.saveDecision)
	route("DELETE /api/v1/decisions/{id}", remove(a.Store.DeleteDecision))

	route("GET /api/v1/learning", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Brief.Learning(r.Context()) })
	route("GET /api/v1/portfolio", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		text, err := a.Brief.Portfolio(r.Context(), r.URL.Query()["id"])
		return map[string]string{"markdown": text}, err
	})

	route("POST /api/v1/ask", a.ask)
	route("GET /api/v1/ai", a.aiStatus)
	route("GET /api/v1/ai/models", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.AI.Models(r.Context(), r.URL.Query().Get("provider"))
	})
	route("GET /api/v1/ai/requests", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Store.AIRequests(r.Context(), time.UnixMilli(0), 50)
	})
	route("POST /api/v1/ai/{job}", a.aiJob)
}

func (a *API) journal(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.Brief.JournalToday(r.Context()); err != nil {
		return nil, err
	}
	return a.Store.Journal(r.Context(), 60)
}

func (a *API) patchJournal(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Note       *string `json:"note"`
		Reflection *string `json:"reflection"` // only "" is accepted, to remove it
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	ctx, day := r.Context(), r.PathValue("day")
	if in.Note != nil {
		if err := a.Store.SetJournalNote(ctx, day, *in.Note); err != nil {
			return nil, err
		}
	}
	if in.Reflection != nil && *in.Reflection == "" {
		if err := a.Store.SetReflection(ctx, day, "", ""); err != nil {
			return nil, err
		}
	}
	return a.Store.JournalDay(ctx, day)
}

func (a *API) saveDecision(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title     string  `json:"title"`
		Why       string  `json:"why"`
		Options   string  `json:"options"`
		Outcome   string  `json:"outcome"`
		RevisitOn *string `json:"revisit_on"`
		ProjectID *string `json:"project_id"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Store.SaveDecision(r.Context(), core.Decision{ID: r.PathValue("id"), Title: in.Title, Why: in.Why, Options: in.Options,
		Outcome: in.Outcome, RevisitOn: in.RevisitOn, ProjectID: in.ProjectID})
}

func (a *API) aiStatus(_ http.ResponseWriter, r *http.Request) (any, error) {
	requests, tokens, err := a.AI.Today(r.Context())
	return map[string]any{"providers": a.AI.Providers, "requests_today": requests, "tokens_today": tokens}, err
}

// reply is either what would be sent, or the result.
type reply struct {
	Preview    *ai.Payload       `json:"preview,omitempty"`
	By         string            `json:"by,omitempty"`
	Steps      *ai.Steps         `json:"steps,omitempty"`
	Milestones []string          `json:"milestones,omitempty"`
	Sorted     []core.Suggestion `json:"sorted,omitempty"`
	Text       string            `json:"text,omitempty"`
}

// ready shows the payload instead of sending it, when the user asked for that
// and has not agreed yet.
func (a *API) ready(ctx context.Context, req ai.Request, agreed bool) (*ai.Payload, error) {
	set, err := a.Store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	p, err := a.AI.Preview(ctx, req)
	if err != nil || agreed || !set.AIPreview {
		return nil, err
	}
	return &p, nil
}

func (a *API) aiJob(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ID     string `json:"id"`     // of the thought, task, project or journal day
		Agreed bool   `json:"agreed"` // the user has seen the preview
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	ctx := r.Context()
	var req ai.Request
	var finish func(ai.Answer, *reply) error
	switch r.PathValue("job") {
	case "sort":
		c, err := a.Store.Capture(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		req = ai.SortThought(c.Body, c.CreatedAt.In(a.Brief.Loc))
		finish = func(x ai.Answer, out *reply) (err error) {
			out.Sorted, err = a.applySort(ctx, c, x)
			return
		}
	case "steps":
		t, err := a.Store.Task(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		why := ""
		if t.ProjectID != nil {
			p, err := a.Store.Project(ctx, *t.ProjectID)
			if err != nil {
				return nil, err
			}
			why = p.Why
		}
		req = ai.SmallerSteps(t.Title, t.Notes, t.ProjectName, why)
		finish = func(x ai.Answer, out *reply) error {
			s, err := ai.CheckSteps(x)
			out.Steps = &s
			return err
		}
	case "milestones":
		p, err := a.Store.Project(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		ms, err := a.Store.Milestones(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		ts, err := a.Store.Tasks(ctx, "open", in.ID)
		if err != nil {
			return nil, err
		}
		var have, tasks []string
		for _, m := range ms {
			have = append(have, m.Title)
		}
		for _, t := range ts[:min(15, len(ts))] {
			tasks = append(tasks, t.Title)
		}
		req = ai.Milestones(p, have, tasks)
		finish = func(x ai.Answer, out *reply) (err error) {
			out.Milestones, err = ai.CheckMilestones(x, have)
			return
		}
	case "reflect":
		j, err := a.Store.JournalDay(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		var f brief.Facts
		if err := json.Unmarshal(j.Facts, &f); err != nil {
			return nil, err
		}
		// What was read in the browser stays on this computer.
		f.Learned = slices.DeleteFunc(f.Learned, func(s string) bool { return strings.HasPrefix(s, "Read ") })
		req = ai.Reflect(map[string]any{"day": j.Day, "facts": f})
		finish = func(x ai.Answer, out *reply) (err error) {
			if out.Text, err = ai.CheckText(x, 1500); err != nil {
				return err
			}
			return a.Store.SetReflection(ctx, j.Day, out.Text, x.By)
		}
	default:
		return nil, core.ErrNotFound
	}
	preview, err := a.ready(ctx, req, in.Agreed)
	if err != nil {
		return nil, err
	}
	if preview != nil {
		return reply{Preview: preview}, nil
	}
	answer, err := a.AI.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	out := reply{By: answer.By}
	if err := finish(answer, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *API) applySort(ctx context.Context, c core.Capture, x ai.Answer) ([]core.Suggestion, error) {
	list, err := ai.SortedThought(x, capture.Suggest(c.Body, c.CreatedAt.In(a.Brief.Loc)))
	if err != nil {
		return nil, err
	}
	return list, a.Store.ReplaceSuggestions(ctx, c.ID, list)
}

// SortWaiting sorts recent thoughts in the background. It only runs when the
// user agreed to that, and stops at the first sign of trouble.
func (a *API) SortWaiting(ctx context.Context) error {
	set, err := a.Store.Settings(ctx)
	if err != nil || !set.AI || !set.AIAutoSort {
		return err
	}
	list, err := a.Store.Captures(ctx, true, 20)
	if err != nil {
		return err
	}
	for _, c := range list {
		if time.Since(c.CreatedAt) > 6*24*time.Hour || !slices.ContainsFunc(c.Suggestions, func(g core.Suggestion) bool { return g.Status == "pending" && g.Method == "rules" }) {
			continue
		}
		x, err := a.AI.Do(ctx, ai.SortThought(c.Body, c.CreatedAt.In(a.Brief.Loc)))
		var off ai.ErrOff
		if errors.As(err, &off) {
			return nil // try again later; the rules have sorted it already
		}
		if err != nil {
			return err
		}
		if _, err := a.applySort(ctx, c, x); err != nil && !errors.As(err, &off) {
			return err
		}
	}
	return nil
}

func (a *API) ask(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Question string `json:"question"`
		AI       bool   `json:"ai"`
		Agreed   bool   `json:"agreed"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	in.Question = strings.TrimSpace(in.Question)
	if in.Question == "" || len(in.Question) > 500 {
		return nil, core.InvalidError("Ask a question of up to 500 characters.")
	}
	ctx := r.Context()
	found, err := a.Brief.Look(ctx, in.Question)
	if err != nil {
		return nil, err
	}
	type answer struct {
		Text    string      `json:"text"`
		By      string      `json:"by"` // "" when Orbit worked it out itself
		Used    []int       `json:"used"`
		Records []core.Hit  `json:"records"`
		Preview *ai.Payload `json:"preview,omitempty"`
	}
	out := answer{Text: found.Text, Records: found.Records, Used: []int{}}
	if !in.AI {
		return out, nil
	}
	var records []ai.Record
	for i, h := range found.Records {
		if h.Kind == "page" || h.Kind == "file" { // browsing and file names stay here
			continue
		}
		text := h.Title
		if h.Body != "" {
			text += ". " + h.Body
		}
		if r := []rune(text); len(r) > 400 {
			text = string(r[:400])
		}
		records = append(records, ai.Record{N: i + 1, Kind: h.Kind, Date: h.At.In(a.Brief.Loc).Format(time.DateOnly), Project: h.ProjectName, Text: text})
	}
	if len(records) == 0 && len(found.Facts) == 0 {
		return out, nil // nothing to answer from, so nothing is sent
	}
	req := ai.Ask(in.Question, records, found.Facts, time.Now().In(a.Brief.Loc))
	if out.Preview, err = a.ready(ctx, req, in.Agreed); err != nil || out.Preview != nil {
		return out, err
	}
	x, err := a.AI.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	text, used, err := ai.CheckAsk(x, records, len(found.Facts) > 0)
	if err != nil {
		return nil, err
	}
	out.By = x.By
	if text != "" {
		out.Text, out.Used = text, append(out.Used, used...)
	} else if out.Text == "" {
		out.Text = "Your records don't say."
	}
	return out, nil
}

func (a *API) checkAISettings(in core.SettingsPatch, set *core.Settings) error {
	if in.AI != nil {
		set.AI = *in.AI
	}
	if in.AIProvider != nil && *in.AIProvider != set.AIProvider {
		if !slices.ContainsFunc(a.AI.Providers, func(p ai.Provider) bool { return p.Name == *in.AIProvider }) {
			return core.InvalidError("Orbit doesn't know that AI service.")
		}
		// Each service has its own terms, so agreeing to one is not agreeing to all.
		set.AIProvider, set.AIModel, set.AI, set.AIAutoSort = *in.AIProvider, "", in.AI != nil && *in.AI, false
	}
	if in.AIModel != nil {
		if len(*in.AIModel) > 120 || strings.ContainsAny(*in.AIModel, " \n") {
			return core.InvalidError("That isn't a model name.")
		}
		set.AIModel = *in.AIModel
	}
	if in.AIPreview != nil {
		set.AIPreview = *in.AIPreview
	}
	if in.AIAutoSort != nil {
		set.AIAutoSort = *in.AIAutoSort
	}
	if in.AIRequests != nil {
		if *in.AIRequests < 0 || *in.AIRequests > 1000 {
			return core.InvalidError("Choose between 0 and 1000 requests a day.")
		}
		set.AIRequests = *in.AIRequests
	}
	if in.AITokens != nil {
		if *in.AITokens < 0 || *in.AITokens > 5_000_000 {
			return core.InvalidError("Choose up to 5,000,000 tokens a day.")
		}
		set.AITokens = *in.AITokens
	}
	return nil
}

func checkKey(name, value string) error {
	if name == "calendar" && value != "" {
		return calendar.CheckAddress(value)
	}
	return nil
}
