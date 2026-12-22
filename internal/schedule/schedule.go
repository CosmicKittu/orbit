// Package schedule runs background jobs. Each job has one goroutine, so a job
// can never overlap itself, and requests made while it runs collapse into one.
package schedule

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

type Job struct {
	Name  string
	Every time.Duration
	Run   func(ctx context.Context) error
}

type Status struct {
	Name      string     `json:"name"`
	Every     string     `json:"every"`
	Running   bool       `json:"running"`
	LastRunAt *time.Time `json:"last_run_at"`
	LastError string     `json:"last_error"`
}

type runner struct {
	job    Job
	wake   chan struct{}
	status Status
}

type Scheduler struct {
	log  *slog.Logger
	mu   sync.Mutex
	jobs []*runner
	wg   sync.WaitGroup
}

func New(log *slog.Logger) *Scheduler { return &Scheduler{log: log} }

// Add registers a job. Call it before Start.
func (s *Scheduler) Add(j Job) {
	s.jobs = append(s.jobs, &runner{job: j, wake: make(chan struct{}, 1), status: Status{Name: j.Name, Every: j.Every.String()}})
}

// Start runs every job once now and then on its interval, until ctx ends.
func (s *Scheduler) Start(ctx context.Context) {
	for _, r := range s.jobs {
		s.wg.Go(func() {
			timer := time.NewTimer(0)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				case <-r.wake:
				}
				s.run(ctx, r)
				timer.Reset(r.job.Every)
			}
		})
	}
}

// Wait blocks until every job has stopped after ctx ended.
func (s *Scheduler) Wait() { s.wg.Wait() }

func (s *Scheduler) run(ctx context.Context, r *runner) {
	s.mu.Lock()
	r.status.Running = true
	s.mu.Unlock()
	err := safely(ctx, r.job.Run)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	r.status.Running, r.status.LastRunAt, r.status.LastError = false, &now, ""
	if err != nil && ctx.Err() == nil {
		r.status.LastError = err.Error()
		s.log.Error("job failed", "job", r.job.Name, "error", err)
	}
}

func safely(ctx context.Context, fn func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return fn(ctx)
}

// Trigger asks a job to run soon.
func (s *Scheduler) Trigger(name string) {
	for _, r := range s.jobs {
		if r.job.Name == name {
			select {
			case r.wake <- struct{}{}:
			default:
			}
		}
	}
}

// TriggerIfOlder asks a job to run when its last run finished before age ago.
func (s *Scheduler) TriggerIfOlder(name string, age time.Duration) {
	for _, st := range s.Statuses() {
		if st.Name == name && !st.Running && st.LastRunAt != nil && time.Since(*st.LastRunAt) > age {
			s.Trigger(name)
		}
	}
}

func (s *Scheduler) Statuses() []Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Status, 0, len(s.jobs))
	for _, r := range s.jobs {
		out = append(out, r.status)
	}
	return out
}
