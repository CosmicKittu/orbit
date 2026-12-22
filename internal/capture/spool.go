package capture

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"orbit/internal/core"
)

// Spool keeps thoughts as small files until the daemon can store them.
type Spool struct{ Dir string }

type spooled struct {
	ID        string    `json:"id"`
	Body      string    `json:"body"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// Write saves a thought durably before returning.
func (s Spool) Write(c core.Capture) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(spooled{c.ID, c.Body, c.Source, c.CreatedAt})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".writing-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.Dir, c.ID+".json"))
}

// Import stores every waiting thought and removes its file only after the
// database has it. A file it cannot read is kept and renamed to .unreadable.
func (s Spool) Import(ctx context.Context, store core.CaptureStore, loc *time.Location) (int, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(s.Dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			return n, err
		}
		var c spooled
		if json.Unmarshal(raw, &c) != nil || c.ID == "" || strings.TrimSpace(c.Body) == "" {
			if err := os.Rename(path, path+".unreadable"); err != nil {
				return n, err
			}
			continue
		}
		_, err = store.AddCapture(ctx, core.Capture{
			ID: c.ID, Body: c.Body, Source: c.Source, CreatedAt: c.CreatedAt,
			Suggestions: Suggest(c.Body, c.CreatedAt.In(loc)),
		})
		if err != nil {
			return n, err
		}
		if err := os.Remove(path); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
