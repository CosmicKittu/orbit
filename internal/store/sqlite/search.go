package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"
	"unicode"

	"orbit/internal/core"
)

// Words too common to narrow a search. Leaving them out lets a whole question
// be used as a query.
var stopWords = strings.Fields(`a about all am an and any are as at be been before but by can could did do does doing for from had has have how
	i if in into is it its last me my of on or our recently so some than that the their them then there these they this to up was we were what
	when where which who why will with would you your`)

// match turns what someone typed into an FTS5 query. Every word is quoted, so
// no character has a special meaning.
func match(q, join string) string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if !slices.Contains(stopWords, w) && !slices.Contains(out, `"`+w+`"*`) {
			out = append(out, `"`+w+`"*`)
		}
	}
	return strings.Join(out[:min(12, len(out))], join)
}

func (s *Store) Search(ctx context.Context, q core.Query) ([]core.Hit, error) {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	where, args := []string{}, []any{}
	from := `search_docs d`
	order := `d.at DESC`
	join := " "
	if q.Any {
		join = " OR "
	}
	if m := match(q.Text, join); m != "" {
		from = `search_index i JOIN search_docs d ON d.id = i.rowid`
		where, args = append(where, `search_index MATCH ?`), append(args, m)
		// Closest words first, with a nudge towards what is recent.
		order = `bm25(search_index, 3.0, 1.0) - 1.0 / (1 + (unixepoch() * 1000 - d.at) / 2592000000.0)`
	} else if strings.TrimSpace(q.Text) != "" {
		return []core.Hit{}, nil
	}
	if len(q.Kinds) > 0 {
		where = append(where, `d.kind IN (?`+strings.Repeat(",?", len(q.Kinds)-1)+`)`)
		for _, k := range q.Kinds {
			args = append(args, k)
		}
	}
	if q.ProjectID != "" {
		where, args = append(where, `d.project_id = ?`), append(args, q.ProjectID)
	}
	if !q.From.IsZero() {
		where, args = append(where, `d.at >= ?`), append(args, ms(q.From))
	}
	if !q.To.IsZero() {
		where, args = append(where, `d.at < ?`), append(args, ms(q.To))
	}
	sqlText := `SELECT d.kind, d.ref, d.at, d.project_id, COALESCE(p.name, ''), d.title, d.body FROM ` + from + ` LEFT JOIN projects p ON p.id = d.project_id`
	if len(where) > 0 {
		sqlText += ` WHERE ` + strings.Join(where, ` AND `)
	}
	return collect(ctx, s.db, func(r scanner) (core.Hit, error) {
		var h core.Hit
		var at int64
		var project sql.NullString
		err := r.Scan(&h.Kind, &h.Ref, &at, &project, &h.ProjectName, &h.Title, &h.Body)
		h.At, h.ProjectID = fromMS(at), strPtr(project)
		return h, err
	}, sqlText+` ORDER BY `+order+` LIMIT ?`, append(args, q.Limit)...)
}

// State keeps small values that belong to a collector, such as how far it got.
func (s *Store) State(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, "state:"+key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetState(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, "state:"+key, value, ms(s.now()))
	return err
}

// Prune removes old raw activity. Tasks, thoughts, projects and everything
// else written by hand are kept.
func (s *Store) Prune(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM activity_events WHERE occurred_at < ?`, ms(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteActivity forgets everything one source collected.
func (s *Store) DeleteActivity(ctx context.Context, source string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM activity_events WHERE source = ?`, source)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Wipe empties every table and gives the space back.
func (s *Store) Wipe(ctx context.Context) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		names, err := collect(ctx, tx, func(r scanner) (string, error) {
			var n string
			return n, r.Scan(&n)
		}, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'search_index%'
			AND name NOT IN ('schema_migrations', 'deletions') ORDER BY name = 'search_docs'`)
		if err != nil {
			return err
		}
		for _, n := range append(names, "deletions") {
			if _, err := tx.ExecContext(ctx, `DELETE FROM "`+n+`"`); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO search_index(search_index) VALUES ('rebuild')`)
		return err
	})
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM`); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}
