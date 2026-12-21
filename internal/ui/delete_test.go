package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/gittest"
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

// parentChildModel 은 develop 위의 feature/p와 그 위의 feature/c를 만들고 feature/p를 고른 모델과 그 끝 커밋을 반환한다.
func parentChildModel(t *testing.T) (*gittest.Repo, *Model, string) {
	t.Helper()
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
	return r, m, r.Git("rev-parse", "feature/p")
}

func TestDeleteDialogMovesChildren(t *testing.T) {
	t.Parallel()
	r, m, tip := parentChildModel(t)
	out := drive(t, m, key("d"))
	if !strings.Contains(out, "Moves 1 child branch (feature/c) under develop") || !strings.Contains(out, "deleted with -D") {
		t.Fatalf("dialog:\n%s", out)
	}
	out = drive(t, m, key("enter"))
	if r.Git("branch", "--list", "feature/p") != "" {
		t.Fatal("not deleted")
	}
	if want := "Deleted feature/p (was " + tip[:7] + ") · moved 1 child branch under develop"; !strings.Contains(out, want) {
		t.Fatalf("toast missing %q:\n%s", want, out)
	}
	if m.d.Snap.Get("feature/c").Base != "develop" || m.sel == "feature/p" {
		t.Fatalf("base %q sel %q", m.d.Snap.Get("feature/c").Base, m.sel)
	}
}

// TestRestoreMovesChildrenBack 에서는 팔레트로 지운 브랜치를 끝 커밋과 기준까지 되살리고 자식 브랜치를 다시 그 아래로 옮긴다.
func TestRestoreMovesChildrenBack(t *testing.T) {
	t.Parallel()
	r, m, tip := parentChildModel(t)
	drive(t, m, key("d"), key("enter"))
	paletteRun(t, m, "restore")
	if lb := delList(t, m); len(lb.items) != 1 || lb.items[0].Label != "feature/p" || lb.items[0].Desc != short(tip) {
		t.Fatalf("restore list %+v", lb.items)
	}
	out := drive(t, m, key("enter"))
	if got := r.Git("rev-parse", "feature/p"); got != tip {
		t.Fatalf("restored feature/p = %s, want %s", got, tip)
	}
	if !strings.Contains(out, "Restored feature/p · moved 1 child branch back under it") {
		t.Fatalf("restore toast:\n%s", out)
	}
	if b := m.d.Snap.Get("feature/p"); b == nil || b.Base != "develop" || m.d.Snap.Get("feature/c").Base != "feature/p" || m.sel != "feature/p" || len(m.deleted) != 0 {
		t.Fatalf("after restore: p %+v, c base %q, sel %q, deleted %d", b, m.d.Snap.Get("feature/c").Base, m.sel, len(m.deleted))
	}
}

// TestDeleteRemoteFailureStillRestores 에서는 로컬 브랜치를 지운 뒤 원격 삭제가 실패해도 되살리기 목록에 남긴다.
func TestDeleteRemoteFailureStillRestores(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "-c", "feature/x", "develop")
	r.CommitFile("x.txt", "x\n", "x1")
	r.Git("push", "-q", "-u", "origin", "feature/x")
	r.Git("switch", "-q", "main")
	m := repoModel(t, r, r.Dir)
	r.Git("remote", "set-url", "origin", filepath.Join(r.Root, "missing"))
	m.choose("feature/x")
	drive(t, m, key("d"))
	if lb := delList(t, m); lb.items[len(lb.items)-1].Label != "Remote branch too" {
		t.Fatalf("scopes %+v", lb.items)
	}
	out := drive(t, m, key("down"), key("enter"))
	if !strings.Contains(out, "after deleting branch feature/x") || r.Git("branch", "--list", "feature/x") != "" {
		t.Fatalf("partial failure:\n%s", out)
	}
	drive(t, m, key("esc"))
	paletteRun(t, m, "restore")
	if lb := delList(t, m); len(lb.items) != 1 || lb.items[0].Label != "feature/x" {
		t.Fatalf("restore list %+v", lb.items)
	}
}

// TestRestoreNeedsADeletedBranch 에서는 이 탭에서 지운 브랜치가 없거나 같은 이름이 다시 생기면 되살리지 않는다.
func TestRestoreNeedsADeletedBranch(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, append([]tea.Msg{key("ctrl+p")}, keys("restore")...)...)
	if !strings.Contains(out, "No branch deleted in this tab") {
		t.Fatalf("why missing:\n%s", out)
	}
	drive(t, m, key("esc"))
	m.deleted = []git.Deleted{{Branch: "feature/cart", Tip: strings.Repeat("a", 40)}}
	paletteRun(t, m, "restore")
	out = drive(t, m, key("enter"))
	if !strings.Contains(out, "A branch named feature/cart already exists") || len(m.deleted) != 1 {
		t.Fatalf("existing name restored:\n%s", out)
	}
}
