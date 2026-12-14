package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

// fakeChanges 는 feature/cart 작업 트리에 파일 3개, 커밋마다 파일 1개를 반환하는 판독기를 연결한다.
func fakeChanges(m *Model, cut bool) {
	m.readFiles = func(_ context.Context, src chgSource) ([]git.FileChange, error) {
		if src.Hash == "" {
			return []git.FileChange{
				{Path: "src/cart/Cart.kt", Status: 'M', Add: 4, Del: 1, Staged: true},
				{Path: "src/cart/CartApi.kt", Status: 'M', Add: 2, Del: 2},
				{Path: "src/cart/Total.kt", Status: 'A', Add: 12, Untracked: true},
			}, nil
		}
		return []git.FileChange{{Path: "README.md", Status: 'M', Add: 1, Del: 1}}, nil
	}
	m.readDiff = func(_ context.Context, src chgSource, f git.FileChange) (git.FileDiff, error) {
		if cut {
			d := git.ParseDiff("@@ -0,0 +1,1500 @@\n" + strings.Repeat("+x\n", 1500))
			return d, nil
		}
		return git.ParseDiff("@@ -1,2 +1,2 @@\n ctx\n-old\n+new\n"), nil
	}
}

func cartModel(t *testing.T, cut bool) *Model {
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, cut)
	m.choose("feature/cart")
	return m
}

// hereDirty 는 현재 브랜치 develop에 미커밋 파일 3개를 둔다. 테스트 판독기는 작업 트리마다 같은 파일을 반환한다.
func hereDirty(m *Model) { m.d.Snap.Get("develop").WT.Dirty = 3 }

// hereModel 은 develop의 미커밋 파일 3개를 파일 창에 표시하는 모델을 만든다.
func hereModel(t *testing.T) *Model {
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	hereDirty(m)
	m.choose("develop")
	return m
}

func TestChangesFollowTreeSelection(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	out := drive(t, m, key("down"), key("up"))
	if m.sel != "feature/cart" {
		t.Fatalf("sel %s", m.sel)
	}
	for _, s := range []string{"Uncommitted · feature/cart", "3 files", "▾ src/cart/", "Cart.kt", "+4", "staged  unstaged · M A D R kind"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	// 스테이징하지 않은 변경과 새 파일은 git status처럼 빨간색으로 표시하고 별도 꼬리표는 붙이지 않는다.
	raw := m.View().Content
	if !strings.Contains(raw, fg(cErr).r("CartApi.kt")) || !strings.Contains(raw, fg(cErr).r("Total.kt")) || strings.Contains(out, "untracked") {
		t.Errorf("file colors:\n%s", out)
	}
}

// TestChangesNoWorktree 에서는 작업 트리가 없는 브랜치는 5번 창에 변경이 없다고 표시하고 파일 창에는 현재 폴더의 목록을 유지한다.
func TestChangesNoWorktree(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.choose("feature/old-report")
	if out := drive(t, m, key("5")); !strings.Contains(out, "No worktree, so no uncommitted changes") || !strings.Contains(out, "Uncommitted · develop") || m.focus != FocusTree {
		t.Fatalf("focus %v\n%s", m.focus, out)
	}
}

// TestFilesPaneListsOnlyHere 에서는 파일 창은 현재 폴더의 미커밋 변경만 표시한다. 다른 브랜치나 커밋의 파일은 변경 내용 창의 트리에 표시한다.
func TestFilesPaneListsOnlyHere(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false) // develop은 깨끗하고 feature/cart의 작업 트리에만 미커밋 파일이 3개 있다.
	out := drive(t, m)
	files := strings.Join(paneLines(out, m.p.Files), "\n")
	diff := strings.Join(paneLines(out, m.p.DiffB), "\n")
	if !strings.Contains(files, "Uncommitted · develop") || !strings.Contains(files, "No uncommitted changes") || strings.Contains(files, "Cart.kt") {
		t.Fatalf("Files pane:\n%s", files)
	}
	if !strings.Contains(diff, "Uncommitted · feature/cart") || !strings.Contains(diff, "Cart.kt") || !strings.Contains(diff, "src/cart/Cart.kt") {
		t.Fatalf("Diff pane:\n%s", diff)
	}
	m.focus = FocusGraph
	m.gCursor = hx("d7")
	out = drive(t, m, key("down"), key("up"))
	if files := strings.Join(paneLines(out, m.p.Files), "\n"); !strings.Contains(files, "Uncommitted · develop") {
		t.Fatalf("a commit took over the Files pane:\n%s", files)
	}
	if diff := strings.Join(paneLines(out, m.p.DiffB), "\n"); !strings.Contains(diff, "Changes · d700000") || !strings.Contains(diff, "README.md") {
		t.Fatalf("Diff pane on a commit:\n%s", diff)
	}
}

// TestDiffTreeMirrorsFilesPane 에서는 파일 창에서 진입하면 커서를 공유하고 변경 내용만 표시한다. 왼쪽 키로 파일 창을 거쳐 나온다.
func TestDiffTreeMirrorsFilesPane(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	out := drive(t, m, key("enter"), key("down"))
	if m.focus != FocusFiles || m.wt.files[m.wt.fi].Path != "src/cart/CartApi.kt" || !strings.Contains(strings.Join(paneLines(out, m.p.DiffB), "\n"), "Uncommitted · develop") {
		t.Fatalf("focus %v\n%s", m.focus, out)
	}
	if out = drive(t, m, key("enter")); m.focus != FocusDiff || !strings.Contains(out, "src/cart/CartApi.kt") || !strings.Contains(out, "new") {
		t.Fatalf("enter on a file: focus %v\n%s", m.focus, out)
	}
	if diff := strings.Join(paneLines(out, m.p.DiffB), "\n"); strings.Contains(diff, "Total.kt") {
		t.Fatalf("the Diff pane repeats the Files pane's tree:\n%s", diff)
	}
	drive(t, m, key("left"), key("down"))
	if m.focus != FocusFiles || m.wt.files[m.wt.fi].Path != "src/cart/Total.kt" {
		t.Fatalf("← then ↓ from the diff: focus %v file %s", m.focus, m.wt.files[m.wt.fi].Path)
	}
	if drive(t, m, key("left")); m.focus != FocusTree {
		t.Fatalf("← from the Files pane: focus %v", m.focus)
	}
}

// paneLines 는 출력 화면에서 r 안쪽의 줄을 반환한다.
func paneLines(out string, r Rect) []string {
	ls := strings.Split(out, "\n")
	var res []string
	for _, l := range ls[min(r.Y, len(ls)):min(r.Y+r.H, len(ls))] {
		rs := []rune(l)
		res = append(res, string(rs[min(r.X, len(rs)):min(r.X+r.W, len(rs))]))
	}
	return res
}

func TestArrowRightGoesToWIPRow(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m, key("right"), key("right"))
	if m.gCursor != "~feature/cart" || m.focus != FocusDTree {
		t.Fatalf("cursor %q focus %v", m.gCursor, m.focus)
	}
}

func TestFocusChainRightLeft(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m, key("right"), key("right"), key("right"), key("right"))
	if m.focus != FocusDiff {
		t.Fatalf("focus %v", m.focus)
	}
	out := drive(t, m)
	if !strings.Contains(out, "new") || !strings.Contains(out, "↑↓ scroll  ← files") {
		t.Fatalf("diff pane:\n%s", out)
	}
	drive(t, m, key("left"), key("left"), key("left"), key("left"))
	if m.focus != FocusTree {
		t.Fatalf("focus %v", m.focus)
	}
}

func TestDiffCutNotice(t *testing.T) {
	t.Parallel()
	m := cartModel(t, true)
	if out := drive(t, m, key("right"), key("right")); !strings.Contains(out, "Too big · showing the first 1,000 lines") {
		t.Fatal("cut notice missing")
	}
}

func TestMergeCommitTitle(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.focus = FocusGraph
	m.gCursor = hx("d7")
	if out := drive(t, m, key("down"), key("up")); !strings.Contains(out, "Changes · d700000 ") || !strings.Contains(out, "1 file +1 −1") {
		t.Fatalf("title missing:\n%s", lineWith(out, "Changes"))
	}
}

func TestNoWorktreeBranchGoesToTipCommit(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.choose("feature/old-report")
	out := drive(t, m, key("right"), key("right"))
	if m.gCursor != hx("o4") || m.focus != FocusDTree || !strings.Contains(out, "README.md") {
		t.Fatalf("cursor %q focus %v", m.gCursor, m.focus)
	}
}

func TestFileTreeCompactsAndOrders(t *testing.T) {
	t.Parallel()
	order, rows := fileTree([]git.FileChange{{Path: "README.md"}, {Path: "api/src/main/a/A.kt"}, {Path: "api/src/main/a/b/B.kt"}, {Path: "api/src/test/T.kt"}, {Path: "docs/x.md"}})
	var got []string
	for _, r := range rows {
		name := r.Dir
		if r.F >= 0 {
			name = order[r.F].Path
		}
		got = append(got, strings.Repeat(" ", r.Depth)+name)
	}
	// 폴더를 먼저 표시하고 하위 폴더가 하나뿐이면 한 줄로 합친다.
	want := []string{"api/src/", " main/a/", "  b/", "   api/src/main/a/b/B.kt", "  api/src/main/a/A.kt", " test/", "  api/src/test/T.kt", "docs/", " docs/x.md", "README.md"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s", strings.Join(got, "\n"))
	}
}

// TestFilesArrowsStopOnDirRows 에서는 위아래 키로 파일과 폴더 행을 이동하며 첫 파일에서 시작한다.
func TestFilesArrowsStopOnDirRows(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	out := drive(t, m, key("enter"), key("down"), key("down"), key("down"))
	if f, _ := m.wt.cur(chgSource{Key: m.wt.key}); m.focus != FocusFiles || f.Path != "src/cart/Total.kt" || !strings.Contains(out, "│ src/cart/Total.kt") {
		t.Fatalf("focus %v file %q", m.focus, f.Path)
	}
	if drive(t, m, key("up"), key("up"), key("up"), key("up")); m.wt.dir != "src/cart/" {
		t.Fatalf("↑ past the first file: cursor on %q", m.wt.dir)
	}
}
