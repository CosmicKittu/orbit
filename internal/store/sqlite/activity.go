package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"orbit/internal/core"
)

func scanEvent(r scanner) (core.Event, error) {
	var e core.Event
	var occurred int64
	var ended sql.NullInt64
	var project sql.NullString
	var payload string
	err := r.Scan(&e.ID, &e.Source, &e.Kind, &e.ExternalID, &occurred, &ended, &project, &e.ProjectName, &e.Title, &payload)
	e.OccurredAt, e.EndedAt, e.ProjectID, e.Payload = fromMS(occurred), fromNull(ended), strPtr(project), json.RawMessage(payload)
	return e, err
}

func (s *Store) PutEvents(ctx context.Context, events []core.Event) error {
	if len(events) == 0 {
		return nil
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO activity_events
			(id, source, kind, external_id, occurred_at, ended_at, project_id, title, payload, ingested_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (source, external_id) DO UPDATE SET
				occurred_at = excluded.occurred_at, ended_at = excluded.ended_at,
				project_id = COALESCE(excluded.project_id, project_id),
				title = excluded.title, payload = excluded.payload`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range events {
			payload := string(e.Payload)
			if payload == "" {
				payload = "{}"
			}
			if _, err := stmt.ExecContext(ctx, core.NewID(), e.Source, e.Kind, e.ExternalID, ms(e.OccurredAt),
				msPtr(e.EndedAt), emptyToNull(e.ProjectID), e.Title, payload, ms(s.now())); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Events(ctx context.Context, from, to time.Time, projectID *string, limit int) ([]core.Event, error) {
	return collect(ctx, s.db, scanEvent, `SELECT e.id, e.source, e.kind, e.external_id, e.occurred_at, e.ended_at,
		e.project_id, COALESCE(p.name, ''), e.title, e.payload
		FROM activity_events e LEFT JOIN projects p ON p.id = e.project_id
		WHERE e.occurred_at >= ? AND e.occurred_at < ? AND (? IS NULL OR e.project_id = ?)
		ORDER BY e.occurred_at DESC, e.id DESC LIMIT ?`, ms(from), ms(to), projectID, projectID, limit)
}

func (s *Store) AddFeedback(ctx context.Context, f core.Feedback) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO recommendation_feedback (id, action_key, response, created_at) VALUES (?, ?, ?, ?)`,
		core.NewID(), f.ActionKey, f.Response, ms(f.CreatedAt))
	return err
}

func (s *Store) FeedbackSince(ctx context.Context, since time.Time) ([]core.Feedback, error) {
	return collect(ctx, s.db, func(r scanner) (core.Feedback, error) {
		var f core.Feedback
		var at int64
		err := r.Scan(&f.ActionKey, &f.Response, &at)
		f.CreatedAt = fromMS(at)
		return f, err
	}, `SELECT action_key, response, created_at FROM recommendation_feedback WHERE created_at >= ? ORDER BY created_at, id`, ms(since))
}

const repositorySelect = `SELECT id, path, name, root_commit, remote_url, project_id, ignored, has_my_work, snapshot,
	refs_fingerprint, last_activity_at, scanned_at, scan_error, missing_since, created_at FROM repositories`

func scanRepository(r scanner) (core.Repository, error) {
	var x core.Repository
	var project sql.NullString
	var snapshot string
	var last, scanned, missing sql.NullInt64
	var created int64
	err := r.Scan(&x.ID, &x.Path, &x.Name, &x.RootCommit, &x.RemoteURL, &project, &x.Ignored, &x.HasMyWork, &snapshot,
		&x.RefsFingerprint, &last, &scanned, &x.ScanError, &missing, &created)
	if err != nil {
		return x, err
	}
	x.ProjectID, x.LastActivityAt, x.ScannedAt = strPtr(project), fromNull(last), fromNull(scanned)
	x.MissingSince, x.CreatedAt = fromNull(missing), fromMS(created)
	return x, json.Unmarshal([]byte(snapshot), &x.Snapshot)
}

func (s *Store) Repositories(ctx context.Context) ([]core.Repository, error) {
	return collect(ctx, s.db, scanRepository, repositorySelect+` ORDER BY last_activity_at DESC NULLS LAST, path`)
}

func (s *Store) Repository(ctx context.Context, id string) (core.Repository, error) {
	return one(s.db.QueryRowContext(ctx, repositorySelect+` WHERE id = ?`, id), scanRepository)
}

// SaveRepository writes what the scanner knows. It leaves ignored alone on an
// existing row, so a scan in flight cannot undo the user's choice.
func (s *Store) SaveRepository(ctx context.Context, r core.Repository) error {
	snapshot, err := json.Marshal(r.Snapshot)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO repositories
		(id, path, name, root_commit, remote_url, project_id, ignored, has_my_work, snapshot, refs_fingerprint,
		 last_activity_at, scanned_at, scan_error, missing_since, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			path = excluded.path, name = excluded.name, root_commit = excluded.root_commit, remote_url = excluded.remote_url,
			project_id = excluded.project_id, has_my_work = excluded.has_my_work, snapshot = excluded.snapshot,
			refs_fingerprint = excluded.refs_fingerprint, last_activity_at = excluded.last_activity_at,
			scanned_at = excluded.scanned_at, scan_error = excluded.scan_error, missing_since = excluded.missing_since`,
		r.ID, r.Path, r.Name, r.RootCommit, r.RemoteURL, emptyToNull(r.ProjectID), r.Ignored, r.HasMyWork, string(snapshot),
		r.RefsFingerprint, msPtr(r.LastActivityAt), msPtr(r.ScannedAt), r.ScanError, msPtr(r.MissingSince), ms(r.CreatedAt))
	return err
}

func (s *Store) SetRepositoryIgnored(ctx context.Context, id string, ignored bool) error {
	return mustAffect(s.db.ExecContext(ctx, `UPDATE repositories SET ignored = ? WHERE id = ?`, ignored, id))
}

func (s *Store) Settings(ctx context.Context) (core.Settings, error) { return s.settings(ctx, s.db) }

func (s *Store) settings(ctx context.Context, q querier) (core.Settings, error) {
	set := core.DefaultSettings()
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'app'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return set, nil
	}
	if err != nil {
		return set, err
	}
	return set, json.Unmarshal([]byte(raw), &set)
}

func (s *Store) SaveSettings(ctx context.Context, set core.Settings) error {
	raw, err := json.Marshal(set)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('app', ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, string(raw), ms(s.now()))
	return err
}
