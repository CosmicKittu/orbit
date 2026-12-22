package practice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/core"
)

// LeetCode reads a public profile through LeetCode's own website interface.
// It is unofficial: no login, no key, and it can change without notice.
// Everything still works by hand when it does.
type LeetCode struct {
	URL  string
	HTTP *http.Client

	mu     sync.Mutex
	status SyncStatus
}

type SyncStatus struct {
	Enabled    bool       `json:"enabled"`
	OK         bool       `json:"ok"`
	Message    string     `json:"message"`
	LastSyncAt *time.Time `json:"last_sync_at"`
}

func NewLeetCode() *LeetCode {
	return &LeetCode{URL: "https://leetcode.com/graphql", HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *LeetCode) Status() SyncStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

func (c *LeetCode) set(s SyncStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.LastSyncAt == nil {
		s.LastSyncAt = c.status.LastSyncAt
	}
	c.status = s
}

var errNoUser = errors.New("LeetCode has no public profile with that name")

func (c *LeetCode) query(ctx context.Context, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://leetcode.com/")
	req.Header.Set("User-Agent", "Orbit (personal practice tracker)")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return errors.New("LeetCode can't be reached right now")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("LeetCode answered with status %d", res.StatusCode)
	}
	var envelope struct {
		Data   json.RawMessage
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return errors.New("LeetCode's answer has changed and can't be read")
	}
	if len(envelope.Errors) > 0 {
		if strings.Contains(strings.ToLower(envelope.Errors[0].Message), "user does not exist") {
			return errNoUser
		}
		return errors.New("LeetCode refused the request: " + envelope.Errors[0].Message)
	}
	if err := json.Unmarshal(envelope.Data, out); err != nil {
		return errors.New("LeetCode's answer has changed and can't be read")
	}
	return nil
}

type submission struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	TitleSlug string `json:"titleSlug"`
	Timestamp string `json:"timestamp"`
}

func (c *LeetCode) recent(ctx context.Context, user string) ([]submission, error) {
	var out struct {
		MatchedUser *struct{ Username string }
		Recent      []submission `json:"recentAcSubmissionList"`
	}
	err := c.query(ctx, `query recent($username: String!, $limit: Int!) {
		matchedUser(username: $username) { username }
		recentAcSubmissionList(username: $username, limit: $limit) { id title titleSlug timestamp }
	}`, map[string]any{"username": user, "limit": 20}, &out)
	if err == nil && out.MatchedUser == nil {
		err = errNoUser
	}
	return out.Recent, err
}

func (c *LeetCode) details(ctx context.Context, slug string) (difficulty string, topics []string, err error) {
	var out struct {
		Question *struct {
			Difficulty string
			TopicTags  []struct{ Name string }
		}
	}
	err = c.query(ctx, `query details($slug: String!) { question(titleSlug: $slug) { difficulty topicTags { name } } }`,
		map[string]any{"slug": slug}, &out)
	if err != nil || out.Question == nil {
		return "", nil, err
	}
	switch d := strings.ToLower(out.Question.Difficulty); d {
	case "easy", "medium", "hard":
		difficulty = d
	}
	for _, t := range out.Question.TopicTags {
		topics = append(topics, t.Name)
	}
	return difficulty, topics, nil
}

// Sync adds problems solved on LeetCode since the last time. A failure is
// shown on the Integrations page and changes nothing else.
func (s *Service) Sync(ctx context.Context) error {
	set, err := s.Store.Settings(ctx)
	if err != nil {
		return err
	}
	if set.LeetCodeUsername == "" || !set.Practice {
		s.Client.set(SyncStatus{Message: "Add your LeetCode username to bring in solved problems."})
		return nil
	}
	recent, err := s.Client.recent(ctx, set.LeetCodeUsername)
	if err != nil {
		if ctx.Err() == nil {
			s.Client.set(SyncStatus{Enabled: true, Message: err.Error() + ". You can still add problems by hand."})
		}
		return nil // expected now and then, so not a job failure
	}
	before, err := s.Store.Problems(ctx)
	if err != nil {
		return err
	}
	first := len(before) == 0
	spread := 0
	for i := len(recent) - 1; i >= 0; i-- { // oldest first
		if err := s.add(ctx, recent[i], first, &spread); err != nil {
			return err
		}
	}
	now := s.Clock().UTC()
	s.Client.set(SyncStatus{Enabled: true, OK: true, LastSyncAt: &now})
	return nil
}

func (s *Service) add(ctx context.Context, x submission, first bool, spread *int) error {
	sec, err := strconv.ParseInt(x.Timestamp, 10, 64)
	slug, _, slugErr := Slug(x.TitleSlug)
	if err != nil || slugErr != nil || x.ID == "" {
		return nil // skip an entry we don't understand
	}
	at := time.Unix(sec, 0).UTC()
	p, err := s.Store.Problem(ctx, slug)
	isNew := errors.Is(err, core.ErrNotFound)
	if err != nil && !isNew {
		return err
	}
	if isNew {
		p = core.Problem{Slug: slug, Title: x.Title}
		if p.Difficulty, p.Topics, err = s.Client.details(ctx, slug); err != nil {
			// The solve matters more than its labels.
			if known, ok := bySlug[slug]; ok {
				p.Difficulty, p.Topics = known.Difficulty, []string{known.Topic}
			}
		}
		if p, err = s.Store.SaveProblem(ctx, p); err != nil {
			return err
		}
	}
	added, err := s.Store.AddAttempt(ctx, core.Attempt{ProblemID: p.ID, At: at, Result: "solved", Source: "leetcode", ExternalID: x.ID})
	if err != nil || !added {
		return err
	}
	today := *s.day(0)
	solvedOn := at.In(s.Loc).Format(time.DateOnly)
	switch {
	case isNew && first && solvedOn < *s.day(-intervals[0]):
		// Older solves from the first import come back one a day, not all at once.
		*spread++
		p.ReviewStage, p.ReviewOn = 1, s.day(*spread)
	case isNew:
		s.plan(&p, "solved")
	case p.ReviewOn != nil && *p.ReviewOn <= today:
		s.plan(&p, "solved") // solving it again when it was due is the review
	default:
		return nil
	}
	_, err = s.Store.SaveProblem(ctx, p)
	return err
}
