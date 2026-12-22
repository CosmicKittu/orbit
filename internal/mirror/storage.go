package mirror

import (
	"context"
	"database/sql"
	"errors"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Storage outlives the server, which free hosts restart whenever they like.
// Everything it is given is already encrypted.
type Storage interface {
	Save(ctx context.Context, snapshot []byte, at time.Time) error
	Load(ctx context.Context) (snapshot []byte, at time.Time, err error) // nil when there is none
	AddThought(ctx context.Context, id string, sealed []byte) error
	Thoughts(ctx context.Context) (map[string][]byte, error)
	Forget(ctx context.Context, ids []string) error
	Clear(ctx context.Context) error
}

type Postgres struct{ db *sql.DB }

func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	db.SetConnMaxIdleTime(time.Minute) // lets a free database fall asleep
	_, err = db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS orbit_copy (one BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (one), at TIMESTAMPTZ NOT NULL, snapshot BYTEA NOT NULL);
		CREATE TABLE IF NOT EXISTS orbit_thoughts (id TEXT PRIMARY KEY, sealed BYTEA NOT NULL, at TIMESTAMPTZ NOT NULL DEFAULT now())`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Postgres{db}, nil
}

func (p *Postgres) Close() error { return p.db.Close() }

func (p *Postgres) Save(ctx context.Context, snapshot []byte, at time.Time) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO orbit_copy (at, snapshot) VALUES ($1, $2) ON CONFLICT (one) DO UPDATE SET at = excluded.at, snapshot = excluded.snapshot`, at, snapshot)
	return err
}

func (p *Postgres) Load(ctx context.Context) (snapshot []byte, at time.Time, err error) {
	err = p.db.QueryRowContext(ctx, `SELECT snapshot, at FROM orbit_copy`).Scan(&snapshot, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, at, nil
	}
	return
}

func (p *Postgres) AddThought(ctx context.Context, id string, sealed []byte) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO orbit_thoughts (id, sealed) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, sealed)
	return err
}

func (p *Postgres) Thoughts(ctx context.Context) (map[string][]byte, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT id, sealed FROM orbit_thoughts ORDER BY at LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var id string
		var sealed []byte
		if err := rows.Scan(&id, &sealed); err != nil {
			return nil, err
		}
		out[id] = sealed
	}
	return out, rows.Err()
}

func (p *Postgres) Forget(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := p.db.ExecContext(ctx, `DELETE FROM orbit_thoughts WHERE id = $1`, id); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) Clear(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx, `DELETE FROM orbit_copy; DELETE FROM orbit_thoughts`)
	return err
}
