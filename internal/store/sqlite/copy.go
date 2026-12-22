package sqlite

import "context"

// CopyForServer writes a copy without what a server has no use for: tokens
// of paired devices, what was sent to AI, and where folders are.
func (s *Store) CopyForServer(ctx context.Context, path string) error {
	if err := s.Backup(ctx, path); err != nil {
		return err
	}
	c, err := Open(ctx, path)
	if err != nil {
		return err
	}
	for _, q := range []string{
		`DELETE FROM devices`, `DELETE FROM ai_requests`,
		`UPDATE repositories SET path = id`,
		`UPDATE settings SET value = json_set(value, '$.ai', json('false'), '$.phone_sync', json('false'), '$.git_emails', json('[]'), '$.scan_roots', json('[]')) WHERE key = 'app'`,
		`PRAGMA wal_checkpoint(TRUNCATE)`, `PRAGMA journal_mode = DELETE`,
		`VACUUM`, // so that nothing deleted stays in the file
	} {
		if _, err := c.db.ExecContext(ctx, q); err != nil {
			c.Close()
			return err
		}
	}
	return c.Close()
}
