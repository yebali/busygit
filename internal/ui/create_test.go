package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

func newBoxOf(t *testing.T, m *Model) *newBox {
	t.Helper()
	nb, ok := m.mod.(*newBox)
	if !ok {
		t.Fatalf("create dialog not open: %T", m.mod)
	}
	return nb
}

func TestNewWorktreeDialogDefaults(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("develop")
	drive(t, m, key("w"))
	if nb := newBoxOf(t, m); nb.pick != 'n' {
		t.Fatalf("root: pick %c", nb.pick)
	}
	drive(t, m, key("esc"))
	m.choose("feature/old-report")
	out := drive(t, m, key("w"))
	if nb := newBoxOf(t, m); nb.pick != 'k' {
		t.Fatalf("no-wt branch: pick %c", nb.pick)
	}
	if !strings.Contains(out, "Keep this branch (feature/old-report)") || !strings.Contains(out, "shop-api-old-report") {
		t.Fatalf("keep option:\n%s", out)
	}
	drive(t, m, key("esc"))
	m.choose("feature/cart")
	out = drive(t, m, key("w"))
	if nb := newBoxOf(t, m); nb.pick != 'n' {
		t.Fatalf("wt branch: pick %c", nb.pick)
	}
	if strings.Contains(out, "Keep this branch") || !strings.Contains(out, "already has a worktree") {
		t.Fatalf("existing wt line:\n%s", out)
	}
}

func TestNewBranchGhostRow(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("develop")
	out := drive(t, m, key("b"))
	if !strings.Contains(out, "will go here") || !strings.Contains(out, "New branch") {
		t.Fatalf("ghost row missing:\n%s", out)
	}
	// changing base moves the position too
	nb := newBoxOf(t, m)
	drive(t, m, key("up"), key("right"))
	if nb.opts[nb.oi] == "develop" {
		t.Fatalf("base did not change: %v %d", nb.opts, nb.oi)
	}
	if out = drive(t, m, key("esc")); strings.Contains(out, "will go here") {
		t.Fatal("ghost row left after close")
	}
}

func TestCreateBranchFromDialog(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	drive(t, m, key("b"))
	out := drive(t, m, keys("develop")...)
	if !strings.Contains(out, "This branch already exists") {
		t.Fatalf("dup name not shown:\n%s", out)
	}
	drive(t, m, key("enter"))
	if newBoxOf(t, m) == nil {
		t.Fatal("blocked enter closed the dialog")
	}
	for range "develop" {
		drive(t, m, key("backspace"))
	}
	out = drive(t, m, append(keys("feature/x"), key("enter"))...)
	if m.mod != nil {
		t.Fatalf("dialog still open:\n%s", out)
	}
	if g := r.Git("config", "--get", "branch.feature/x.gh-merge-base"); g != "develop" {
		t.Fatalf("record %q", g)
	}
	if m.sel != "feature/x" || !strings.Contains(out, "Created the feature/x branch") {
		t.Fatalf("sel=%s\n%s", m.sel, out)
	}
}

func TestCreateWorktreeKeepBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("branch", "feature/k", "develop")
	m := repoModel(t, r, r.Dir)
	m.choose("feature/k")
	drive(t, m, key("w"), key("enter"))
	p := git.WorktreePath(r.Dir, "feature/k")
	if got := r.GitIn(p, "symbolic-ref", "--short", "HEAD"); got != "feature/k" {
		t.Fatalf("HEAD %s", got)
	}
	if m.t == nil || !strings.Contains(strings.Join(m.t.lines, " "), "Created a worktree at ") {
		t.Fatalf("toast %+v", m.t)
	}
}

func TestNewWorktreeBlocksExistingFolder(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	if err := os.MkdirAll(filepath.Join(r.Root, "work-taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	drive(t, m, key("w"))
	out := drive(t, m, keys("feature/taken")...)
	if !strings.Contains(out, "The folder already exists") {
		t.Fatalf("folder check:\n%s", out)
	}
	drive(t, m, key("enter"))
	if newBoxOf(t, m) == nil || r.Git("branch", "--list", "feature/taken") != "" {
		t.Fatal("blocked create ran")
	}
}

func TestSetBaseDialog(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("branch", "release")
	r.Git("branch", "feature/s", "develop")
	r.Git("config", "branch.feature/s.gh-merge-base", "develop")
	m := repoModel(t, r, r.Dir)
	m.choose("feature/s")
	out := drive(t, m, key("B"))
	if !strings.Contains(out, "feature/s · change base") || !strings.Contains(out, "current base") {
		t.Fatalf("base list:\n%s", out)
	}
	lb := m.mod.(*listBox)
	want := -1
	for i, it := range lb.items {
		if it.Label == "release" {
			want = i
		}
	}
	lb.i = want
	out = drive(t, m, key("enter"))
	if g := r.Git("config", "--get", "branch.feature/s.gh-merge-base"); g != "release" {
		t.Fatalf("record %q", g)
	}
	if !strings.Contains(out, "Changed the base to release · saved to gh-merge-base") {
		t.Fatalf("toast:\n%s", out)
	}
}

func TestCopyPath(t *testing.T) {
	var got string
	old := copyText
	copyText = func(s string) error { got = s; return nil }
	defer func() { copyText = old }()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("feature/cart")
	out := drive(t, m, key("y"))
	if got != "/Users/me/code/shop-api-cart" || !strings.Contains(out, "Copied the path") {
		t.Fatalf("copied %q\n%s", got, out)
	}
	m.choose("feature/old-report")
	if out = drive(t, m, key("y")); !strings.Contains(out, "No worktree") {
		t.Fatalf("no-wt:\n%s", out)
	}
}

func TestNewBranchDialogLeavesGhostVisible(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 34)
	m.choose("develop")
	out := drive(t, m, key("b"))
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "new-branch will go here") {
			return
		}
	}
	t.Fatalf("ghost row covered by dialog:\n%s", out)
}

// Doc 4.4: keys that aren't bound do nothing. Inside a dialog, tab doesn't move between panes.
func TestUnassignedKeysDoNothing(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("feature/old-report")
	before := drive(t, m)
	for _, k := range []string{"h", "j", "k", "l", "D", "W", "o", "a", "c"} { // { } move tabs, [ ] switch the Branches pane to tags

		if out := drive(t, m, key(k)); out != before || m.mod != nil || m.t != nil || m.sel != "feature/old-report" || m.focus != FocusTree {
			t.Fatalf("key %q changed the screen", k)
		}
	}
	drive(t, m, key("w"))
	nb := newBoxOf(t, m)
	f := nb.f
	drive(t, m, key("tab"))
	if nb.f != f {
		t.Fatal("tab moved a field in the dialog")
	}
}

// The slot of a new worktree says [W], like the branches already in other worktrees.
func TestNewWorktreeSlotSaysW(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 34)
	m.choose("develop")
	if !strings.Contains(drive(t, m, key("w")), "new-branch [W] will go here") {
		t.Fatal("the new worktree slot should say [W]")
	}
}
