// Package api exposes Orbit over HTTP on this computer.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"orbit/internal/activitywatch"
	"orbit/internal/ai"
	"orbit/internal/brief"
	"orbit/internal/calendar"
	"orbit/internal/capture"
	"orbit/internal/core"
	"orbit/internal/github"
	"orbit/internal/gitwatch"
	"orbit/internal/mirror"
	"orbit/internal/opener"
	"orbit/internal/schedule"
	"orbit/internal/secret"

	"github.com/google/uuid"
)

// ScanJob is the scheduler's name for the repository scan.
const ScanJob = "git scan"

type API struct {
	Store     core.Store
	Brief     *brief.Service
	Watcher   *gitwatch.Watcher
	Scheduler *schedule.Scheduler
	Log       *slog.Logger
	Version   string
	StartedAt time.Time
	Database  string

	Apps          *activitywatch.Client
	GitHub        *github.Client
	Keys          *secret.File
	Calendar      *calendar.Client
	AI            *ai.Service
	RemoveBackups func() error
	Copy          *mirror.Client
	CopyOf        *time.Time // set when this is the copy: when it was sent
	Pairing       Pairing
	Phone         *PhoneServer
}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// Handler returns the API and, for every other path, the website.
func (a *API) Handler(site http.Handler) http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, h handler) { mux.HandleFunc(pattern, a.wrap(h)) }

	route("GET /api/v1/health", a.health)
	route("GET /api/v1/status", a.status)
	route("GET /api/v1/home", a.home)
	route("GET /api/v1/now", a.now)
	route("POST /api/v1/now/feedback", a.feedback)

	route("GET /api/v1/captures", a.listCaptures)
	route("POST /api/v1/captures", a.addCapture)
	route("DELETE /api/v1/captures/{id}", remove(a.Store.DeleteCapture))
	route("POST /api/v1/suggestions/{id}/accept", a.acceptSuggestion)
	route("POST /api/v1/suggestions/{id}/dismiss", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Store.DismissSuggestion(r.Context(), r.PathValue("id"))
	})

	route("GET /api/v1/projects", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Projects(r.Context()) })
	route("POST /api/v1/projects", a.createProject)
	route("GET /api/v1/projects/{id}", a.project)
	route("PATCH /api/v1/projects/{id}", update(a.Store.UpdateProject))
	route("DELETE /api/v1/projects/{id}", remove(a.Store.DeleteProject))
	route("POST /api/v1/projects/{id}/milestones", a.addMilestone)
	route("PATCH /api/v1/milestones/{id}", update(a.Store.UpdateMilestone))
	route("DELETE /api/v1/milestones/{id}", remove(a.Store.DeleteMilestone))

	route("GET /api/v1/tasks", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Store.Tasks(r.Context(), r.URL.Query().Get("status"), r.URL.Query().Get("project_id"))
	})
	route("POST /api/v1/tasks", a.createTask)
	route("PATCH /api/v1/tasks/{id}", update(a.Store.UpdateTask))
	route("DELETE /api/v1/tasks/{id}", remove(a.Store.DeleteTask))

	route("GET /api/v1/ideas", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Ideas(r.Context()) })
	route("POST /api/v1/ideas", a.createIdea)
	route("PATCH /api/v1/ideas/{id}", update(a.Store.UpdateIdea))
	route("DELETE /api/v1/ideas/{id}", remove(a.Store.DeleteIdea))

	route("GET /api/v1/repositories", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Repositories(r.Context()) })
	route("PATCH /api/v1/repositories/{id}", a.patchRepository)
	route("POST /api/v1/scan", a.scan)

	a.focusRoutes(route)
	a.trackRoutes(route)
	a.reflectRoutes(route)
	a.deviceRoutes(route)

	route("GET /api/v1/settings", func(_ http.ResponseWriter, r *http.Request) (any, error) { return a.Store.Settings(r.Context()) })
	route("PATCH /api/v1/settings", a.patchSettings)
	route("GET /api/v1/export", a.export)
	route("/api/", func(http.ResponseWriter, *http.Request) (any, error) { return nil, core.ErrNotFound })
	mux.Handle("/", site)

	return a.protect(mux)
}

// protect keeps other websites out. There is no login, so the only callers
// allowed are this website and programs on this computer.
func (a *API) protect(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "forbidden", "Orbit only accepts changes from its own website.")
	}))
	guarded := csrf.Handler(next)
	devices := a.DeviceHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				a.Log.Error("request panicked", "path", r.URL.Path, "panic", p, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "internal", "Something went wrong inside Orbit.")
			}
		}()
		// A foreign Host header means a website pointed its own name at us.
		if !localHost(r.Host) {
			writeError(w, http.StatusForbidden, "forbidden", "Open Orbit through localhost or 127.0.0.1.")
			return
		}
		// Devices prove themselves with a token, so where they come from doesn't matter.
		if strings.HasPrefix(r.URL.Path, "/api/device/") {
			devices.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		// Next.js puts its page data in inline scripts.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		guarded.ServeHTTP(w, r)
	})
}

func localHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (a *API) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := h(w, r)
		var invalid core.InvalidError
		var off ai.ErrOff
		switch {
		case err == nil && v == (written{}):
		case err == nil && v == nil:
			w.WriteHeader(http.StatusNoContent)
		case err == nil:
			writeJSON(w, http.StatusOK, v)
		case errors.As(err, &invalid):
			writeError(w, http.StatusBadRequest, "invalid", invalid.Error())
		case errors.As(err, &off):
			writeError(w, http.StatusConflict, "ai_off", off.Error())
		case errors.Is(err, core.ErrNotFound):
			writeError(w, http.StatusNotFound, "not_found", "That doesn't exist, or was deleted.")
		case errors.Is(err, core.ErrActiveLimit):
			writeError(w, http.StatusConflict, "active_limit", "All your active places are taken. Park a project first, or raise the limit in Settings.")
		case r.Context().Err() != nil: // the caller left
		default:
			a.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
			writeError(w, http.StatusInternalServerError, "internal", "Something went wrong inside Orbit. The log has the details.")
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, name, message string) {
	writeJSON(w, code, map[string]any{"error": map[string]string{"code": name, "message": message}})
}

func decode(r *http.Request, v any) error {
	// Requiring JSON also stops plain HTML forms on other sites.
	if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/json" {
		return core.InvalidError("Send JSON with Content-Type: application/json.")
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return core.InvalidError("That request isn't valid: " + err.Error())
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return core.InvalidError("Send one JSON object.")
	}
	return nil
}

func remove(fn func(context.Context, string) error) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, fn(r.Context(), r.PathValue("id"))
	}
}

func update[P, T any](fn func(context.Context, string, P) (T, error)) handler {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var patch P
		if err := decode(r, &patch); err != nil {
			return nil, err
		}
		return fn(r.Context(), r.PathValue("id"), patch)
	}
}

func (a *API) health(http.ResponseWriter, *http.Request) (any, error) {
	return map[string]string{"status": "ok", "version": a.Version}, nil
}

func (a *API) status(_ http.ResponseWriter, r *http.Request) (any, error) {
	size, err := a.Store.Size(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"version": a.Version, "started_at": a.StartedAt, "database": a.Database, "database_bytes": size,
		"integrations": map[string]any{"git": a.Watcher.Status(), "leetcode": a.Brief.Practice.Client.Status(),
			"activitywatch": a.Apps.Status(), "github": a.GitHub.Status(), "calendar": a.Calendar.Status(), "copy": a.Copy.Status()},
		"copy_of": a.CopyOf,
		"keys":    a.hasKeys(), "editors": opener.Editors(), "jobs": a.Scheduler.Statuses(),
	}, nil
}

func (a *API) home(_ http.ResponseWriter, r *http.Request) (any, error) {
	// Looking at the page is a good moment to notice work done since.
	a.Scheduler.TriggerIfOlder(ScanJob, time.Minute)
	return a.Brief.Home(r.Context())
}

func (a *API) listCaptures(_ http.ResponseWriter, r *http.Request) (any, error) {
	return a.Store.Captures(r.Context(), r.URL.Query().Get("pending") == "true", 200)
}

func (a *API) addCapture(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		ID        string     `json:"id"`
		Body      string     `json:"body"`
		Source    string     `json:"source"`
		CreatedAt *time.Time `json:"created_at"` // when it was typed, if sent late
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.ID != "" {
		if _, err := uuid.Parse(in.ID); err != nil {
			return nil, core.InvalidError("The id must be a UUID.")
		}
	}
	if !slices.Contains([]string{"web", "cli", "window"}, in.Source) {
		in.Source = "web"
	}
	at := time.Now()
	if in.CreatedAt != nil && in.CreatedAt.Before(at) {
		at = *in.CreatedAt
	}
	defer a.Scheduler.TriggerIfOlder(SortJob, 0)
	return a.Store.AddCapture(r.Context(), core.Capture{ID: in.ID, Body: in.Body, Source: in.Source, CreatedAt: at,
		Suggestions: capture.Suggest(in.Body, at.In(a.Brief.Loc))})
}

func (a *API) acceptSuggestion(_ http.ResponseWriter, r *http.Request) (any, error) {
	var o core.AcceptOverrides
	if err := decode(r, &o); err != nil {
		return nil, err
	}
	return a.Store.AcceptSuggestion(r.Context(), r.PathValue("id"), o)
}

func (a *API) createProject(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name       string            `json:"name"`
		State      core.ProjectState `json:"state"`
		Importance int               `json:"importance"`
		Why        string            `json:"why"`
		Objective  string            `json:"objective"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Store.CreateProject(r.Context(), core.Project{Name: in.Name, State: in.State, Importance: in.Importance,
		Why: strings.TrimSpace(in.Why), Objective: strings.TrimSpace(in.Objective)})
}

func (a *API) project(_ http.ResponseWriter, r *http.Request) (any, error) {
	ctx, id := r.Context(), r.PathValue("id")
	p, err := a.Store.Project(ctx, id)
	if err != nil {
		return nil, err
	}
	milestones, err := a.Store.Milestones(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := a.Store.Tasks(ctx, "", id)
	if err != nil {
		return nil, err
	}
	all, err := a.Store.Repositories(ctx)
	if err != nil {
		return nil, err
	}
	repos := slices.DeleteFunc(all, func(x core.Repository) bool { return x.ProjectID == nil || *x.ProjectID != id })
	now := time.Now()
	events, err := a.Store.Events(ctx, now.AddDate(0, 0, -90), now.Add(time.Minute), &id, 40)
	if err != nil {
		return nil, err
	}
	return map[string]any{"project": p, "milestones": milestones, "tasks": tasks, "repositories": repos, "activity": events}, nil
}

func (a *API) addMilestone(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title string `json:"title"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Store.AddMilestone(r.Context(), r.PathValue("id"), in.Title)
}

func (a *API) createTask(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title           string  `json:"title"`
		Notes           string  `json:"notes"`
		StartingStep    string  `json:"starting_step"`
		EstimateMinutes *int    `json:"estimate_minutes"`
		DueOn           *string `json:"due_on"`
		ProjectID       *string `json:"project_id"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Store.CreateTask(r.Context(), core.Task{Title: in.Title, Notes: in.Notes, StartingStep: in.StartingStep,
		EstimateMinutes: in.EstimateMinutes, DueOn: in.DueOn, ProjectID: in.ProjectID})
}

func (a *API) createIdea(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Title     string  `json:"title"`
		Notes     string  `json:"notes"`
		Kind      string  `json:"kind"`
		ProjectID *string `json:"project_id"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return a.Store.CreateIdea(r.Context(), core.Idea{Title: in.Title, Notes: in.Notes, Kind: in.Kind, ProjectID: in.ProjectID})
}

func (a *API) patchRepository(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Ignored *bool `json:"ignored"`
		Track   bool  `json:"track"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	ctx, id := r.Context(), r.PathValue("id")
	if in.Track {
		if err := a.Watcher.Track(ctx, id); err != nil {
			return nil, err
		}
		a.Scheduler.Trigger(ScanJob)
	} else if in.Ignored != nil {
		if err := a.Store.SetRepositoryIgnored(ctx, id, *in.Ignored); err != nil {
			return nil, err
		}
	}
	return a.Store.Repository(ctx, id)
}

// scan looks at every repository before answering, so the caller sees the result.
func (a *API) scan(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := a.Watcher.Scan(r.Context(), true); err != nil {
		return nil, err
	}
	return a.Watcher.Status(), nil
}

func (a *API) patchSettings(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in core.SettingsPatch
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	set, err := a.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if in.ScanRoots != nil {
		roots := []string{}
		for _, raw := range *in.ScanRoots {
			root, err := checkFolder(raw)
			if err != nil {
				return nil, err
			}
			if !slices.Contains(roots, root) {
				roots = append(roots, root)
			}
		}
		set.ScanRoots, set.RootsConfigured = roots, true
	}
	if in.GitTracking != nil {
		set.GitTracking = *in.GitTracking
	}
	if in.GitEmails != nil {
		set.GitEmails = []string{}
		for _, e := range *in.GitEmails {
			if e = strings.ToLower(strings.TrimSpace(e)); e == "" {
				continue
			}
			if !strings.Contains(e, "@") || strings.ContainsAny(e, " <>") {
				return nil, core.InvalidError(e + " doesn't look like an email address.")
			}
			set.GitEmails = append(set.GitEmails, e)
		}
	}
	if in.ActiveLimit != nil {
		if *in.ActiveLimit < 1 || *in.ActiveLimit > 10 {
			return nil, core.InvalidError("Choose between 1 and 10 active projects.")
		}
		set.ActiveLimit = *in.ActiveLimit
	}
	if in.QuietAfterDays != nil {
		if *in.QuietAfterDays < 3 || *in.QuietAfterDays > 365 {
			return nil, core.InvalidError("Choose between 3 and 365 days.")
		}
		set.QuietAfterDays = *in.QuietAfterDays
	}
	if in.Practice != nil {
		set.Practice = *in.Practice
	}
	if in.PracticePerWeek != nil {
		if *in.PracticePerWeek < 1 || *in.PracticePerWeek > 30 {
			return nil, core.InvalidError("Choose between 1 and 30 problems a week.")
		}
		set.PracticePerWeek = *in.PracticePerWeek
	}
	if in.LeetCodeUsername != nil {
		name := strings.TrimSpace(*in.LeetCodeUsername)
		if _, after, ok := strings.Cut(name, "leetcode.com/"); ok { // a pasted profile link
			name = strings.Trim(strings.TrimPrefix(after, "u/"), "/")
		}
		if strings.ContainsAny(name, "/ ?#") || len(name) > 60 {
			return nil, core.InvalidError("Write your LeetCode username, or paste the link to your profile.")
		}
		set.LeetCodeUsername = name
	}
	if in.Breaks != nil {
		set.Breaks = []string{}
		for _, b := range *in.Breaks {
			if b = strings.TrimSpace(b); b != "" && len(b) <= 200 {
				set.Breaks = append(set.Breaks, b)
			}
		}
	}
	if err := a.checkAISettings(in, &set); err != nil {
		return nil, err
	}
	if in.FocusBell != nil {
		set.FocusBell = *in.FocusBell
	}
	if in.CopyURL != nil {
		set.CopyURL = ""
		if strings.TrimSpace(*in.CopyURL) != "" {
			link, err := mirror.CheckURL(*in.CopyURL)
			if err != nil {
				return nil, err
			}
			set.CopyURL = link
		}
	}
	if in.PhoneSync != nil {
		if a.Phone != nil {
			if err := a.Phone.Set(*in.PhoneSync); err != nil {
				return nil, err
			}
		}
		set.PhoneSync = *in.PhoneSync
	}
	if in.LearningSites != nil {
		set.LearningSites = []string{}
		for _, x := range *in.LearningSites {
			x = strings.ToLower(strings.TrimSpace(x))
			x = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(x, "https://"), "http://"), "www.")
			if x = strings.TrimSuffix(x, "/"); x == "" {
				continue
			}
			if !strings.Contains(x, ".") || strings.ContainsAny(x, " ?#") || len(x) > 200 {
				return nil, core.InvalidError("Write a site like go.dev, or part of one like nextjs.org/docs.")
			}
			if !slices.Contains(set.LearningSites, x) {
				set.LearningSites = append(set.LearningSites, x)
			}
		}
	}
	if in.LearningWords != nil {
		set.LearningWords = []string{}
		for _, x := range *in.LearningWords {
			if x = strings.ToLower(strings.TrimSpace(x)); x != "" && len(x) <= 60 {
				set.LearningWords = append(set.LearningWords, x)
			}
		}
	}
	if in.AppTracking != nil {
		if *in.AppTracking && !set.AppTracking {
			if err := a.Apps.Forget(r.Context()); err != nil { // the time it was off stays unknown
				return nil, err
			}
		}
		set.AppTracking = *in.AppTracking
	}
	if in.ExcludedApps != nil {
		set.ExcludedApps = []string{}
		for _, x := range *in.ExcludedApps {
			if x = strings.TrimSpace(x); x != "" && len(x) <= 200 {
				set.ExcludedApps = append(set.ExcludedApps, x)
			}
		}
	}
	if in.GitHubUsername != nil {
		name := strings.Trim(strings.TrimSpace(*in.GitHubUsername), "@/")
		if _, after, ok := strings.Cut(name, "github.com/"); ok {
			name = after
		}
		if strings.ContainsAny(name, "/ ?#") || len(name) > 60 {
			return nil, core.InvalidError("Write your GitHub username, or paste the link to your profile.")
		}
		set.GitHubUsername = name
	}
	if in.KeepDays != nil {
		if *in.KeepDays != 0 && (*in.KeepDays < 30 || *in.KeepDays > 3650) {
			return nil, core.InvalidError("Keep activity for 30 to 3650 days, or 0 for ever.")
		}
		set.KeepDays = *in.KeepDays
	}
	if in.Editor != nil {
		if *in.Editor != "" && !slices.ContainsFunc(opener.Editors(), func(e opener.Editor) bool { return e.Command == *in.Editor }) {
			return nil, core.InvalidError("Orbit doesn't know that editor, or it isn't installed.")
		}
		set.Editor = *in.Editor
	}
	if err := a.Store.SaveSettings(r.Context(), set); err != nil {
		return nil, err
	}
	if in.GitHubUsername != nil {
		a.Scheduler.Trigger(GitHubJob)
	}
	if in.LeetCodeUsername != nil || in.Practice != nil {
		a.Scheduler.Trigger(PracticeJob)
	}
	a.Scheduler.Trigger(ScanJob)
	return set, nil
}

func checkFolder(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		return "", core.InvalidError("Write the full path of the folder, such as ~/Projects.")
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", core.InvalidError("Orbit can't find the folder " + raw + ".")
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return "", core.InvalidError(raw + " isn't a folder.")
	}
	if real == "/" {
		return "", core.InvalidError("Choose the folder that holds your projects, not the whole disk.")
	}
	return real, nil
}

func (a *API) export(w http.ResponseWriter, r *http.Request) (any, error) {
	v, err := a.Brief.Export(r.Context())
	if err == nil {
		w.Header().Set("Content-Disposition", `attachment; filename="orbit-export-`+time.Now().Format(time.DateOnly)+`.json"`)
	}
	return v, err
}
