package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/gittest"
)

// repoModel builds a Model from a ready gittest repository.
func repoModel(t *testing.T, r *gittest.Repo, dir string) *Model {
	t.Helper()
	m, err := New(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	drive(t, m, tea.WindowSizeMsg{Width: 160, Height: 50})
	return m
}

func mainDevelopRepo(t *testing.T) *gittest.Repo {
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "develop")
	r.Git("push", "-q", "origin", "main", "develop")
	return r
}

func TestSwitchBlockedWhenDirty(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	out := drive(t, m, key("space"))
	if !strings.Contains(out, "1 uncommitted file. Commit or stash first") {
		t.Fatalf("missing block reason:\n%s", out)
	}
	if got := r.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Fatalf("HEAD %s", got)
	}
}

func TestSwitchNoWorktree(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	drive(t, m, key("space"))
	if m.d.Snap.Here != "develop" || r.Git("symbolic-ref", "--short", "HEAD") != "develop" {
		t.Fatalf("here %s", m.d.Snap.Here)
	}
	if m.CdTarget() != "" {
		t.Fatalf("cd %q", m.CdTarget())
	}
}

func TestMoveToOwnWorktree(t *testing.T) {
	t.Setenv("BUSYGIT_CD_FILE", filepath.Join(t.TempDir(), "cd"))
	r := mainDevelopRepo(t)
	wt := filepath.Join(r.Root, "wt-dev")
	r.Git("worktree", "add", "-q", wt, "develop")
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	out := drive(t, m, key("space"))
	if m.dir != wt || m.CdTarget() != wt || m.d.Snap.Here != "develop" {
		t.Fatalf("dir %s cd %s here %s", m.dir, m.CdTarget(), m.d.Snap.Here)
	}
	if m.t == nil || !strings.Contains(strings.Join(m.t.lines, " "), "worktree · your shell follows when you quit") || !strings.Contains(out, "✓ Moved to the") {
		t.Fatal("toast missing")
	}
	if got := r.Git("symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Fatalf("main worktree HEAD changed: %s", got)
	}
}

func TestWorktreeVanishedFallsBack(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	wt := filepath.Join(r.Root, "wt-dev")
	r.Git("worktree", "add", "-q", wt, "develop")
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	drive(t, m, key("space"))
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	out := drive(t, m, m.reload()())
	if m.dir != r.Dir || m.d.Snap.Here != "main" || !strings.Contains(out, "The worktree is gone, so you're back in the main folder") {
		t.Fatalf("dir %s here %s", m.dir, m.d.Snap.Here)
	}
}
