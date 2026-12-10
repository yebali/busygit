// Package gittest creates temporary git repositories for tests. work/ (main) and a bare origin.git are connected as origin.
package gittest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type Repo struct {
	T      testing.TB
	Root   string // temp folder (work, origin.git, and clones live here)
	Dir    string // work
	Origin string // bare origin.git
	n      int
}

var base = time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)

// init keeps the user's git config and locale out of tests (this also applies to the git that product code calls).
// It sets the process environment once instead of using t.Setenv, which would forbid t.Parallel.
func init() {
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "t",
		"GIT_AUTHOR_EMAIL":    "t@t",
		"GIT_COMMITTER_NAME":  "t",
		"GIT_COMMITTER_EMAIL": "t@t",
		"LC_ALL":              "C", // tests match git's English messages
	} {
		os.Setenv(k, v)
	}
}

// New creates the repository.
func New(t testing.TB) *Repo {
	t.Helper()
	// Git reports the resolved path, including long names for Windows 8.3 aliases.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{T: t, Root: root, Dir: filepath.Join(root, "work"), Origin: filepath.Join(root, "origin.git")}
	r.GitIn(root, "init", "-q", "--bare", "-b", "main", r.Origin)
	r.GitIn(root, "init", "-q", "-b", "main", r.Dir)
	r.Git("remote", "add", "origin", r.Origin)
	return r
}

// Git runs git in work and returns stdout (trailing newline trimmed). On failure it stops the test.
func (r *Repo) Git(args ...string) string { r.T.Helper(); return r.GitIn(r.Dir, args...) }

func (r *Repo) GitIn(dir string, args ...string) string {
	r.T.Helper()
	out, err := r.run(dir, nil, args...)
	if err != nil {
		r.T.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Try does not stop on failure (for creating conflicts, etc.).
func (r *Repo) Try(dir string, args ...string) (string, error) { return r.run(dir, nil, args...) }

func (r *Repo) run(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// Tick returns the next commit-time environment: it advances 1 minute per commit, so date order always comes out the same.
func (r *Repo) Tick() []string {
	r.n++
	d := base.Add(time.Duration(r.n) * time.Minute).Format(time.RFC3339)
	return []string{"GIT_AUTHOR_DATE=" + d, "GIT_COMMITTER_DATE=" + d}
}

// GitAt runs git with a fixed time (for commands that create commits, such as commit and merge).
func (r *Repo) GitAt(dir string, args ...string) string {
	r.T.Helper()
	out, err := r.run(dir, r.Tick(), args...)
	if err != nil {
		r.T.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Commit commits a new file f<N>.txt in work and returns the hash.
func (r *Repo) Commit(msg string) string {
	r.T.Helper()
	return r.CommitIn(r.Dir, msg)
}

func (r *Repo) CommitIn(dir, msg string) string {
	r.T.Helper()
	return r.CommitFileIn(dir, fmt.Sprintf("f%d.txt", r.n+1), msg+"\n", msg)
}

func (r *Repo) CommitFile(path, content, msg string) string {
	r.T.Helper()
	return r.CommitFileIn(r.Dir, path, content, msg)
}

func (r *Repo) CommitFileIn(dir, path, content, msg string) string {
	r.T.Helper()
	r.Write(dir, path, content)
	r.GitIn(dir, "add", "--", path)
	r.GitAt(dir, "commit", "-q", "-m", msg)
	return r.GitIn(dir, "rev-parse", "HEAD")
}

// Write writes a file inside dir (creating folders too).
func (r *Repo) Write(dir, path, content string) {
	r.T.Helper()
	p := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.T.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.T.Fatal(err)
	}
}

// Clone clones origin into a new folder (imitating a commit pushed by someone else).
func (r *Repo) Clone() string {
	r.T.Helper()
	r.n++
	dir := filepath.Join(r.Root, fmt.Sprintf("clone%d", r.n))
	r.GitIn(r.Root, "clone", "-q", r.Origin, dir)
	return dir
}
