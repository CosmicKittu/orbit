package daemon

import (
	"context"
	"os/exec"
	"time"

	"orbit/internal/core"
)

// bell tells the user once when a focus session's time is up, since the tab
// with the timer is rarely the one they look at. It never repeats itself.
type bell struct {
	store interface {
		Settings(context.Context) (core.Settings, error)
		CurrentFocus(context.Context) (*core.FocusSession, error)
	}
	now  func() time.Time
	ring func(ctx context.Context, title, body string) error
	rung string // the session and length it last rang for
}

func (b *bell) check(ctx context.Context) error {
	f, err := b.store.CurrentFocus(ctx)
	if err != nil || f == nil {
		return err
	}
	end := f.StartedAt.Add(time.Duration(f.PlannedMinutes) * time.Minute)
	key := f.ID + end.String() // a longer session rings again at its new end
	late := b.now().Sub(end)
	if late < 0 || key == b.rung {
		return nil
	}
	b.rung = key
	if late > 5*time.Minute { // the laptop slept, so it is no news
		return nil
	}
	set, err := b.store.Settings(ctx)
	if err != nil || !set.FocusBell {
		return err
	}
	return b.ring(ctx, "Time's up: "+f.Title, "Finished, or a bit longer? Both are fine.")
}

// notifySend uses the desktop's own notifications. Without them, the timer on
// the page still says that the time is up.
func notifySend(ctx context.Context, title, body string) error {
	path, err := exec.LookPath("notify-send")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, "--app-name=Orbit", "--icon=orbit", "--", title, body).Run()
}
