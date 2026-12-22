package api

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/calendar"
	"orbit/internal/core"
	"orbit/internal/mirror"
	"orbit/internal/opener"
)

const (
	AppsJob   = "app activity"
	GitHubJob = "github sync"
)

func (a *API) trackRoutes(route func(string, handler)) {
	route("GET /api/v1/timeline", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.Brief.Day(r.Context(), r.URL.Query().Get("date"))
	})
	route("GET /api/v1/search", a.search)
	route("POST /api/v1/projects/{id}/open", a.openProject)
	route("POST /api/v1/pause", a.pause)
	route("DELETE /api/v1/pause", a.unpause)
	route("GET /api/v1/github", func(http.ResponseWriter, *http.Request) (any, error) { return a.GitHub.Open(), nil })
	route("PUT /api/v1/keys/{name}", a.setKey)
	route("POST /api/v1/sync/{name}", a.syncNow)
	// Makes the key for the copy. This is the only time it is shown.
	route("POST /api/v1/copy/key", func(http.ResponseWriter, *http.Request) (any, error) {
		key := mirror.NewKey()
		return map[string]string{"key": key}, a.Keys.Set("copy", key)
	})
	route("DELETE /api/v1/copy", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		if err := a.Copy.Erase(r.Context()); err != nil {
			return nil, err
		}
		set, err := a.Store.Settings(r.Context())
		if err != nil {
			return nil, err
		}
		set.CopyURL = ""
		if err := errors.Join(a.Store.SaveSettings(r.Context(), set), a.Keys.Set("copy", "")); err != nil {
			return nil, err
		}
		return nil, a.Copy.Sync(r.Context())
	})
	route("GET /api/v1/export.csv", a.exportCSV)
	route("DELETE /api/v1/activity/{source}", func(_ http.ResponseWriter, r *http.Request) (any, error) {
		n, err := a.Store.DeleteActivity(r.Context(), r.PathValue("source"))
		return map[string]int64{"deleted": n}, err
	})
	route("POST /api/v1/wipe", a.wipe)
}

func (a *API) search(_ http.ResponseWriter, r *http.Request) (any, error) {
	v := r.URL.Query()
	q := core.Query{Text: v.Get("q"), ProjectID: v.Get("project_id"), Limit: 60}
	if k := v.Get("kind"); k != "" {
		q.Kinds = strings.Split(k, ",")
	}
	for name, to := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if raw := v.Get(name); raw != "" {
			day, err := time.ParseInLocation(time.DateOnly, raw, a.Brief.Loc)
			if err != nil {
				return nil, core.InvalidError("Write the date like 2026-01-31.")
			}
			if name == "to" {
				day = day.AddDate(0, 0, 1) // the last day counts too
			}
			*to = day
		}
	}
	return a.Store.Search(r.Context(), q)
}

// openProject starts the editor in the folder that was worked in last.
func (a *API) openProject(_ http.ResponseWriter, r *http.Request) (any, error) {
	repos, err := a.Store.Repositories(r.Context())
	if err != nil {
		return nil, err
	}
	set, err := a.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	for _, x := range repos { // newest activity first
		if x.ProjectID != nil && *x.ProjectID == r.PathValue("id") && !x.Ignored && x.MissingSince == nil {
			return opener.Open(set.Editor, x.Path)
		}
	}
	return nil, core.InvalidError("That project has no folder on this computer.")
}

func (a *API) pause(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Minutes int `json:"minutes"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Minutes == 0 {
		in.Minutes = 60
	}
	if in.Minutes < 1 || in.Minutes > 7*24*60 {
		return nil, core.InvalidError("Pause for one minute up to a week.")
	}
	set, err := a.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if !set.Paused(time.Now()) {
		// What came before the pause still counts, but pausing never waits long.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		_ = a.Apps.Sync(ctx)
		cancel()
	}
	until := time.Now().UTC().Add(time.Duration(in.Minutes) * time.Minute).Truncate(time.Second)
	set.PausedUntil = &until
	if err := a.Store.SaveSettings(r.Context(), set); err != nil {
		return nil, err
	}
	return set, a.Apps.Forget(r.Context())
}

func (a *API) unpause(_ http.ResponseWriter, r *http.Request) (any, error) {
	set, err := a.Store.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	if set.Paused(time.Now()) {
		if err := a.Apps.Forget(r.Context()); err != nil {
			return nil, err
		}
	}
	set.PausedUntil = nil
	if err := a.Store.SaveSettings(r.Context(), set); err != nil {
		return nil, err
	}
	for _, job := range []string{ScanJob, AppsJob, GitHubJob} {
		a.Scheduler.Trigger(job)
	}
	return set, nil
}

// Keys that can be stored. They can be replaced or removed, never read back.
var keyNames = []string{"github", "nvidia", "gemini", "calendar", "copy"}

func (a *API) setKey(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Value string `json:"value"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	if !slices.Contains(keyNames, name) {
		return nil, core.ErrNotFound
	}
	in.Value = strings.TrimSpace(in.Value)
	if len(in.Value) > 1000 || strings.ContainsAny(in.Value, " \n\r\t") {
		return nil, core.InvalidError("That doesn't look like a key. Copy it again, without spaces.")
	}
	if err := checkKey(name, in.Value); err != nil {
		return nil, err
	}
	if err := a.Keys.Set(name, in.Value); err != nil {
		return nil, err
	}
	switch name {
	case "github":
		a.Scheduler.Trigger(GitHubJob)
	case "calendar":
		if in.Value == "" {
			if _, err := a.Store.DeleteActivity(r.Context(), calendar.Source); err != nil {
				return nil, err
			}
		}
		a.Scheduler.Trigger(CalendarJob)
	}
	return a.hasKeys(), nil
}

func (a *API) hasKeys() map[string]bool {
	out := map[string]bool{}
	for _, k := range keyNames {
		out[k] = a.Keys.Get(k) != ""
	}
	return out
}

func (a *API) syncNow(_ http.ResponseWriter, r *http.Request) (any, error) {
	switch r.PathValue("name") {
	case "github":
		err := a.GitHub.Sync(r.Context())
		return a.GitHub.Status(), err
	case "copy":
		err := a.Copy.Sync(r.Context())
		return a.Copy.Status(), err
	case "calendar":
		err := a.Calendar.Sync(r.Context())
		return a.Calendar.Status(), err
	case "activitywatch":
		err := a.Apps.Sync(r.Context())
		return a.Apps.Status(), err
	}
	return nil, core.ErrNotFound
}

// exportCSV writes one row per activity event, for a spreadsheet.
func (a *API) exportCSV(w http.ResponseWriter, r *http.Request) (any, error) {
	events, err := a.Store.Events(r.Context(), time.UnixMilli(0), time.Now().AddDate(1, 0, 0), nil, -1)
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="orbit-activity-`+time.Now().Format(time.DateOnly)+`.csv"`)
	out := csv.NewWriter(w)
	out.Write([]string{"when", "until", "source", "kind", "project", "title", "seconds"})
	for _, e := range events {
		until, seconds := "", ""
		if e.EndedAt != nil {
			until = e.EndedAt.Format(time.RFC3339)
		}
		if u := a.Brief.Usage(e); u.Seconds > 0 {
			seconds = strconv.Itoa(u.Seconds)
		}
		title := e.Title
		if title != "" && strings.ContainsRune("=+-@\t\r", rune(title[0])) {
			title = "'" + title // a spreadsheet would run it as a formula
		}
		out.Write([]string{e.OccurredAt.Format(time.RFC3339), until, e.Source, e.Kind, e.ProjectName, title, seconds})
	}
	out.Flush()
	return written{}, out.Error()
}

// written tells wrap that the handler already answered.
type written struct{}

// wipe deletes everything Orbit knows, backups and keys included.
func (a *API) wipe(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Confirm != "delete everything" {
		return nil, core.InvalidError(`Type "delete everything" to confirm.`)
	}
	if err := a.Copy.Erase(r.Context()); err != nil {
		return nil, err
	}
	if err := a.Store.Wipe(r.Context()); err != nil {
		return nil, err
	}
	for _, k := range keyNames {
		if err := a.Keys.Set(k, ""); err != nil {
			return nil, err
		}
	}
	return nil, a.RemoveBackups()
}
