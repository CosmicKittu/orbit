// Package source holds what every integration has in common: its health.
package source

import (
	"sync"
	"time"
)

// Health is what the Integrations page shows about one source.
type Health struct {
	Enabled    bool       `json:"enabled"`
	OK         bool       `json:"ok"`
	Message    string     `json:"message"`
	LastSyncAt *time.Time `json:"last_sync_at"`
}

// Tracker remembers the latest health and when it was last good.
type Tracker struct {
	mu sync.Mutex
	h  Health
}

func (t *Tracker) Status() Health {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.h
}

func (t *Tracker) set(h Health) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if h.LastSyncAt == nil {
		h.LastSyncAt = t.h.LastSyncAt
	}
	t.h = h
}

func (t *Tracker) Off(message string)     { t.set(Health{Message: message}) }
func (t *Tracker) Problem(message string) { t.set(Health{Enabled: true, Message: message}) }
func (t *Tracker) Good(at time.Time, message string) {
	at = at.UTC()
	t.set(Health{Enabled: true, OK: true, Message: message, LastSyncAt: &at})
}
