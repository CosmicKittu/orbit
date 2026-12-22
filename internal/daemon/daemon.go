// Package daemon wires Orbit together and runs it until it is told to stop.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"orbit/internal/activitywatch"
	"orbit/internal/ai"
	"orbit/internal/api"
	"orbit/internal/brief"
	"orbit/internal/calendar"
	"orbit/internal/capture"
	"orbit/internal/config"
	"orbit/internal/github"
	"orbit/internal/gitwatch"
	"orbit/internal/mirror"
	"orbit/internal/schedule"
	"orbit/internal/secret"
	"orbit/internal/store/sqlite"
	"orbit/internal/webui"
)

const (
	scanEvery   = 5 * time.Minute
	spoolEvery  = time.Minute
	backupEvery = 6 * time.Hour // makes at most one file a day
	keepBackups = 7

	practiceEvery = 2 * time.Hour
	appsEvery     = 5 * time.Minute
	githubEvery   = 15 * time.Minute
	pruneEvery    = 12 * time.Hour
	calendarEvery = 30 * time.Minute
	journalEvery  = time.Hour
	bellEvery     = 20 * time.Second
	copyEvery     = 15 * time.Minute
	sortEvery     = 15 * time.Minute
)

// Run serves until ctx ends, then finishes open requests and jobs.
func Run(ctx context.Context, cfg config.Config, version string, log *slog.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	unlock, err := lock(filepath.Join(cfg.DataDir, "orbit.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	store, err := sqlite.Open(ctx, cfg.Database())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer store.Close()

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}

	watcher := gitwatch.New(store, log)
	spool := capture.Spool{Dir: cfg.Spool()}
	sched := schedule.New(log)
	sched.Add(schedule.Job{Name: api.ScanJob, Every: scanEvery, Run: func(ctx context.Context) error { return watcher.Scan(ctx, false) }})
	sched.Add(schedule.Job{Name: "import captures", Every: spoolEvery, Run: func(ctx context.Context) error {
		n, err := spool.Import(ctx, store, time.Local)
		if n > 0 {
			log.Info("imported waiting thoughts", "count", n)
		}
		return err
	}})
	sched.Add(schedule.Job{Name: "backup", Every: backupEvery, Run: func(ctx context.Context) error {
		return backup(ctx, store, cfg.Backups(), time.Now())
	}})

	briefing := brief.New(store, time.Local)
	sched.Add(schedule.Job{Name: api.PracticeJob, Every: practiceEvery, Run: briefing.Practice.Sync})

	apps := activitywatch.New(store, time.Local)
	apps.URL = strings.TrimSuffix(cfg.ActivityWatch, "/")
	sched.Add(schedule.Job{Name: api.AppsJob, Every: appsEvery, Run: apps.Sync})
	keys := &secret.File{Path: cfg.Secrets()}
	gh := github.New(store, func() string { return keys.Get("github") })
	briefing.GitHub = gh
	sched.Add(schedule.Job{Name: api.GitHubJob, Every: githubEvery, Run: gh.Sync})
	sched.Add(schedule.Job{Name: "forget old activity", Every: pruneEvery, Run: func(ctx context.Context) error {
		set, err := store.Settings(ctx)
		if err != nil || set.KeepDays == 0 {
			return err
		}
		_, err = store.Prune(ctx, time.Now().AddDate(0, 0, -set.KeepDays))
		return err
	}})

	ring := &bell{store: store, now: time.Now, ring: notifySend}
	sched.Add(schedule.Job{Name: "end of focus", Every: bellEvery, Run: ring.check})

	cal := calendar.New(store, func() string { return keys.Get("calendar") }, time.Local)
	sched.Add(schedule.Job{Name: api.CalendarJob, Every: calendarEvery, Run: cal.Sync})
	sched.Add(schedule.Job{Name: api.JournalJob, Every: journalEvery, Run: briefing.WriteJournal})

	assistant := ai.New(store, keys.Get, time.Local)
	if cfg.TestAI != "" {
		for i := range assistant.Providers {
			assistant.Providers[i].URL = cfg.TestAI
		}
	}
	mine := mirror.NewClient(store, func() string { return keys.Get("copy") }, time.Local, cfg.DataDir)
	sched.Add(schedule.Job{Name: "send the copy", Every: copyEvery, Run: mine.Sync})
	a := &api.API{Copy: mine, Calendar: cal, AI: assistant, Apps: apps, GitHub: gh, Keys: keys, RemoveBackups: func() error { return removeBackups(cfg) },
		Store: store, Brief: briefing, Watcher: watcher, Scheduler: sched, Log: log,
		Version: version, StartedAt: time.Now().UTC(), Database: cfg.Database()}
	sched.Add(schedule.Job{Name: api.SortJob, Every: sortEvery, Run: a.SortWaiting})
	a.Phone = &api.PhoneServer{Port: cfg.PhonePort, CertFile: filepath.Join(cfg.DataDir, "phone-sync.pem"), Handler: a.DeviceHandler()}
	defer a.Phone.Set(false)
	if set, err := store.Settings(ctx); err != nil {
		return err
	} else if set.PhoneSync {
		if err := a.Phone.Set(true); err != nil {
			log.Warn("phone sync is off", "error", err)
		}
	}
	server := &http.Server{
		Handler:           a.Handler(webui.Handler()),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	jobs, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	sched.Start(jobs)
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	log.Info("orbit is running", "url", cfg.URL(), "version", version, "data", cfg.DataDir)

	select {
	case err := <-failed:
		stopJobs()
		sched.Wait()
		return err
	case <-ctx.Done():
	}
	log.Info("stopping")
	stopJobs()
	grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = server.Shutdown(grace)
	sched.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		return nil // a slow client is not a reason to report failure
	}
	return err
}

// lock makes sure two daemons never use one data folder.
func lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("Orbit is already running with this data folder")
	}
	return func() { f.Close() }, nil
}

// removeBackups deletes every copy of the database that Orbit made, and
// thoughts that are still waiting to be imported.
func removeBackups(cfg config.Config) error {
	os.Remove(filepath.Join(cfg.DataDir, "phone-sync.pem"))
	old, err := filepath.Glob(cfg.Database() + ".before-v*")
	if err != nil {
		return err
	}
	for _, p := range old {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return errors.Join(os.RemoveAll(cfg.Backups()), os.RemoveAll(cfg.Spool()))
}

// backup keeps one copy per day for the last week.
func backup(ctx context.Context, store *sqlite.Store, dir string, now time.Time) error {
	path := filepath.Join(dir, "orbit-"+now.Format(time.DateOnly)+".db")
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	tmp := path + ".partial"
	os.Remove(tmp) // left by an interrupted run; VACUUM INTO needs a new file
	if err := store.Backup(ctx, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "orbit-") && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for _, name := range names[:max(0, len(names)-keepBackups)] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
