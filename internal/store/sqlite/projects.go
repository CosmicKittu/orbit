package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"orbit/internal/core"
)

const projectSelect = `
SELECT p.id, p.name, p.state, p.state_source, p.importance, p.why, p.problem, p.learn, p.outcome,
       p.done_when, p.objective, p.created_at, p.updated_at, p.completed_at,
       (SELECT COUNT(*) FROM milestones m WHERE m.project_id = p.id AND m.completed_at IS NOT NULL),
       (SELECT COUNT(*) FROM milestones m WHERE m.project_id = p.id),
       (SELECT COUNT(*) FROM tasks t WHERE t.project_id = p.id AND t.status = 'open'),
       (SELECT MAX(at) FROM (
           SELECT MAX(last_activity_at) AS at FROM repositories r WHERE r.project_id = p.id AND r.ignored = 0
           UNION ALL SELECT MAX(occurred_at) FROM activity_events e WHERE e.project_id = p.id
           UNION ALL SELECT MAX(completed_at) FROM tasks t WHERE t.project_id = p.id
           UNION ALL SELECT MAX(completed_at) FROM milestones m WHERE m.project_id = p.id)), p.state_changed_at
FROM projects p`

func scanProject(r scanner) (core.Project, error) {
	var p core.Project
	var created, updated int64
	var completed, last, changed sql.NullInt64
	err := r.Scan(&p.ID, &p.Name, &p.State, &p.StateSource, &p.Importance, &p.Why, &p.Problem, &p.Learn, &p.Outcome,
		&p.DoneWhen, &p.Objective, &created, &updated, &completed,
		&p.MilestonesDone, &p.MilestonesTotal, &p.OpenTasks, &last, &changed)
	if err != nil {
		return p, err
	}
	p.CreatedAt, p.UpdatedAt = fromMS(created), fromMS(updated)
	p.CompletedAt, p.LastActivityAt = fromNull(completed), fromNull(last)
	p.StateChangedAt = fromNull(changed)
	p.Progress = core.Progress(p.MilestonesDone, p.MilestonesTotal)
	return p, nil
}

func (s *Store) Projects(ctx context.Context) ([]core.Project, error) {
	return collect(ctx, s.db, scanProject, projectSelect+` ORDER BY 18 DESC NULLS LAST, p.created_at DESC`)
}

func (s *Store) Project(ctx context.Context, id string) (core.Project, error) {
	return one(s.db.QueryRowContext(ctx, projectSelect+` WHERE p.id = ?`, id), scanProject)
}

// activeLimit counts only projects the user made active. Automatic ones give
// up their slot at the next AutoManage, so they never block a decision.
func (s *Store) checkActiveLimit(ctx context.Context, q querier, exceptID string) error {
	set, err := s.settings(ctx, q)
	if err != nil {
		return err
	}
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects
		WHERE state = 'active' AND state_source = 'user' AND id <> ?`, exceptID).Scan(&n); err != nil {
		return err
	}
	if n >= set.ActiveLimit {
		return core.ErrActiveLimit
	}
	return nil
}

func (s *Store) CreateProject(ctx context.Context, p core.Project) (core.Project, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return p, core.InvalidError("A project needs a name.")
	}
	if p.State == "" {
		p.State = core.Active
	}
	if !validState(p.State) {
		return p, core.InvalidError("A project can be active, parked, completed or noticed.")
	}
	if p.StateSource == "" {
		p.StateSource = "user"
	}
	if p.Importance == 0 {
		p.Importance = 2
	}
	if p.Importance < 1 || p.Importance > 3 {
		return p, core.InvalidError("Importance is 1, 2 or 3.")
	}
	p.ID = core.NewID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if p.State == core.Active && p.StateSource == "user" {
			if err := s.checkActiveLimit(ctx, tx, p.ID); err != nil {
				return err
			}
		}
		return s.insertProject(ctx, tx, p)
	})
	if err != nil {
		return p, err
	}
	return s.Project(ctx, p.ID)
}

func (s *Store) insertProject(ctx context.Context, q querier, p core.Project) error {
	now := s.now()
	var completed any
	if p.State == core.Completed {
		completed = ms(now)
	}
	_, err := q.ExecContext(ctx, `INSERT INTO projects
		(id, name, state, state_source, importance, why, problem, learn, outcome, done_when, objective, created_at, updated_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.State, p.StateSource, p.Importance, p.Why, p.Problem, p.Learn, p.Outcome, p.DoneWhen, p.Objective,
		ms(now), ms(now), completed)
	return err
}

func validState(st core.ProjectState) bool {
	return slices.Contains([]core.ProjectState{core.Noticed, core.Active, core.Parked, core.Completed}, st)
}

func (s *Store) UpdateProject(ctx context.Context, id string, patch core.ProjectPatch) (core.Project, error) {
	var c changes
	if err := c.title("name", patch.Name); err != nil {
		return core.Project{}, err
	}
	c.text("why", patch.Why)
	c.text("problem", patch.Problem)
	c.text("learn", patch.Learn)
	c.text("outcome", patch.Outcome)
	c.text("done_when", patch.DoneWhen)
	c.text("objective", patch.Objective)
	if patch.Importance != nil {
		if *patch.Importance < 1 || *patch.Importance > 3 {
			return core.Project{}, core.InvalidError("Importance is 1, 2 or 3.")
		}
		c.set("importance", *patch.Importance)
	}
	if patch.State != nil && !validState(*patch.State) {
		return core.Project{}, core.InvalidError("A project can be active, parked, completed or noticed.")
	}
	if c.empty() && patch.State == nil {
		return s.Project(ctx, id)
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if patch.State != nil {
			var old core.ProjectState
			if err := tx.QueryRowContext(ctx, `SELECT state FROM projects WHERE id = ?`, id).Scan(&old); err == sql.ErrNoRows {
				return core.ErrNotFound
			} else if err != nil {
				return err
			}
			if *patch.State == core.Active {
				if err := s.checkActiveLimit(ctx, tx, id); err != nil {
					return err
				}
			}
			if *patch.State != old {
				c.set("state", *patch.State)
				if *patch.State == core.Completed {
					c.set("completed_at", ms(s.now()))
				} else {
					c.set("completed_at", nil)
				}
			}
		}
		if err := s.claim(ctx, tx, id); err != nil {
			return err
		}
		c.set("updated_at", ms(s.now()))
		return c.exec(ctx, tx, "projects", id)
	})
	if err != nil {
		return core.Project{}, err
	}
	return s.Project(ctx, id)
}

// claim records that the user has taken charge of a project. A noticed or
// automatic project stays active if there is room and is parked if there is
// not, because attention from the user is a reason to keep it in view.
func (s *Store) claim(ctx context.Context, q querier, id string) error {
	var state core.ProjectState
	var source string
	err := q.QueryRowContext(ctx, `SELECT state, state_source FROM projects WHERE id = ?`, id).Scan(&state, &source)
	if err == sql.ErrNoRows {
		return core.ErrNotFound
	}
	if err != nil || source == "user" {
		return err
	}
	if state == core.Active || state == core.Noticed {
		switch err := s.checkActiveLimit(ctx, q, id); err {
		case nil:
			state = core.Active
		case core.ErrActiveLimit:
			state = core.Parked
		default:
			return err
		}
	}
	_, err = q.ExecContext(ctx, `UPDATE projects SET state_source = 'user', state = ? WHERE id = ?`, state, id)
	return err
}

func (s *Store) DeleteProject(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE repositories SET ignored = 1 WHERE project_id = ?`, id); err != nil {
			return err
		}
		return mustAffect(tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id))
	})
}

func (s *Store) AutoManage(ctx context.Context, since time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		set, err := s.settings(ctx, tx)
		if err != nil {
			return err
		}
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE state = 'active' AND state_source = 'user'`).Scan(&taken); err != nil {
			return err
		}
		free := max(0, set.ActiveLimit-taken)
		projects, err := collect(ctx, tx, scanProject, projectSelect+`
			WHERE p.state_source = 'auto' AND p.state IN ('active','noticed')
			ORDER BY 18 DESC NULLS LAST, p.id`)
		if err != nil {
			return err
		}
		for _, p := range projects {
			want := core.Noticed
			if free > 0 && p.LastActivityAt != nil && p.LastActivityAt.After(since) {
				want = core.Active
				free--
			}
			if want == p.State {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE projects SET state = ?, updated_at = ? WHERE id = ?`, want, ms(s.now()), p.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

const milestoneSelect = `SELECT id, project_id, title, position, completed_at, created_at, updated_at FROM milestones`

func scanMilestone(r scanner) (core.Milestone, error) {
	var m core.Milestone
	var created, updated int64
	var completed sql.NullInt64
	err := r.Scan(&m.ID, &m.ProjectID, &m.Title, &m.Position, &completed, &created, &updated)
	m.CompletedAt, m.CreatedAt, m.UpdatedAt = fromNull(completed), fromMS(created), fromMS(updated)
	return m, err
}

func (s *Store) Milestones(ctx context.Context, projectID string) ([]core.Milestone, error) {
	return collect(ctx, s.db, scanMilestone, milestoneSelect+` WHERE project_id = ? ORDER BY position, id`, projectID)
}

func (s *Store) AllMilestones(ctx context.Context) ([]core.Milestone, error) {
	return collect(ctx, s.db, scanMilestone, milestoneSelect+` ORDER BY project_id, position, id`)
}

func (s *Store) AddMilestone(ctx context.Context, projectID, title string) (core.Milestone, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return core.Milestone{}, core.InvalidError("A milestone needs a title.")
	}
	id := core.NewID()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := s.claim(ctx, tx, projectID); err != nil {
			return err
		}
		now := ms(s.now())
		_, err := tx.ExecContext(ctx, `INSERT INTO milestones (id, project_id, title, position, created_at, updated_at)
			VALUES (?, ?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM milestones WHERE project_id = ?), ?, ?)`,
			id, projectID, title, projectID, now, now)
		return err
	})
	if err != nil {
		return core.Milestone{}, err
	}
	return one(s.db.QueryRowContext(ctx, milestoneSelect+` WHERE id = ?`, id), scanMilestone)
}

func (s *Store) UpdateMilestone(ctx context.Context, id string, patch core.MilestonePatch) (core.Milestone, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		m, err := one(tx.QueryRowContext(ctx, milestoneSelect+` WHERE id = ?`, id), scanMilestone)
		if err != nil {
			return err
		}
		var c changes
		if err := c.title("title", patch.Title); err != nil {
			return err
		}
		if patch.Completed != nil && *patch.Completed != (m.CompletedAt != nil) {
			if *patch.Completed {
				c.set("completed_at", ms(s.now()))
			} else {
				c.set("completed_at", nil)
			}
		}
		if patch.Position != nil {
			if err := moveMilestone(ctx, tx, m, *patch.Position); err != nil {
				return err
			}
		}
		c.set("updated_at", ms(s.now()))
		return c.exec(ctx, tx, "milestones", id)
	})
	if err != nil {
		return core.Milestone{}, err
	}
	return one(s.db.QueryRowContext(ctx, milestoneSelect+` WHERE id = ?`, id), scanMilestone)
}

// moveMilestone puts m at a 1-based place and renumbers its project.
func moveMilestone(ctx context.Context, tx *sql.Tx, m core.Milestone, place int) error {
	all, err := collect(ctx, tx, scanMilestone, milestoneSelect+` WHERE project_id = ? AND id <> ? ORDER BY position, id`, m.ProjectID, m.ID)
	if err != nil {
		return err
	}
	at := min(max(place-1, 0), len(all))
	all = slices.Insert(all, at, m)
	for i, x := range all {
		if _, err := tx.ExecContext(ctx, `UPDATE milestones SET position = ? WHERE id = ?`, i+1, x.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteMilestone(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM milestones WHERE id = ?`, id))
}
