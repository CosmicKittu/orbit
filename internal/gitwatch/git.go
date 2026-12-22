// Package gitwatch finds Git repositories, reads their state with the git
// command, and turns the user's own work into activity. It never writes to a
// repository and never reads file contents.
package gitwatch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/core"
)

const (
	gitTimeout  = 30 * time.Second
	historyDays = 90
	maxCommits  = 500
	keepFiles   = 50 // changed files kept per repository
	keepCommits = 5
)

// git runs one read-only command. Optional locks are off so Orbit can never
// make a commit of the user's fail, fsmonitor is off because a repository can
// use it to name a program to run, and lazy fetching is off so that looking at
// a partial clone does not reach the network.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "core.quotePath=false",
		"-c", "log.showSignature=false", "-C", dir}, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.WaitDelay = 2 * time.Second
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s took too long", args[0])
		}
		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.String(), nil
}

var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true,
	"venv": true, "__pycache__": true, "bower_components": true, "Pods": true,
}

// Discover lists repositories at most maxDepth folders below each root. It
// skips hidden and dependency folders and does not look inside a repository.
func Discover(ctx context.Context, roots []string, maxDepth int) ([]string, error) {
	found := map[string]bool{}
	var problems []error
	for _, root := range roots {
		root = filepath.Clean(root)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if path == root {
					return err
				}
				return fs.SkipDir // an unreadable folder should not stop the rest
			}
			if !d.IsDir() {
				return nil
			}
			if path != root && (strings.HasPrefix(d.Name(), ".") || skipDirs[d.Name()]) {
				return fs.SkipDir
			}
			// .git is a file in worktrees and submodules.
			if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
				found[path] = true
				return fs.SkipDir
			}
			rel, _ := filepath.Rel(root, path)
			if rel != "." && strings.Count(rel, string(filepath.Separator))+1 >= maxDepth {
				return fs.SkipDir
			}
			return nil
		})
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", root, err))
		}
	}
	paths := make([]string, 0, len(found))
	for p := range found {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	return paths, errors.Join(problems...)
}

// reading is what one look at a repository produced.
type reading struct {
	snapshot       core.Snapshot
	fingerprint    string
	remoteURL      string
	hasMyWork      bool
	lastActivityAt *time.Time
	events         []core.Event
	historyRead    bool
}

// read looks at one repository. History is only read again when a branch or
// the user's addresses changed since prev.
func read(ctx context.Context, prev core.Repository, extraEmails []string, now time.Time) (reading, error) {
	var r reading
	status, err := git(ctx, prev.Path, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=normal", "--ignore-submodules=all")
	if err != nil {
		return r, err
	}
	head, trackedChange := parseStatus(status, &r.snapshot)
	stampFiles(prev.Path, &r.snapshot)
	r.snapshot.LastCommit, r.snapshot.MyCommits, r.snapshot.Languages = prev.Snapshot.LastCommit, prev.Snapshot.MyCommits, prev.Snapshot.Languages

	emails := slices.Clone(extraEmails)
	// One call for both, because starting git is most of what a scan costs.
	// It fails when neither is set.
	config, _ := git(ctx, prev.Path, "config", "-z", "--get-regexp", `^(remote\.origin\.url|user\.email)$`)
	own := ""
	for entry := range strings.SplitSeq(config, "\x00") {
		switch key, value, _ := strings.Cut(entry, "\n"); key {
		case "remote.origin.url":
			r.remoteURL = stripCredentials(strings.TrimSpace(value))
		case "user.email":
			own = value // the last one wins, as it does for git
		}
	}
	emails = append(emails, own)
	for i := range emails {
		emails[i] = strings.ToLower(strings.TrimSpace(emails[i]))
	}
	slices.Sort(emails)
	emails = slices.DeleteFunc(slices.Compact(emails), func(e string) bool { return e == "" })

	r.hasMyWork = prev.HasMyWork
	r.lastActivityAt = prev.LastActivityAt
	if head != "" {
		refs, err := git(ctx, prev.Path, "for-each-ref", "--format=%(objectname)", "refs/heads")
		if err != nil {
			return r, err
		}
		sum := sha256.Sum256([]byte(head + "\n" + refs + "\n" + strings.Join(emails, "\n")))
		r.fingerprint = hex.EncodeToString(sum[:])
		if r.fingerprint != prev.RefsFingerprint || r.snapshot.Languages == nil {
			if err := readHistory(ctx, prev.Path, emails, &r); err != nil {
				return r, err
			}
		}
	}
	if trackedChange || (head == "" && r.snapshot.ChangedCount > 0) {
		r.hasMyWork = true
	}
	for _, f := range r.snapshot.Changed {
		// A clock that was wrong once must not put work in the future.
		if f.ModifiedAt == nil || f.ModifiedAt.After(now.Add(time.Minute)) {
			continue
		}
		r.lastActivityAt = later(r.lastActivityAt, *f.ModifiedAt)
		if now.Sub(*f.ModifiedAt) > historyDays*24*time.Hour {
			continue
		}
		// One record per file and hour, so saving often is still one edit.
		r.events = append(r.events, core.Event{
			Source: "git", Kind: "file_changed",
			ExternalID: fmt.Sprintf("file:%s:%d:%s", prev.ID, f.ModifiedAt.Unix()/3600, f.Path),
			OccurredAt: *f.ModifiedAt, Title: f.Path,
		})
	}
	return r, nil
}

func readHistory(ctx context.Context, dir string, emails []string, r *reading) error {
	r.historyRead = true
	r.snapshot.LastCommit, r.snapshot.MyCommits = nil, []core.CommitInfo{}
	raw, err := git(ctx, dir, "log", "-1", "--format=%x1e%H%x1f%aE%x1f%at%x1f%s", "HEAD")
	if err != nil {
		return err
	}
	if list := parseLog(raw); len(list) > 0 {
		r.snapshot.LastCommit = &list[0].CommitInfo
	}
	names, err := git(ctx, dir, "ls-tree", "-r", "-z", "--name-only", "HEAD")
	if err != nil {
		return err
	}
	r.snapshot.Languages = languages(names)
	if len(emails) == 0 {
		return nil
	}
	mine := []string{"--branches", "HEAD", "--no-merges", "--fixed-strings", "--regexp-ignore-case"}
	for _, e := range emails {
		mine = append(mine, "--author=<"+e+">")
	}
	last, err := git(ctx, dir, append([]string{"log", "-1", "--format=%at"}, mine...)...)
	if err != nil {
		return err
	}
	at, err := strconv.ParseInt(strings.TrimSpace(last), 10, 64)
	if err != nil {
		return nil // no commit of mine in this repository
	}
	r.hasMyWork = true
	r.lastActivityAt = later(r.lastActivityAt, time.Unix(at, 0).UTC())

	raw, err = git(ctx, dir, append([]string{"log", fmt.Sprintf("--since=%d.days", historyDays), fmt.Sprintf("--max-count=%d", maxCommits),
		"--name-only", "--no-renames", "--format=%x1e%H%x1f%aE%x1f%at%x1f%s"}, mine...)...)
	if err != nil {
		return err
	}
	commits := parseLog(raw)
	for i, c := range commits {
		if i < keepCommits {
			r.snapshot.MyCommits = append(r.snapshot.MyCommits, c.CommitInfo)
		}
	}
	// Oldest first, so an amended or rebased commit ends with its newest form.
	for _, c := range slices.Backward(commits) {
		r.events = append(r.events, core.Event{
			Source: "git", Kind: "commit",
			// Not the hash: rebasing changes it, and would count the work twice.
			ExternalID: fmt.Sprintf("commit:%s:%d", c.email, c.At.Unix()),
			OccurredAt: c.At, Title: c.Subject,
			Payload: []byte(fmt.Sprintf(`{"hash":%q,"files":%d}`, c.Hash, c.fileCount)),
		})
	}
	return nil
}

func later(a *time.Time, b time.Time) *time.Time {
	if a != nil && a.After(b) {
		return a
	}
	return &b
}

type logEntry struct {
	core.CommitInfo
	email     string
	fileCount int
}

func parseLog(raw string) []logEntry {
	var out []logEntry
	for _, rec := range strings.Split(raw, "\x1e") {
		head, files, _ := strings.Cut(rec, "\n")
		f := strings.SplitN(head, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		at, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			continue
		}
		e := logEntry{email: strings.ToLower(f[1]), CommitInfo: core.CommitInfo{Hash: f[0], Subject: f[3], At: time.Unix(at, 0).UTC()}}
		for _, name := range strings.Split(files, "\n") {
			if name = strings.TrimSpace(name); name != "" {
				e.fileCount++
				if len(e.Files) < 10 {
					e.Files = append(e.Files, name)
				}
			}
		}
		out = append(out, e)
	}
	return out
}

// parseStatus reads porcelain v2 output. It returns the HEAD commit, empty
// before the first commit, and whether a tracked file differs.
func parseStatus(raw string, s *core.Snapshot) (head string, trackedChange bool) {
	s.Changed = []core.ChangedFile{}
	fields := strings.Split(raw, "\x00")
	for i := 0; i < len(fields); i++ {
		line := fields[i]
		if line == "" {
			continue
		}
		file := core.ChangedFile{}
		switch line[0] {
		case '#':
			key, value, _ := strings.Cut(strings.TrimPrefix(line, "# "), " ")
			switch key {
			case "branch.oid":
				if value != "(initial)" {
					head = value
				}
			case "branch.head":
				if value != "(detached)" {
					s.Branch = value
				}
			case "branch.upstream":
				s.Upstream = value
			case "branch.ab":
				fmt.Sscanf(value, "+%d -%d", &s.Ahead, &s.Behind)
			}
			continue
		case '1', '2', 'u':
			n := map[byte]int{'1': 9, '2': 10, 'u': 11}[line[0]]
			parts := strings.SplitN(line, " ", n)
			if len(parts) < n {
				continue
			}
			trackedChange = true
			file.Path = parts[n-1]
			switch {
			case line[0] == 'u':
				file.Status = "conflicted"
			case line[0] == '2':
				file.Status = "renamed"
				i++ // the next field is the old name
			case strings.Contains(parts[1], "D"):
				file.Status = "deleted"
			case strings.HasPrefix(parts[1], "A"):
				file.Status = "added"
			default:
				file.Status = "modified"
			}
		case '?':
			file.Path, file.Status = line[2:], "untracked"
		default:
			continue
		}
		s.ChangedCount++
		s.Changed = append(s.Changed, file)
	}
	return head, trackedChange
}

// stampFiles adds modification times and keeps the most recent files.
func stampFiles(dir string, s *core.Snapshot) {
	for i, f := range s.Changed {
		if info, err := os.Lstat(filepath.Join(dir, f.Path)); err == nil {
			t := info.ModTime().UTC().Truncate(time.Millisecond)
			s.Changed[i].ModifiedAt = &t
		}
	}
	slices.SortStableFunc(s.Changed, func(a, b core.ChangedFile) int {
		switch {
		case a.ModifiedAt == nil && b.ModifiedAt == nil:
			return 0
		case a.ModifiedAt == nil:
			return 1
		case b.ModifiedAt == nil:
			return -1
		}
		return b.ModifiedAt.Compare(*a.ModifiedAt)
	})
	if len(s.Changed) > keepFiles {
		s.Changed = s.Changed[:keepFiles]
	}
}

// rootCommit identifies a repository across moves and clones. It is empty
// when the history is shallow or has not started.
func rootCommit(ctx context.Context, dir string) string {
	if out, err := git(ctx, dir, "rev-parse", "--is-shallow-repository"); err != nil || strings.TrimSpace(out) != "false" {
		return ""
	}
	out, err := git(ctx, dir, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return ""
	}
	lines := strings.Fields(out)
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// stripCredentials removes a user name and token from an https remote.
func stripCredentials(remote string) string {
	u, err := url.Parse(remote)
	if err != nil || u.Host == "" || u.User == nil {
		return remote
	}
	if u.Scheme != "ssh" {
		u.User = nil
	}
	return u.String()
}
