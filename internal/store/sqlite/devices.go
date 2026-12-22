package sqlite

import (
	"context"
	"database/sql"

	"orbit/internal/core"
)

const deviceSelect = `SELECT id, name, kind, created_at, last_seen_at FROM devices`

func scanDevice(r scanner) (core.Device, error) {
	var d core.Device
	var created int64
	var seen sql.NullInt64
	err := r.Scan(&d.ID, &d.Name, &d.Kind, &created, &seen)
	d.CreatedAt, d.LastSeenAt = fromMS(created), fromNull(seen)
	return d, err
}

func (s *Store) Devices(ctx context.Context) ([]core.Device, error) {
	return collect(ctx, s.db, scanDevice, deviceSelect+` ORDER BY created_at`)
}

func (s *Store) AddDevice(ctx context.Context, name, kind, tokenHash string) (core.Device, error) {
	id := core.NewID()
	_, err := s.db.ExecContext(ctx, `INSERT INTO devices (id, name, kind, token_hash, created_at) VALUES (?, ?, ?, ?, ?)`, id, name, kind, tokenHash, ms(s.now()))
	if err != nil {
		return core.Device{}, err
	}
	return one(s.db.QueryRowContext(ctx, deviceSelect+` WHERE id = ?`, id), scanDevice)
}

// DeviceByToken also notes that the device was here.
func (s *Store) DeviceByToken(ctx context.Context, tokenHash string) (core.Device, error) {
	d, err := one(s.db.QueryRowContext(ctx, deviceSelect+` WHERE token_hash = ?`, tokenHash), scanDevice)
	if err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, ms(s.now()), d.ID)
	}
	return d, err
}

func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	return mustAffect(s.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id))
}
