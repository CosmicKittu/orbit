package daemon

import (
	"context"
	"testing"
	"time"

	"orbit/internal/core"
)

type sample struct {
	f  *core.FocusSession
	on bool
}

func (s *sample) Settings(context.Context) (core.Settings, error) {
	return core.Settings{FocusBell: s.on}, nil
}
func (s *sample) CurrentFocus(context.Context) (*core.FocusSession, error) { return s.f, nil }

func TestBellRingsOnce(t *testing.T) {
	start := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	now, rang := start, 0
	s := &sample{on: true}
	b := &bell{store: s, now: func() time.Time { return now }, ring: func(context.Context, string, string) error { rang++; return nil }}
	at := func(minute, want int) {
		t.Helper()
		now = start.Add(time.Duration(minute) * time.Minute)
		for range 3 {
			if err := b.check(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		if rang != want {
			t.Errorf("minute %d: rang %d times, want %d", minute, rang, want)
		}
	}
	at(0, 0) // no session
	s.f = &core.FocusSession{ID: "a", StartedAt: start, PlannedMinutes: 25}
	at(24, 0)
	at(25, 1)
	s.f.PlannedMinutes = 45 // "Keep going for 20 minutes"
	at(30, 1)
	at(45, 2)
	s.f = &core.FocusSession{ID: "b", StartedAt: start, PlannedMinutes: 50}
	at(90, 2) // it slept through the end
	s.f, s.on = &core.FocusSession{ID: "c", StartedAt: start, PlannedMinutes: 91}, false
	at(91, 2)
}
