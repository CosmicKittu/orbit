package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"orbit/internal/core"
)

// forgottenAfter is how long past its planned end a session may run before it
// is treated as left on by accident.
const forgottenAfter = 90 * time.Minute

const focusSelect = `SELECT f.id, f.action_key, f.title, f.goal, f.project_id, COALESCE(p.name, ''), f.planned_minutes,
	f.started_at, f.ended_at, f.outcome, f.next_step FROM focus_sessions f LEFT JOIN projects p ON p.id = f.project_id`

func scanFocus(r scanner) (core.FocusSession, error) {
	var f core.FocusSession
	var project, outcome sql.NullString
	var started int64
	var ended sql.NullInt64
	err := r.Scan(&f.ID, &f.ActionKey, &f.Title, &f.Goal, &project, &f.ProjectName, &f.PlannedMinutes, &started, &ended, &outcome, &f.NextStep)
	f.ProjectID, f.Outcome, f.StartedAt, f.EndedAt = strPtr(project), strPtr(outcome), fromMS(started), fromNull(ended)
	return f, err
}

func (s *Store) CurrentFocus(ctx context.Context) (*core.FocusSession, error) {
	f, err := one(s.db.QueryRowContext(ctx, focusSelect+` WHERE f.ended_at IS NULL`), scanFocus)
	if errors.Is(err, core.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	planned := f.StartedAt.Add(time.Duration(f.PlannedMinutes) * time.Minute)
	if s.now().Sub(planned) > forgottenAfter {
		_, err := s.db.ExecContext(ctx, `UPDATE focus_sessions SET ended_at = ?, outcome = 'expired' WHERE id = ? AND ended_at IS NULL`, ms(planned), f.ID)
		return nil, err
	}
	return &f, nil
}

func (s *Store) StartFocus(ctx context.Context, f core.FocusSession) (core.FocusSession, error) {
	f.Title = strings.TrimSpace(f.Title)
	if f.Title == "" {
		return f, core.InvalidError("Say what you want to focus on.")
	}
	if f.PlannedMinutes < 1 || f.PlannedMinutes > 240 {
		return f, core.InvalidError("A focus session can be 1 to 240 minutes.")
	}
	if _, err := s.EndFocus(ctx, "stopped", ""); err != nil {
		return f, err
	}
	f.ID = core.NewID()
	if err := s.checkProject(ctx, s.db, f.ProjectID); err != nil {
		return f, err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO focus_sessions (id, action_key, title, goal, project_id, planned_minutes, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, f.ID, f.ActionKey, f.Title, f.Goal, emptyToNull(f.ProjectID), f.PlannedMinutes, ms(s.now()))
	if err != nil {
		return f, err
	}
	return one(s.db.QueryRowContext(ctx, focusSelect+` WHERE f.id = ?`, f.ID), scanFocus)
}

func (s *Store) ExtendFocus(ctx context.Context, minutes int) (*core.FocusSession, error) {
	f, err := s.CurrentFocus(ctx)
	if err != nil || f == nil {
		return f, err
	}
	// Going on after a first step means going on with the full task.
	// Extending counts from now, so the extra time is the time that was asked for.
	spent := int(s.now().Sub(f.StartedAt).Minutes())
	planned := max(spent, f.PlannedMinutes) + minutes
	if minutes < 1 || planned > 600 {
		return nil, core.InvalidError("That is too long for one session.")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE focus_sessions SET planned_minutes = ?,
		title = CASE WHEN goal <> '' THEN goal ELSE title END, goal = '' WHERE id = ?`, planned, f.ID); err != nil {
		return nil, err
	}
	return s.CurrentFocus(ctx)
}

func (s *Store) EndFocus(ctx context.Context, outcome, nextStep string) (*core.FocusSession, error) {
	f, err := s.CurrentFocus(ctx)
	if err != nil || f == nil {
		return f, err
	}
	nextStep = strings.TrimSpace(nextStep)
	if _, err := s.db.ExecContext(ctx, `UPDATE focus_sessions SET ended_at = ?, outcome = ?, next_step = ? WHERE id = ?`,
		ms(s.now()), outcome, nextStep, f.ID); err != nil {
		return nil, err
	}
	ended, err := one(s.db.QueryRowContext(ctx, focusSelect+` WHERE f.id = ?`, f.ID), scanFocus)
	return &ended, err
}

func (s *Store) FocusSince(ctx context.Context, since time.Time) ([]core.FocusSession, error) {
	return collect(ctx, s.db, scanFocus, focusSelect+` WHERE f.started_at >= ? ORDER BY f.started_at DESC`, ms(since))
}

func (s *Store) Energy(ctx context.Context) (*core.Energy, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'energy'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e core.Energy
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return nil, err
	}
	if e.Level == "" || s.now().Sub(e.SetAt) > core.EnergyLasts {
		return nil, nil
	}
	return &e, nil
}

func (s *Store) SetEnergy(ctx context.Context, level string) error {
	switch level {
	case "", "low", "medium", "high":
	default:
		return core.InvalidError("Energy is low, medium or high.")
	}
	raw, err := json.Marshal(core.Energy{Level: level, SetAt: s.now().UTC()})
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('energy', ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, string(raw), ms(s.now()))
	return err
}

// ---- practice

const problemSelect = `SELECT p.id, p.slug, p.title, p.difficulty, p.topics, p.notes, p.review_stage, p.review_on,
	(SELECT MAX(at) FROM problem_attempts a WHERE a.problem_id = p.id),
	(SELECT COUNT(*) FROM problem_attempts a WHERE a.problem_id = p.id) FROM problems p`

func scanProblem(r scanner) (core.Problem, error) {
	var p core.Problem
	var topics string
	var review sql.NullString
	var last sql.NullInt64
	if err := r.Scan(&p.ID, &p.Slug, &p.Title, &p.Difficulty, &topics, &p.Notes, &p.ReviewStage, &review, &last, &p.Attempts); err != nil {
		return p, err
	}
	p.ReviewOn, p.LastTriedAt = strPtr(review), fromNull(last)
	return p, json.Unmarshal([]byte(topics), &p.Topics)
}

func (s *Store) Problems(ctx context.Context) ([]core.Problem, error) {
	return collect(ctx, s.db, scanProblem, problemSelect+` ORDER BY 9 DESC NULLS LAST, p.title`)
}

func (s *Store) Problem(ctx context.Context, slug string) (core.Problem, error) {
	return one(s.db.QueryRowContext(ctx, problemSelect+` WHERE p.slug = ?`, slug), scanProblem)
}

func (s *Store) SaveProblem(ctx context.Context, p core.Problem) (core.Problem, error) {
	if p.Topics == nil {
		p.Topics = []string{}
	}
	topics, err := json.Marshal(p.Topics)
	if err != nil {
		return p, err
	}
	if err := checkDate(p.ReviewOn); err != nil {
		return p, err
	}
	now := ms(s.now())
	_, err = s.db.ExecContext(ctx, `INSERT INTO problems (id, slug, title, difficulty, topics, notes, review_stage, review_on, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (slug) DO UPDATE SET title = excluded.title, difficulty = excluded.difficulty, topics = excluded.topics,
			notes = excluded.notes, review_stage = excluded.review_stage, review_on = excluded.review_on, updated_at = excluded.updated_at`,
		core.NewID(), p.Slug, p.Title, p.Difficulty, string(topics), p.Notes, p.ReviewStage, emptyToNull(p.ReviewOn), now, now)
	if err != nil {
		return p, err
	}
	return s.Problem(ctx, p.Slug)
}

func (s *Store) DeleteProblem(ctx context.Context, slug string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM problems WHERE slug = ?`, slug))
}

func (s *Store) AddAttempt(ctx context.Context, a core.Attempt) (bool, error) {
	var external any
	if a.ExternalID != "" {
		external = a.ExternalID
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO problem_attempts (id, problem_id, at, result, source, external_id)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, core.NewID(), a.ProblemID, ms(a.At), a.Result, a.Source, external)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *Store) AttemptsSince(ctx context.Context, since time.Time) ([]core.Attempt, error) {
	return collect(ctx, s.db, func(r scanner) (core.Attempt, error) {
		var a core.Attempt
		var at int64
		err := r.Scan(&a.ProblemID, &at, &a.Result, &a.Source)
		a.At = fromMS(at)
		return a, err
	}, `SELECT problem_id, at, result, source FROM problem_attempts WHERE at >= ? ORDER BY at DESC`, ms(since))
}
