// Package github reads what the user did on GitHub: pull requests, reviews,
// issues, releases, and pushes to repositories that aren't on this computer.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"orbit/internal/core"
	"orbit/internal/source"
)

const Source = "github"

type Store interface {
	core.RepositoryStore
	core.SettingsStore
	core.StateStore
	PutEvents(ctx context.Context, events []core.Event) error
}

type Client struct {
	source.Tracker
	URL   string
	Store Store
	Token func() string
	Clock func() time.Time
	HTTP  *http.Client

	etag, etagFor string
	open          atomic.Pointer[[]Item]
}

// Item is an open pull request or issue that concerns the user.
type Item struct {
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Repo      string    `json:"repo"`
	Kind      string    `json:"kind"` // pull | issue
	UpdatedAt time.Time `json:"updated_at"`
}

func New(store Store, token func() string) *Client {
	return &Client{URL: "https://api.github.com", Store: store, Token: token, Clock: time.Now, HTTP: &http.Client{Timeout: 20 * time.Second}}
}

type apiEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Repo struct {
		Name string `json:"name"`
	} `json:"repo"`
	Payload struct {
		Action      string `json:"action"`
		Ref         string `json:"ref"`
		RefType     string `json:"ref_type"`
		Number      int    `json:"number"`
		PullRequest *struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
			Merged bool   `json:"merged"`
		} `json:"pull_request"`
		Issue *struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
		} `json:"issue"`
		Release *struct {
			Name    string `json:"name"`
			TagName string `json:"tag_name"`
		} `json:"release"`
	} `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

var errUnchanged = errors.New("unchanged")

func (c *Client) get(ctx context.Context, path string, conditional bool, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Orbit")
	if t := c.Token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	if conditional && c.etag != "" && c.etagFor == path {
		req.Header.Set("If-None-Match", c.etag)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("GitHub can't be reached right now")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotModified:
		return errUnchanged
	case res.StatusCode == http.StatusUnauthorized:
		return errors.New("GitHub didn't accept the token. Create a new one and save it here")
	case res.StatusCode == http.StatusNotFound:
		return errors.New("GitHub has no user with that name")
	case res.StatusCode == http.StatusTooManyRequests, res.StatusCode == http.StatusForbidden && res.Header.Get("X-RateLimit-Remaining") == "0":
		msg := "GitHub's hourly limit is used up. Orbit tries again later"
		if sec, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			msg = "GitHub's hourly limit is used up until " + time.Unix(sec, 0).Local().Format("15:04")
		}
		return errors.New(msg)
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("GitHub answered with status %d", res.StatusCode)
	}
	if conditional {
		c.etag, c.etagFor = res.Header.Get("ETag"), path
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out); err != nil {
		return errors.New("GitHub's answer can't be read")
	}
	return nil
}

func (c *Client) Sync(ctx context.Context) error {
	set, err := c.Store.Settings(ctx)
	if err != nil {
		return err
	}
	if set.GitHubUsername == "" {
		c.open.Store(nil)
		c.Off("Add your GitHub username to bring in pull requests, reviews and issues.")
		return nil
	}
	if set.Paused(c.Clock()) {
		c.Off("Tracking is paused.")
		return nil
	}
	if err := c.sync(ctx, set.GitHubUsername); err != nil && ctx.Err() == nil {
		c.Problem(err.Error() + ".")
	}
	return nil
}

func (c *Client) sync(ctx context.Context, user string) error {
	repos, err := c.Store.Repositories(ctx)
	if err != nil {
		return err
	}
	local := map[string]*core.Repository{} // "owner/name" in lower case
	for i := range repos {
		if name := RepoName(repos[i].RemoteURL); name != "" {
			local[name] = &repos[i]
		}
	}
	feed := "/users/" + url.PathEscape(user) + "/events"
	note := ""
	if c.Token() == "" {
		feed += "/public"
		note = "Public activity only. Add a token to include private repositories."
	}
	var got []apiEvent
	err = c.get(ctx, feed+"?per_page=100", true, &got)
	if err != nil && !errors.Is(err, errUnchanged) {
		return err
	}
	var events []core.Event
	for _, e := range got {
		if x, ok := normalize(e, local); ok {
			events = append(events, x)
		}
	}
	if err := c.Store.PutEvents(ctx, events); err != nil {
		return err
	}
	var found struct {
		Items []struct {
			Title         string    `json:"title"`
			HTMLURL       string    `json:"html_url"`
			RepositoryURL string    `json:"repository_url"`
			UpdatedAt     time.Time `json:"updated_at"`
			PullRequest   *struct{} `json:"pull_request"`
		} `json:"items"`
	}
	q := url.Values{"q": {"is:open archived:false involves:" + user}, "sort": {"updated"}, "per_page": {"20"}}
	if err := c.get(ctx, "/search/issues?"+q.Encode(), false, &found); err != nil {
		return err
	}
	open := []Item{}
	for _, i := range found.Items {
		x := Item{Title: i.Title, URL: i.HTMLURL, Repo: strings.TrimPrefix(i.RepositoryURL, c.URL+"/repos/"), Kind: "issue", UpdatedAt: i.UpdatedAt}
		if i.PullRequest != nil {
			x.Kind = "pull"
		}
		if strings.HasPrefix(x.URL, "https://") { // it becomes a link
			open = append(open, x)
		}
	}
	c.open.Store(&open)
	c.Good(c.Clock(), note)
	return nil
}

// Open lists pull requests and issues waiting somewhere, newest first.
func (c *Client) Open() []Item {
	if p := c.open.Load(); p != nil {
		return *p
	}
	return []Item{}
}

// RepoName reads "owner/name" from a GitHub remote, or "".
func RepoName(remote string) string {
	s := strings.ToLower(strings.TrimSuffix(remote, ".git"))
	_, rest, ok := strings.Cut(s, "github.com")
	if !ok || len(rest) < 2 {
		return ""
	}
	parts := strings.Split(strings.Trim(rest[1:], "/"), "/")
	if len(parts) != 2 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}

func normalize(e apiEvent, local map[string]*core.Repository) (core.Event, bool) {
	repo := path.Base(e.Repo.Name)
	at := local[strings.ToLower(e.Repo.Name)]
	p := e.Payload
	kind, title := "", ""
	switch e.Type {
	case "PullRequestEvent":
		number, name := p.Number, ""
		merged := p.Action == "merged"
		if p.PullRequest != nil {
			number, name = max(number, p.PullRequest.Number), p.PullRequest.Title
			merged = merged || p.PullRequest.Merged
		}
		if name == "" { // GitHub leaves the title out of some events
			name = fmt.Sprintf("#%d in %s", number, repo)
		}
		switch {
		case p.Action == "opened":
			kind, title = "pr_opened", "Opened pull request: "+name
		case merged:
			kind, title = "pr_merged", "Merged pull request: "+name
		}
	case "PullRequestReviewEvent":
		if p.PullRequest != nil {
			name := p.PullRequest.Title
			if name == "" {
				name = fmt.Sprintf("#%d in %s", p.PullRequest.Number, repo)
			}
			kind, title = "pr_reviewed", "Reviewed pull request: "+name
		}
	case "IssuesEvent":
		if p.Issue != nil && (p.Action == "opened" || p.Action == "closed") {
			kind, title = "issue_"+p.Action, strings.ToUpper(p.Action[:1])+p.Action[1:]+" issue: "+p.Issue.Title
		}
	case "ReleaseEvent":
		if p.Release != nil && p.Action == "published" {
			name := p.Release.Name
			if name == "" {
				name = p.Release.TagName
			}
			kind, title = "release", "Released "+repo+" "+name
		}
	case "CreateEvent":
		if p.RefType == "repository" {
			kind, title = "repo_created", "Created repository "+repo
		}
	case "PushEvent":
		// Local repositories already report their commits, with messages.
		if at == nil {
			kind, title = "pushed", "Pushed to "+e.Repo.Name
		}
	}
	if kind == "" || e.ID == "" {
		return core.Event{}, false
	}
	x := core.Event{Source: Source, Kind: kind, ExternalID: e.ID, OccurredAt: e.CreatedAt.UTC(), Title: title}
	if at != nil && !at.Ignored {
		x.ProjectID = at.ProjectID
	}
	return x, true
}
