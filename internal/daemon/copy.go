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
	"time"

	"orbit/internal/activitywatch"
	"orbit/internal/ai"
	"orbit/internal/api"
	"orbit/internal/brief"
	"orbit/internal/calendar"
	"orbit/internal/github"
	"orbit/internal/gitwatch"
	"orbit/internal/mirror"
	"orbit/internal/schedule"
	"orbit/internal/secret"
	"orbit/internal/store/sqlite"
	"orbit/internal/webui"
)

// ServeCopy runs the copy on a server. It reads its settings from the
// environment, because that is where hosts keep secrets:
//
//	ORBIT_COPY_KEY       the key that Orbit made on the laptop
//	ORBIT_COPY_PASSWORD  what the user types to sign in
//	DATABASE_URL         a PostgreSQL database that outlives restarts
//	PORT                 where to listen, 8080 when not set
func ServeCopy(ctx context.Context, version string, log *slog.Logger) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("set DATABASE_URL to a PostgreSQL database; without one, thoughts would be lost at every restart")
	}
	starting, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	storage, err := mirror.OpenPostgres(starting, url)
	if err != nil {
		return fmt.Errorf("open the PostgreSQL database: %w", err)
	}
	defer storage.Close()
	dir, err := os.MkdirTemp("", "orbit-copy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s := &mirror.Server{Key: os.Getenv("ORBIT_COPY_KEY"), Password: os.Getenv("ORBIT_COPY_PASSWORD"), Storage: storage, Log: log, Dir: dir,
		Open: func(ctx context.Context, path string, at time.Time, loc *time.Location) (mirror.View, error) {
			return openView(ctx, path, at, loc, version, log)
		}}
	if err := s.Start(starting); err != nil {
		return err
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	l, err := net.Listen("tcp", ":"+port)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(l) }()
	log.Info("the copy is running", "port", port, "version", version)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	grace, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	return server.Shutdown(grace)
}

// openView builds the usual API over a received database, with no jobs, so
// that nothing on the server is watched and nothing outside is asked.
func openView(ctx context.Context, path string, at time.Time, loc *time.Location, version string, log *slog.Logger) (mirror.View, error) {
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		return mirror.View{}, err
	}
	keys := &secret.File{Path: filepath.Join(filepath.Dir(path), "keys.json")} // stays empty
	none := func() string { return "" }
	b := brief.New(store, loc)
	a := &api.API{Store: store, Brief: b, Watcher: gitwatch.New(store, log), Scheduler: schedule.New(log), Log: log, Version: version, StartedAt: time.Now().UTC(),
		Apps: activitywatch.New(store, loc), GitHub: github.New(store, none), Calendar: calendar.New(store, none, loc), AI: ai.New(store, func(string) string { return "" }, loc),
		Keys: keys, Copy: mirror.NewClient(store, none, loc, ""), CopyOf: &at}
	return mirror.View{Handler: a.Handler(webui.Handler()), Add: store.AddCapture, Close: func() { store.Close() }}, nil
}
