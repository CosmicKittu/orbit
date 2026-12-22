package gitwatch

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orbit/internal/core"
)

const (
	maxDepth      = 4
	discoverEvery = 6 * time.Hour
	quietEvery    = time.Hour      // how often to look at a quiet repository
	busyWithin    = 72 * time.Hour // activity this recent makes a repository busy
)

// Store is the part of core.Store the watcher uses.
type Store interface {
	core.RepositoryStore
	core.SettingsStore
	PutEvents(ctx context.Context, events []core.Event) error
	CreateProject(ctx context.Context, p core.Project) (core.Project, error)
	AutoManage(ctx context.Context, since time.Time) error
}

type Status struct {
	Enabled      bool       `json:"enabled"`
	OK           bool       `json:"ok"`
	Message      string     `json:"message"`
	LastScanAt   *time.Time `json:"last_scan_at"`
	Repositories int        `json:"repositories"`
	Failing      int        `json:"failing"`
}

type Watcher struct {
	store Store
	log   *slog.Logger
	now   func() time.Time

	scanning sync.Mutex // one scan at a time

	mu           sync.Mutex
	status       Status
	discoveredAt time.Time
	rootsKey     string
}

func New(store Store, log *slog.Logger) *Watcher {
	return &Watcher{store: store, log: log, now: time.Now}
}

func (w *Watcher) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

// Scan brings Orbit up to date with the repositories on disk. Unless full is
// set, quiet repositories are only read once an hour.
func (w *Watcher) Scan(ctx context.Context, full bool) error {
	w.scanning.Lock()
	defer w.scanning.Unlock()

	set, err := w.store.Settings(ctx)
	if err != nil {
		return err
	}
	if !set.RootsConfigured {
		if home, err := os.UserHomeDir(); err == nil {
			set.ScanRoots = DefaultRoots(home)
		}
		if len(set.ScanRoots) > 0 {
			set.RootsConfigured = true
			if err := w.store.SaveSettings(ctx, set); err != nil {
				return err
			}
		}
	}
	if !set.GitTracking {
		w.setStatus(Status{OK: true, Message: "Git tracking is off."})
		return nil
	}
	if set.Paused(w.now()) {
		w.setStatus(Status{OK: true, Message: "Tracking is paused."})
		return nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		w.setStatus(Status{Enabled: true, Message: "The git command isn't installed."})
		return nil
	}
	if len(set.ScanRoots) == 0 {
		w.setStatus(Status{Enabled: true, Message: "Add the folder that holds your projects in Settings."})
		return nil
	}

	now := w.now()
	rootsKey := strings.Join(set.ScanRoots, "\n")
	var rootProblem error
	if full || now.Sub(w.discoveredAt) >= discoverEvery || rootsKey != w.rootsKey {
		rootProblem, err = w.discover(ctx, set)
		if err != nil {
			return err
		}
		w.discoveredAt, w.rootsKey = now, rootsKey
	}

	repos, err := w.store.Repositories(ctx)
	if err != nil {
		return err
	}
	byRoot := map[string]string{} // root commit -> project
	for _, r := range repos {
		if r.RootCommit != "" && r.ProjectID != nil {
			byRoot[r.RootCommit] = *r.ProjectID
		}
	}
	watched, failing := 0, 0
	for _, r := range repos {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if r.Ignored || !underAny(r.Path, set.ScanRoots) {
			continue
		}
		busy := r.LastActivityAt != nil && now.Sub(*r.LastActivityAt) < busyWithin
		if !full && !busy && r.ScannedAt != nil && now.Sub(*r.ScannedAt) < quietEvery {
			if r.MissingSince == nil {
				watched++
			}
			if r.ScanError != "" {
				failing++
			}
			continue
		}
		if err := w.scanOne(ctx, &r, set, byRoot); err != nil {
			return err
		}
		if r.MissingSince == nil {
			watched++
		}
		if r.ScanError != "" {
			failing++
		}
	}
	if err := w.store.AutoManage(ctx, now.AddDate(0, 0, -set.QuietAfterDays)); err != nil {
		return err
	}
	st := Status{Enabled: true, OK: true, LastScanAt: &now, Repositories: watched, Failing: failing}
	switch {
	case rootProblem != nil:
		st.OK, st.Message = false, "A project folder can't be read: "+rootProblem.Error()
	case failing > 0:
		st.OK, st.Message = false, "Some repositories couldn't be read."
	case watched == 0:
		st.Message = "No Git repositories found in your project folders yet."
	case len(set.GitEmails) == 0 && globalEmail(ctx) == "":
		st.Message = "Git has no user.email set, so Orbit can't tell which commits are yours."
	}
	w.setStatus(st)
	return nil
}

func (w *Watcher) setStatus(s Status) {
	w.mu.Lock()
	w.status = s
	w.mu.Unlock()
}

func globalEmail(ctx context.Context) string {
	out, _ := git(ctx, "/", "config", "--global", "--get", "user.email")
	return strings.TrimSpace(out)
}

// discover records new repositories and follows ones that were moved. The
// first result is a problem with a root folder, the second a real failure.
func (w *Watcher) discover(ctx context.Context, set core.Settings) (rootProblem, err error) {
	paths, rootProblem := Discover(ctx, set.ScanRoots, maxDepth)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	known, err := w.store.Repositories(ctx)
	if err != nil {
		return nil, err
	}
	byPath := map[string]bool{}
	for _, r := range known {
		byPath[r.Path] = true
	}
	for _, path := range paths {
		if byPath[path] {
			continue
		}
		r := core.Repository{ID: core.NewID(), CreatedAt: w.now(), RootCommit: rootCommit(ctx, path)}
		if raw, err := git(ctx, path, "config", "--get", "remote.origin.url"); err == nil {
			r.RemoteURL = stripCredentials(strings.TrimSpace(raw))
		}
		for i, old := range known {
			if r.RootCommit != "" && old.RootCommit == r.RootCommit && old.RemoteURL == r.RemoteURL && gone(old.Path) {
				w.log.Info("repository moved", "from", old.Path, "to", path)
				r = old
				known[i].RootCommit = "" // do not match it again
				break
			}
		}
		r.Path, r.Name, r.MissingSince = path, filepath.Base(path), nil
		if err := w.store.SaveRepository(ctx, r); err != nil {
			return rootProblem, err
		}
	}
	return rootProblem, nil
}

func gone(path string) bool {
	_, err := os.Lstat(filepath.Join(path, ".git"))
	return errors.Is(err, fs.ErrNotExist)
}

func underAny(path string, roots []string) bool {
	for _, root := range roots {
		if rel, err := filepath.Rel(root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return true
		}
	}
	return false
}

// scanOne reads one repository and stores the outcome. A repository that
// cannot be read keeps its last known state and says why.
func (w *Watcher) scanOne(ctx context.Context, r *core.Repository, set core.Settings, byRoot map[string]string) error {
	now := w.now()
	r.ScannedAt = &now
	if gone(r.Path) {
		if r.MissingSince == nil {
			r.MissingSince = &now
		}
		r.ScanError = ""
		return w.store.SaveRepository(ctx, *r)
	}
	r.MissingSince = nil
	got, err := read(ctx, *r, set.GitEmails, now)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.log.Warn("could not read repository", "path", r.Path, "error", err)
		r.ScanError = err.Error()
		return w.store.SaveRepository(ctx, *r)
	}
	r.ScanError = ""
	r.Snapshot, r.RemoteURL, r.HasMyWork, r.LastActivityAt = got.snapshot, got.remoteURL, got.hasMyWork, got.lastActivityAt
	if r.RootCommit == "" && got.historyRead {
		r.RootCommit = rootCommit(ctx, r.Path)
	}
	if r.ProjectID == nil && r.HasMyWork {
		if err := w.link(ctx, r, byRoot); err != nil {
			return err
		}
	}
	for i := range got.events {
		got.events[i].ProjectID = r.ProjectID
	}
	// Events first: if this stops half way, the old fingerprint makes the next
	// scan read the same history again, which is harmless.
	if r.ProjectID != nil {
		if err := w.store.PutEvents(ctx, got.events); err != nil {
			return err
		}
	}
	r.RefsFingerprint = got.fingerprint
	return w.store.SaveRepository(ctx, *r)
}

// link connects a repository to a project, making one when needed. A second
// clone or worktree joins the project of the first.
func (w *Watcher) link(ctx context.Context, r *core.Repository, byRoot map[string]string) error {
	if id, ok := byRoot[r.RootCommit]; ok && r.RootCommit != "" {
		r.ProjectID = &id
		return nil
	}
	p, err := w.store.CreateProject(ctx, core.Project{Name: r.Name, State: core.Noticed, StateSource: "auto"})
	if err != nil {
		return err
	}
	r.ProjectID = &p.ID
	if r.RootCommit != "" {
		byRoot[r.RootCommit] = p.ID
	}
	return nil
}

// Track makes a project from a repository that Orbit did not count as the
// user's own work, and resumes scanning it.
func (w *Watcher) Track(ctx context.Context, id string) error {
	w.scanning.Lock()
	defer w.scanning.Unlock()
	r, err := w.store.Repository(ctx, id)
	if err != nil {
		return err
	}
	if err := w.store.SetRepositoryIgnored(ctx, id, false); err != nil {
		return err
	}
	if r.ProjectID != nil {
		return nil
	}
	r.HasMyWork = true
	r.RefsFingerprint = "" // read its history again, now that events are kept
	r.ScannedAt = nil
	if err := w.link(ctx, &r, map[string]string{}); err != nil {
		return err
	}
	return w.store.SaveRepository(ctx, r)
}

// DefaultRoots returns the usual project folders that exist in home.
func DefaultRoots(home string) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range []string{"Projects", "projects", "Code", "code", "Dev", "dev", "Developer", "src", "repos", "git", "workspace", "Work", "work", "Documents/GitHub", "Documents/Projects"} {
		path := filepath.Join(home, name)
		real, err := filepath.EvalSymlinks(path)
		if err != nil || seen[real] {
			continue
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			continue
		}
		seen[real] = true
		out = append(out, real) // walking does not follow a link at the root
	}
	return out
}
