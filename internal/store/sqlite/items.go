package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"orbit/internal/core"
)

// ---- tasks

const taskSelect = `SELECT t.id, t.project_id, COALESCE(p.name, ''), t.title, t.notes, t.status, t.starting_step,
	t.estimate_minutes, t.due_on, t.completed_at, t.created_at, t.updated_at
	FROM tasks t LEFT JOIN projects p ON p.id = t.project_id`

func scanTask(r scanner) (core.Task, error) {
	var t core.Task
	var project, due sql.NullString
	var estimate, completed sql.NullInt64
	var created, updated int64
	err := r.Scan(&t.ID, &project, &t.ProjectName, &t.Title, &t.Notes, &t.Status, &t.StartingStep,
		&estimate, &due, &completed, &created, &updated)
	t.ProjectID, t.DueOn, t.EstimateMinutes = strPtr(project), strPtr(due), intPtr(estimate)
	t.CompletedAt, t.CreatedAt, t.UpdatedAt = fromNull(completed), fromMS(created), fromMS(updated)
	return t, err
}

func (s *Store) Tasks(ctx context.Context, status, projectID string) ([]core.Task, error) {
	return collect(ctx, s.db, scanTask, taskSelect+`
		WHERE (? = '' OR t.status = ?) AND (? = '' OR t.project_id = ?)
		ORDER BY t.status <> 'open', t.completed_at DESC, t.due_on NULLS LAST, t.created_at DESC`,
		status, status, projectID, projectID)
}

func (s *Store) Task(ctx context.Context, id string) (core.Task, error) {
	return one(s.db.QueryRowContext(ctx, taskSelect+` WHERE t.id = ?`, id), scanTask)
}

func (s *Store) CreateTask(ctx context.Context, t core.Task) (core.Task, error) {
	t.ID = core.NewID()
	err := s.tx(ctx, func(tx *sql.Tx) error { return s.insertTask(ctx, tx, t) })
	if err != nil {
		return t, err
	}
	return s.Task(ctx, t.ID)
}

func (s *Store) insertTask(ctx context.Context, q querier, t core.Task) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return core.InvalidError("A task needs a title.")
	}
	if t.EstimateMinutes != nil && *t.EstimateMinutes <= 0 {
		t.EstimateMinutes = nil
	}
	if err := checkDate(t.DueOn); err != nil {
		return err
	}
	if err := s.checkProject(ctx, q, t.ProjectID); err != nil {
		return err
	}
	if t.ProjectID != nil && *t.ProjectID != "" {
		if err := s.claim(ctx, q, *t.ProjectID); err != nil {
			return err
		}
	}
	now := ms(s.now())
	_, err := q.ExecContext(ctx, `INSERT INTO tasks
		(id, project_id, title, notes, starting_step, estimate_minutes, due_on, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, emptyToNull(t.ProjectID), t.Title, strings.TrimSpace(t.Notes), strings.TrimSpace(t.StartingStep),
		t.EstimateMinutes, emptyToNull(t.DueOn), now, now)
	return err
}

func (s *Store) UpdateTask(ctx context.Context, id string, patch core.TaskPatch) (core.Task, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		old, err := one(tx.QueryRowContext(ctx, taskSelect+` WHERE t.id = ?`, id), scanTask)
		if err != nil {
			return err
		}
		var c changes
		if err := c.title("title", patch.Title); err != nil {
			return err
		}
		c.text("notes", patch.Notes)
		c.text("starting_step", patch.StartingStep)
		if patch.EstimateMinutes != nil {
			if *patch.EstimateMinutes > 0 {
				c.set("estimate_minutes", *patch.EstimateMinutes)
			} else {
				c.set("estimate_minutes", nil)
			}
		}
		if patch.DueOn != nil {
			if err := checkDate(patch.DueOn); err != nil {
				return err
			}
			c.set("due_on", emptyToNull(patch.DueOn))
		}
		if patch.ProjectID != nil {
			if err := s.checkProject(ctx, tx, patch.ProjectID); err != nil {
				return err
			}
			c.set("project_id", emptyToNull(patch.ProjectID))
		}
		if patch.Status != nil && *patch.Status != old.Status {
			if !slices.Contains([]string{"open", "done", "dropped"}, *patch.Status) {
				return core.InvalidError("A task can be open, done or dropped.")
			}
			c.set("status", *patch.Status)
			if *patch.Status == "done" {
				c.set("completed_at", ms(s.now()))
			} else {
				c.set("completed_at", nil)
			}
		}
		c.set("updated_at", ms(s.now()))
		return c.exec(ctx, tx, "tasks", id)
	})
	if err != nil {
		return core.Task{}, err
	}
	return s.Task(ctx, id)
}

func (s *Store) DeleteTask(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id))
}

// ---- ideas

const ideaSelect = `SELECT i.id, i.title, i.notes, i.kind, i.project_id, COALESCE(p.name, ''), i.created_at, i.updated_at
	FROM ideas i LEFT JOIN projects p ON p.id = i.project_id`

func scanIdea(r scanner) (core.Idea, error) {
	var i core.Idea
	var project sql.NullString
	var created, updated int64
	err := r.Scan(&i.ID, &i.Title, &i.Notes, &i.Kind, &project, &i.ProjectName, &created, &updated)
	i.ProjectID, i.CreatedAt, i.UpdatedAt = strPtr(project), fromMS(created), fromMS(updated)
	return i, err
}

func (s *Store) Ideas(ctx context.Context) ([]core.Idea, error) {
	return collect(ctx, s.db, scanIdea, ideaSelect+` ORDER BY i.created_at DESC`)
}

func (s *Store) CreateIdea(ctx context.Context, i core.Idea) (core.Idea, error) {
	i.ID = core.NewID()
	if err := s.insertIdea(ctx, s.db, i); err != nil {
		return i, err
	}
	return one(s.db.QueryRowContext(ctx, ideaSelect+` WHERE i.id = ?`, i.ID), scanIdea)
}

func validIdeaKind(k string) bool { return k == "idea" || k == "learning" || k == "goal" }

func (s *Store) insertIdea(ctx context.Context, q querier, i core.Idea) error {
	i.Title = strings.TrimSpace(i.Title)
	if i.Title == "" {
		return core.InvalidError("An idea needs a title.")
	}
	if i.Kind == "" {
		i.Kind = "idea"
	}
	if !validIdeaKind(i.Kind) {
		return core.InvalidError("The kind must be idea, learning or goal.")
	}
	if err := s.checkProject(ctx, q, i.ProjectID); err != nil {
		return err
	}
	now := ms(s.now())
	_, err := q.ExecContext(ctx, `INSERT INTO ideas (id, title, notes, kind, project_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, i.ID, i.Title, strings.TrimSpace(i.Notes), i.Kind, emptyToNull(i.ProjectID), now, now)
	return err
}

func (s *Store) UpdateIdea(ctx context.Context, id string, patch core.IdeaPatch) (core.Idea, error) {
	var c changes
	if err := c.title("title", patch.Title); err != nil {
		return core.Idea{}, err
	}
	c.text("notes", patch.Notes)
	if patch.Kind != nil {
		if !validIdeaKind(*patch.Kind) {
			return core.Idea{}, core.InvalidError("The kind must be idea, learning or goal.")
		}
		c.set("kind", *patch.Kind)
	}
	if patch.ProjectID != nil {
		if err := s.checkProject(ctx, s.db, patch.ProjectID); err != nil {
			return core.Idea{}, err
		}
		c.set("project_id", emptyToNull(patch.ProjectID))
	}
	c.set("updated_at", ms(s.now()))
	if err := c.exec(ctx, s.db, "ideas", id); err != nil {
		return core.Idea{}, err
	}
	return one(s.db.QueryRowContext(ctx, ideaSelect+` WHERE i.id = ?`, id), scanIdea)
}

func (s *Store) DeleteIdea(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM ideas WHERE id = ?`, id))
}

// ---- captures

const suggestionSelect = `SELECT id, capture_id, kind, title, due_on, method, status, result_type, result_id, created_at, resolved_at FROM suggestions`

func scanSuggestion(r scanner) (core.Suggestion, error) {
	var g core.Suggestion
	var due, rtype, rid sql.NullString
	var created int64
	var resolved sql.NullInt64
	err := r.Scan(&g.ID, &g.CaptureID, &g.Kind, &g.Title, &due, &g.Method, &g.Status, &rtype, &rid, &created, &resolved)
	g.DueOn, g.ResultType, g.ResultID = strPtr(due), strPtr(rtype), strPtr(rid)
	g.CreatedAt, g.ResolvedAt = fromMS(created), fromNull(resolved)
	return g, err
}

func scanCapture(r scanner) (core.Capture, error) {
	var c core.Capture
	var created int64
	err := r.Scan(&c.ID, &c.Body, &c.Source, &created)
	c.CreatedAt = fromMS(created)
	return c, err
}

func (s *Store) AddCapture(ctx context.Context, c core.Capture) (core.Capture, error) {
	if strings.TrimSpace(c.Body) == "" {
		return c, core.InvalidError("There is nothing to save yet.")
	}
	if c.ID == "" {
		c.ID = core.NewID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = s.now()
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO captures (id, body, source, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (id) DO NOTHING`, c.ID, c.Body, c.Source, ms(c.CreatedAt))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err // already stored by an earlier attempt
		}
		for i, g := range c.Suggestions {
			_, err := tx.ExecContext(ctx, `INSERT INTO suggestions (id, capture_id, position, kind, title, due_on, method, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, core.NewID(), c.ID, i, g.Kind, g.Title, emptyToNull(g.DueOn), g.Method, ms(s.now()))
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return c, err
	}
	return s.capture(ctx, c.ID)
}

func (s *Store) capture(ctx context.Context, id string) (core.Capture, error) {
	c, err := one(s.db.QueryRowContext(ctx, `SELECT id, body, source, created_at FROM captures WHERE id = ?`, id), scanCapture)
	if err != nil {
		return c, err
	}
	c.Suggestions, err = collect(ctx, s.db, scanSuggestion, suggestionSelect+` WHERE capture_id = ? ORDER BY position`, id)
	return c, err
}

func (s *Store) Captures(ctx context.Context, pendingOnly bool, limit int) ([]core.Capture, error) {
	list, err := collect(ctx, s.db, scanCapture, `SELECT id, body, source, created_at FROM captures c
		WHERE NOT ? OR EXISTS (SELECT 1 FROM suggestions g WHERE g.capture_id = c.id AND g.status = 'pending')
		ORDER BY created_at DESC, id DESC LIMIT ?`, pendingOnly, limit)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Suggestions, err = collect(ctx, s.db, scanSuggestion, suggestionSelect+` WHERE capture_id = ? ORDER BY position`, list[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (s *Store) PendingSuggestions(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suggestions WHERE status = 'pending'`).Scan(&n)
	return n, err
}

func (s *Store) DeleteCapture(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM captures WHERE id = ?`, id))
}

// AcceptSuggestion is the only path from a guess to a confirmed item.
func (s *Store) AcceptSuggestion(ctx context.Context, id string, o core.AcceptOverrides) (core.Suggestion, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		g, err := one(tx.QueryRowContext(ctx, suggestionSelect+` WHERE id = ?`, id), scanSuggestion)
		if err != nil {
			return err
		}
		if g.Status == "accepted" {
			return nil // a repeated click must not create a second item
		}
		if o.Kind != nil {
			g.Kind = *o.Kind
		}
		if o.Title != nil {
			g.Title = *o.Title
		}
		if o.DueOn != nil {
			g.DueOn = o.DueOn
		}
		if !slices.Contains(core.SuggestionKinds, g.Kind) {
			return core.InvalidError("That kind isn't one Orbit knows.")
		}
		resultType, resultID := "", core.NewID()
		switch g.Kind {
		case "task", "reminder":
			resultType = "task"
			err = s.insertTask(ctx, tx, core.Task{ID: resultID, Title: g.Title, DueOn: g.DueOn, ProjectID: o.ProjectID})
		case "project":
			// New projects start parked: an idea should not push out current work.
			resultType = "project"
			if strings.TrimSpace(g.Title) == "" {
				return core.InvalidError("A project needs a name.")
			}
			err = s.insertProject(ctx, tx, core.Project{ID: resultID, Name: strings.TrimSpace(g.Title), State: core.Parked, StateSource: "user", Importance: 2})
		default:
			resultType = "idea"
			err = s.insertIdea(ctx, tx, core.Idea{ID: resultID, Title: g.Title, Kind: g.Kind, ProjectID: o.ProjectID})
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE suggestions SET status = 'accepted', kind = ?, title = ?, due_on = ?,
			result_type = ?, result_id = ?, resolved_at = ? WHERE id = ?`,
			g.Kind, g.Title, emptyToNull(g.DueOn), resultType, resultID, ms(s.now()), id)
		return err
	})
	if err != nil {
		return core.Suggestion{}, err
	}
	return one(s.db.QueryRowContext(ctx, suggestionSelect+` WHERE id = ?`, id), scanSuggestion)
}

func (s *Store) DismissSuggestion(ctx context.Context, id string) (core.Suggestion, error) {
	_, err := s.db.ExecContext(ctx, `UPDATE suggestions SET status = 'dismissed', resolved_at = ?
		WHERE id = ? AND status = 'pending'`, ms(s.now()), id)
	if err != nil {
		return core.Suggestion{}, err
	}
	return one(s.db.QueryRowContext(ctx, suggestionSelect+` WHERE id = ?`, id), scanSuggestion)
}
