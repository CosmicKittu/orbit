package gitwatch

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/core"
	"orbit/internal/store/sqlite"
)

var ctx = context.Background()

// fixture is a home folder with real Git repositories and a watcher over it.
type fixture struct {
	t     *testing.T
	home  string
	store *sqlite.Store
	w     *Watcher
}

func setup(t *testing.T) *fixture {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\nemail=me@example.com\nname=Me\n[init]\ndefaultBranch=main\n"), 0o600)
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	os.Mkdir(filepath.Join(home, "Projects"), 0o755)
	return &fixture{t, home, store, New(store, slog.New(slog.DiscardHandler))}
}

func (f *fixture) path(name string) string { return filepath.Join(f.home, "Projects", name) }

func (f *fixture) git(repo string, args ...string) string {
	f.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", f.path(repo)}, args...)...).CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(repo, name, body string) {
	f.t.Helper()
	p := filepath.Join(f.path(repo), name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) commit(repo, author, message string, at time.Time) {
	f.t.Helper()
	f.write(repo, message+".txt", message)
	f.git(repo, "add", "-A")
	f.git(repo, "commit", "-qm", message, "--author=A <"+author+">", "--date="+at.Format(time.RFC3339))
}

func (f *fixture) repo(name string) {
	f.t.Helper()
	os.MkdirAll(f.path(name), 0o755)
	f.git(name, "init", "-q")
}

func (f *fixture) scan() {
	f.t.Helper()
	if err := f.w.Scan(ctx, true); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) projects() map[string]core.Project {
	list, err := f.store.Projects(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]core.Project{}
	for _, p := range list {
		out[p.Name] = p
	}
	return out
}

func (f *fixture) commits() []string {
	events, err := f.store.Events(ctx, time.UnixMilli(0), time.Now().Add(time.Hour), nil, 1000)
	if err != nil {
		f.t.Fatal(err)
	}
	var out []string
	for _, e := range events {
		if e.Kind == "commit" {
			out = append(out, e.Title)
		}
	}
	return out
}

func TestScanFindsMyWorkByItself(t *testing.T) {
	f := setup(t)
	hour := time.Now().Add(-time.Hour)
	f.repo("mine")
	f.commit("mine", "ME@example.com", "start", hour)
	f.write("mine", "src/new file ü.go", "x")
	f.repo("theirs")
	f.commit("theirs", "someone@else.org", "not mine", hour)
	f.repo("fresh")
	f.write("fresh", "main.go", "x")
	f.repo("node_modules/dep")
	f.write("node_modules/dep", "x", "x")
	f.scan()

	got := f.projects()
	if len(got) != 2 || got["mine"].State != core.Active || got["fresh"].State != core.Active {
		t.Fatalf("projects: %+v", got)
	}
	if c := f.commits(); !slices.Equal(c, []string{"start"}) {
		t.Errorf("commits: %v", c)
	}
	repos, _ := f.store.Repositories(ctx)
	if len(repos) != 3 {
		t.Errorf("%d repositories, want 3 without node_modules", len(repos))
	}
	for _, r := range repos {
		if r.Name == "mine" {
			if r.Snapshot.Branch != "main" || r.Snapshot.ChangedCount != 1 || r.Snapshot.Changed[0].Status != "untracked" || r.Snapshot.Changed[0].ModifiedAt == nil {
				t.Errorf("snapshot: %+v", r.Snapshot)
			}
		}
		if r.Name == "theirs" && r.ProjectID != nil {
			t.Error("someone else's repository became my project")
		}
	}
	if s := f.w.Status(); !s.OK || s.Repositories != 3 {
		t.Errorf("status: %+v", s)
	}
}

func TestRewritingHistoryDoesNotCountTwice(t *testing.T) {
	f := setup(t)
	f.repo("r")
	f.commit("r", "me@example.com", "one", time.Now().Add(-3*time.Hour))
	f.commit("r", "me@example.com", "two", time.Now().Add(-2*time.Hour))
	f.scan()
	f.git("r", "commit", "--amend", "-qm", "two, reworded")
	f.git("r", "rebase", "-q", "--root", "--force-rebase")
	f.scan()
	f.scan()
	if c := f.commits(); !slices.Equal(c, []string{"two, reworded", "one"}) {
		t.Errorf("commits: %v", c)
	}
}

func TestMovedAndMissingRepositories(t *testing.T) {
	f := setup(t)
	f.repo("before")
	f.commit("before", "me@example.com", "one", time.Now().Add(-time.Hour))
	f.scan()
	id := f.projects()["before"].ID
	if _, err := f.store.UpdateProject(ctx, id, core.ProjectPatch{Why: new("keep")}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(f.path("before"), f.path("after")); err != nil {
		t.Fatal(err)
	}
	f.scan()
	repos, _ := f.store.Repositories(ctx)
	if len(repos) != 1 || repos[0].Path != f.path("after") || *repos[0].ProjectID != id {
		t.Fatalf("a moved folder should keep its project: %+v", repos)
	}
	os.RemoveAll(f.path("after"))
	f.scan()
	repos, _ = f.store.Repositories(ctx)
	if repos[0].MissingSince == nil || len(f.projects()) != 1 {
		t.Error("a missing folder must not delete the project")
	}
}

func TestSecondCloneSharesTheProject(t *testing.T) {
	f := setup(t)
	f.repo("a")
	f.commit("a", "me@example.com", "one", time.Now().Add(-time.Hour))
	f.git("a", "worktree", "add", "-q", f.path("a-feature"))
	f.scan()
	if p := f.projects(); len(p) != 1 {
		t.Errorf("projects: %+v", p)
	}
}

func TestDeletedProjectStaysDeleted(t *testing.T) {
	f := setup(t)
	f.repo("a")
	f.commit("a", "me@example.com", "one", time.Now().Add(-time.Hour))
	f.scan()
	if err := f.store.DeleteProject(ctx, f.projects()["a"].ID); err != nil {
		t.Fatal(err)
	}
	f.scan()
	if p := f.projects(); len(p) != 0 {
		t.Fatalf("it came back: %+v", p)
	}
	repos, _ := f.store.Repositories(ctx)
	if err := f.w.Track(ctx, repos[0].ID); err != nil {
		t.Fatal(err)
	}
	f.scan()
	if p := f.projects(); len(p) != 1 {
		t.Error("tracking it again should bring it back")
	}
}

func TestBrokenRepositoryDoesNotStopTheRest(t *testing.T) {
	f := setup(t)
	f.repo("broken")
	os.WriteFile(filepath.Join(f.path("broken"), ".git", "HEAD"), []byte("garbage"), 0o644)
	f.repo("good")
	f.commit("good", "me@example.com", "one", time.Now().Add(-time.Hour))
	f.scan()
	if _, ok := f.projects()["good"]; !ok {
		t.Error("the good repository was not read")
	}
	if s := f.w.Status(); s.OK || s.Failing != 1 {
		t.Errorf("status: %+v", s)
	}
}

func TestScanRunsNothingFromTheRepositoryAndTakesNoLock(t *testing.T) {
	f := setup(t)
	f.repo("r")
	f.commit("r", "me@example.com", "one", time.Now().Add(-time.Hour))
	marker := filepath.Join(f.home, "ran")
	f.git("r", "config", "core.fsmonitor", "touch "+marker)
	lock := filepath.Join(f.path("r"), ".git", "index.lock")
	os.WriteFile(lock, nil, 0o644) // as if a commit were in progress
	f.scan()
	if _, err := os.Stat(marker); err == nil {
		t.Error("a program named in the repository's config was run")
	}
	if s := f.w.Status(); !s.OK {
		t.Errorf("a locked index should not matter: %+v", s)
	}
}

func TestParseStatus(t *testing.T) {
	raw := strings.Join([]string{"# branch.oid abc", "# branch.head main", "# branch.upstream origin/main", "# branch.ab +2 -1",
		"1 .M N... 100644 100644 100644 a b dir/with space.go", "1 D. N... 100644 000000 000000 a b gone.go",
		"2 R. N... 100644 100644 100644 a b R100 new.go", "old.go", "u UU N... 1 1 1 1 a b c clash.go", "? notes/", ""}, "\x00")
	var s core.Snapshot
	head, tracked := parseStatus(raw, &s)
	if head != "abc" || !tracked || s.Ahead != 2 || s.Behind != 1 || s.Upstream != "origin/main" {
		t.Errorf("%q %v %+v", head, tracked, s)
	}
	var got []string
	for _, c := range s.Changed {
		got = append(got, c.Status+" "+c.Path)
	}
	want := []string{"modified dir/with space.go", "deleted gone.go", "renamed new.go", "conflicted clash.go", "untracked notes/"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

func TestStripCredentials(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:token@github.com/a/b.git": "https://github.com/a/b.git",
		"git@github.com:a/b.git":                "git@github.com:a/b.git",
		"ssh://git@host/a.git":                  "ssh://git@host/a.git",
		"/srv/git/a":                            "/srv/git/a",
	} {
		if got := stripCredentials(in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}
