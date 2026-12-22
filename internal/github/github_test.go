package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

// SAMPLE DATA in the shape GitHub's events and search APIs return.
const feed = `[
 {"id":"1","type":"PullRequestEvent","repo":{"name":"Sample/web"},"created_at":"2026-03-04T10:00:00Z","payload":{"action":"opened","number":7,"pull_request":{"number":7,"title":"Add login page"}}},
 {"id":"2","type":"PullRequestEvent","repo":{"name":"Sample/web"},"created_at":"2026-03-04T11:00:00Z","payload":{"action":"merged","number":7,"pull_request":{"number":7}}},
 {"id":"3","type":"PushEvent","repo":{"name":"sample/web"},"created_at":"2026-03-04T11:01:00Z","payload":{"ref":"refs/heads/main"}},
 {"id":"4","type":"PushEvent","repo":{"name":"sample/elsewhere"},"created_at":"2026-03-04T11:02:00Z","payload":{}},
 {"id":"5","type":"WatchEvent","repo":{"name":"x/y"},"created_at":"2026-03-04T11:03:00Z","payload":{"action":"started"}},
 {"id":"6","type":"IssuesEvent","repo":{"name":"x/y"},"created_at":"2026-03-04T11:04:00Z","payload":{"action":"closed","issue":{"number":3,"title":"Crash on start"}}}]`

func TestSync(t *testing.T) {
	var paths []string
	conditional := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+" "+r.Header.Get("Authorization"))
		if strings.HasPrefix(r.URL.Path, "/search") {
			fmt.Fprintf(w, `{"items":[{"title":"Fix build","html_url":"https://github.com/sample/web/pull/9","repository_url":"http://%s/repos/sample/web","updated_at":"2026-03-04T10:00:00Z","pull_request":{}},
				{"title":"Bad link","html_url":"javascript:alert(1)"}]}`, r.Host)
			return
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			conditional++
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		fmt.Fprint(w, feed)
	}))
	defer srv.Close()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p, _ := store.CreateProject(ctx, core.Project{Name: "web"})
	store.SaveRepository(ctx, core.Repository{ID: core.NewID(), Path: "/x/web", Name: "web", RemoteURL: "git@github.com:sample/web.git", ProjectID: &p.ID, CreatedAt: time.Now()})

	token := ""
	c := New(store, func() string { return token })
	c.URL = srv.URL
	c.Sync(ctx)
	if c.Status().Enabled || len(paths) > 0 {
		t.Fatal("nothing should be asked without a username")
	}
	set, _ := store.Settings(ctx)
	set.GitHubUsername = "sample"
	store.SaveSettings(ctx, set)
	c.Sync(ctx)
	c.Sync(ctx)
	if !c.Status().OK || conditional != 1 {
		t.Fatalf("status %+v, conditional %d", c.Status(), conditional)
	}
	events, _ := store.Events(ctx, time.UnixMilli(0), time.Now().AddDate(10, 0, 0), nil, 100)
	var titles []string
	for _, e := range events {
		titles = append(titles, e.Title+"|"+e.ProjectName)
	}
	want := "Closed issue: Crash on start|\nPushed to sample/elsewhere|\nMerged pull request: #7 in web|web\nOpened pull request: Add login page|web"
	if got := strings.Join(titles, "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if o := c.Open(); len(o) != 1 || o[0].Repo != "sample/web" || o[0].Kind != "pull" {
		t.Errorf("open: %+v", o)
	}
	token = "sample-token"
	c.Sync(ctx)
	if last := paths[len(paths)-2]; last != "/users/sample/events Bearer sample-token" {
		t.Errorf("with a token: %s", last)
	}
}

func TestRepoName(t *testing.T) {
	for in, want := range map[string]string{"https://github.com/A/b.git": "a/b", "git@github.com:a/B.git": "a/b", "ssh://git@github.com/a/b": "a/b", "https://gitlab.com/a/b": "", "": ""} {
		if got := RepoName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
