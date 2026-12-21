package ui

import (
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

func delList(t *testing.T, m *Model) *listBox {
	t.Helper()
	lb, ok := m.mod.(*listBox)
	if !ok {
		t.Fatalf("delete list not open: %T", m.mod)
	}
	return lb
}

func TestDeleteDefaultScope(t *testing.T) {
	t.Parallel()
	d := fakeData()
	// 자기 커밋이 없는 브랜치는 worktree가 있어도 브랜치까지 지우는 범위를 먼저 고른다.
	d.Snap.Get("feature/signup").WT = &git.Worktree{Path: d.Snap.Top + "-signup", Branch: "feature/signup"}
	m := fakeWith(d, 160, 50)
	m.choose("feature/signup")
	out := drive(t, m, key("d"))
	if lb := delList(t, m); lb.items[0].Label != "Worktree only" || lb.items[lb.i].Label != "Local branch too" || !strings.Contains(out, "Delete feature/signup · how far?") {
		t.Fatalf("no own commits default %+v\n%s", lb.items, out)
	}
	if strings.Contains(out, "Remote branch too") {
		t.Fatal("no origin → no remote scope")
	}
	drive(t, m, key("esc"))
	m.d.Snap.Get("feature/cart").WT.Dirty = 0
	m.choose("feature/cart")
	out = drive(t, m, key("d"))
	if lb := delList(t, m); lb.items[lb.i].Label != "Worktree only" {
		t.Fatalf("wt default %+v", lb.items[lb.i])
	}
	if !strings.Contains(out, "3 commits not in develop") || !strings.Contains(out, "Remote branch too") {
		t.Fatalf("progress warning:\n%s", out)
	}
	if strings.Contains(out, "deleted with -D") {
		t.Fatal("-D note shown for worktree-only scope")
	}
	out = drive(t, m, key("down"))
	if !strings.Contains(out, "Not merged, so it's deleted with -D") {
		t.Fatalf("-D note missing:\n%s", out)
	}
}

func TestDeleteBlocked(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("develop")
	if out := drive(t, m, key("d")); !strings.Contains(out, "Root branch") || m.mod != nil {
		t.Fatalf("root:\n%s", out)
	}
	m.choose("feature/cart")
	if out := drive(t, m, key("d")); !strings.Contains(out, "3 uncommitted files · commit or stash first") || m.mod != nil {
		t.Fatalf("dirty:\n%s", out)
	}
	m.d.Snap.Here = "feature/cart"
	if out := drive(t, m, key("d")); !strings.Contains(out, "This worktree is open now") || m.mod != nil {
		t.Fatalf("here:\n%s", out)
	}
}

func TestDeleteDialogMovesChildren(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "-c", "feature/p", "develop")
	r.CommitFile("p.txt", "p\n", "p1")
	r.Git("switch", "-q", "-c", "feature/c")
	r.CommitFile("c.txt", "c\n", "c1")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/p.gh-merge-base", "develop")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	m := repoModel(t, r, r.Dir)
	m.choose("feature/p")
	out := drive(t, m, key("d"))
	if !strings.Contains(out, "Moves 1 child branch (feature/c) under develop") || !strings.Contains(out, "deleted with -D") {
		t.Fatalf("dialog:\n%s", out)
	}
	out = drive(t, m, key("enter"))
	if r.Git("branch", "--list", "feature/p") != "" {
		t.Fatal("not deleted")
	}
	if !strings.Contains(out, "Deleted feature/p · moved 1 child branch under develop") {
		t.Fatalf("toast:\n%s", out)
	}
	if m.d.Snap.Get("feature/c").Base != "develop" || m.sel == "feature/p" {
		t.Fatalf("base %q sel %q", m.d.Snap.Get("feature/c").Base, m.sel)
	}
}
