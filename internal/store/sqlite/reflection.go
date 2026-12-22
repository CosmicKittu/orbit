package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"orbit/internal/core"
)

const journalSelect = `SELECT day, facts, note, reflection, reflection_by FROM journal`

func scanJournal(r scanner) (core.JournalEntry, error) {
	var j core.JournalEntry
	var facts string
	err := r.Scan(&j.Day, &facts, &j.Note, &j.Reflection, &j.ReflectionBy)
	j.Facts = json.RawMessage(facts)
	return j, err
}

func (s *Store) Journal(ctx context.Context, limit int) ([]core.JournalEntry, error) {
	return collect(ctx, s.db, scanJournal, journalSelect+` ORDER BY day DESC LIMIT ?`, limit)
}

func (s *Store) JournalDay(ctx context.Context, day string) (core.JournalEntry, error) {
	return one(s.db.QueryRowContext(ctx, journalSelect+` WHERE day = ?`, day), scanJournal)
}

// SaveJournal writes the facts of a day and keeps what was written about it.
func (s *Store) SaveJournal(ctx context.Context, day string, facts json.RawMessage) error {
	now := ms(s.now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO journal (day, facts, created_at, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (day) DO UPDATE SET facts = excluded.facts`, day, string(facts), now, now)
	return err
}

func (s *Store) SetJournalNote(ctx context.Context, day, note string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE journal SET note = ?, updated_at = ? WHERE day = ?`, strings.TrimSpace(note), ms(s.now()), day))
}

func (s *Store) SetReflection(ctx context.Context, day, text, by string) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE journal SET reflection = ?, reflection_by = ?, updated_at = ? WHERE day = ?`, text, by, ms(s.now()), day))
}

const decisionSelect = `SELECT d.id, d.project_id, COALESCE(p.name, ''), d.title, d.why, d.options, d.revisit_on, d.outcome, d.created_at
	FROM decisions d LEFT JOIN projects p ON p.id = d.project_id`

func scanDecision(r scanner) (core.Decision, error) {
	var d core.Decision
	var project, revisit sql.NullString
	var created int64
	err := r.Scan(&d.ID, &project, &d.ProjectName, &d.Title, &d.Why, &d.Options, &revisit, &d.Outcome, &created)
	d.ProjectID, d.RevisitOn, d.CreatedAt = strPtr(project), strPtr(revisit), fromMS(created)
	return d, err
}

func (s *Store) Decisions(ctx context.Context) ([]core.Decision, error) {
	return collect(ctx, s.db, scanDecision, decisionSelect+` ORDER BY d.created_at DESC`)
}

// SaveDecision creates a decision, or replaces the one with the same id.
func (s *Store) SaveDecision(ctx context.Context, d core.Decision) (core.Decision, error) {
	if d.Title = strings.TrimSpace(d.Title); d.Title == "" {
		return d, core.InvalidError("Write down what you decided.")
	}
	if err := checkDate(d.RevisitOn); err != nil {
		return d, err
	}
	if d.ID == "" {
		d.ID = core.NewID()
	} else if _, err := one(s.db.QueryRowContext(ctx, decisionSelect+` WHERE d.id = ?`, d.ID), scanDecision); err != nil {
		return d, err
	}
	now := ms(s.now())
	_, err := s.db.ExecContext(ctx, `INSERT INTO decisions (id, project_id, title, why, options, revisit_on, outcome, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET project_id = excluded.project_id, title = excluded.title, why = excluded.why,
		options = excluded.options, revisit_on = excluded.revisit_on, outcome = excluded.outcome, updated_at = excluded.updated_at`,
		d.ID, emptyToNull(d.ProjectID), d.Title, strings.TrimSpace(d.Why), strings.TrimSpace(d.Options), emptyToNull(d.RevisitOn), strings.TrimSpace(d.Outcome), now, now)
	if err != nil {
		return d, err
	}
	return one(s.db.QueryRowContext(ctx, decisionSelect+` WHERE d.id = ?`, d.ID), scanDecision)
}

func (s *Store) DeleteDecision(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM decisions WHERE id = ?`, id))
}

const aiSelect = `SELECT id, at, provider, model, purpose, hash, sent, answer, error, tokens FROM ai_requests`

func scanAI(r scanner) (core.AIRequest, error) {
	var a core.AIRequest
	var at int64
	err := r.Scan(&a.ID, &at, &a.Provider, &a.Model, &a.Purpose, &a.Hash, &a.Sent, &a.Answer, &a.Error, &a.Tokens)
	a.At = fromMS(at)
	return a, err
}

func (s *Store) AIRequests(ctx context.Context, since time.Time, limit int) ([]core.AIRequest, error) {
	return collect(ctx, s.db, scanAI, aiSelect+` WHERE at >= ? ORDER BY at DESC LIMIT ?`, ms(since), limit)
}

// AddAIRequest records a request and forgets those from over a month ago.
func (s *Store) AddAIRequest(ctx context.Context, a core.AIRequest) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ai_requests WHERE at < ?`, ms(a.At.AddDate(0, 0, -30))); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO ai_requests (id, at, provider, model, purpose, hash, sent, answer, error, tokens) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		core.NewID(), ms(a.At), a.Provider, a.Model, a.Purpose, a.Hash, a.Sent, a.Answer, a.Error, a.Tokens)
	return err
}

// CachedAI returns the answer to an identical earlier request, or nil.
func (s *Store) CachedAI(ctx context.Context, hash string, since time.Time) (*core.AIRequest, error) {
	a, err := one(s.db.QueryRowContext(ctx, aiSelect+` WHERE hash = ? AND error = '' AND at >= ? ORDER BY at DESC LIMIT 1`, hash, ms(since)), scanAI)
	if err == core.ErrNotFound {
		return nil, nil
	}
	return &a, err
}

// ReplaceSuggestions swaps the guesses about a thought that nobody has acted
// on yet. Accepted and dismissed ones stay.
func (s *Store) ReplaceSuggestions(ctx context.Context, captureID string, list []core.Suggestion) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM suggestions WHERE capture_id = ? AND status = 'pending'`, captureID); err != nil {
			return err
		}
		for i, g := range list {
			if _, err := tx.ExecContext(ctx, `INSERT INTO suggestions (id, capture_id, position, kind, title, due_on, method, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				core.NewID(), captureID, 100+i, g.Kind, g.Title, emptyToNull(g.DueOn), g.Method, ms(s.now())); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Capture(ctx context.Context, id string) (core.Capture, error) {
	all, err := s.Captures(ctx, false, -1)
	if err != nil {
		return core.Capture{}, err
	}
	for _, c := range all {
		if c.ID == id {
			return c, nil
		}
	}
	return core.Capture{}, core.ErrNotFound
}

// DeleteEventsFrom forgets a source's events from a moment on, before they are
// read again. Calendar entries can move or disappear.
func (s *Store) DeleteEventsFrom(ctx context.Context, source string, from time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM activity_events WHERE source = ? AND occurred_at >= ?`, source, ms(from))
	return err
}
