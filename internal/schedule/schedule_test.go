package schedule

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestJobsNeverOverlapAndSurviveFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running, runs atomic.Int32
		s := New(slog.New(slog.DiscardHandler))
		s.Add(Job{Name: "slow", Every: time.Minute, Run: func(context.Context) error {
			if running.Add(1) > 1 {
				t.Error("two runs at once")
			}
			defer running.Add(-1)
			time.Sleep(10 * time.Second)
			if runs.Add(1) == 1 {
				panic("first run fails")
			}
			return nil
		}})
		ctx, stop := context.WithCancel(t.Context())
		s.Start(ctx)
		time.Sleep(11 * time.Second)
		if st := s.Statuses()[0]; st.LastError == "" || st.LastRunAt == nil {
			t.Errorf("the failure should be visible: %+v", st)
		}
		for range 5 { // these collapse into one run, plus one that may queue behind it
			s.Trigger("slow")
		}
		time.Sleep(30 * time.Second)
		if n := runs.Load(); n < 2 || n > 3 {
			t.Errorf("%d runs", n)
		}
		stop()
		s.Wait()
	})
}
