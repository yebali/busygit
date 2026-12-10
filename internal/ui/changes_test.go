package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

// fakeChanges plugs in a fake change reader: 3 files in the feature/cart worktree, 1 file per commit.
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

// hereDirty gives develop, the ✓ branch of the fake repository, 3 uncommitted files (the fake reader lists the same files for every worktree), so the Files pane lists them.
func hereDirty(m *Model) { m.d.Snap.Get("develop").WT.Dirty = 3 }

// hereModel is a model on develop with 3 uncommitted files, so the Files pane lists them.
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
	// Files not staged, changed or new, are red as in git status; no tag names their state.
	raw := m.View().Content
	if !strings.Contains(raw, fg(cErr).r("CartApi.kt")) || !strings.Contains(raw, fg(cErr).r("Total.kt")) || strings.Contains(out, "untracked") {
		t.Errorf("file colors:\n%s", out)
	}
}

// A branch with no worktree has no uncommitted changes: 5 says so, and the Files pane keeps listing this folder's.
func TestChangesNoWorktree(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.choose("feature/old-report")
	if out := drive(t, m, key("5")); !strings.Contains(out, "No worktree, so no uncommitted changes") || !strings.Contains(out, "Uncommitted · develop") || m.focus != FocusTree {
		t.Fatalf("focus %v\n%s", m.focus, out)
	}
}

// The Files pane lists only the uncommitted changes of this folder (the ✓ branch); another branch's changes and a commit's files go to the Diff pane's tree.
func TestFilesPaneListsOnlyHere(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false) // develop (✓) is clean, feature/cart has 3 uncommitted files in its own worktree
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

// Coming from the Files pane, the Diff pane shows only the diff (the Files pane is its tree, with the same cursor); ← steps back out through the Files pane.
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

// paneLines is the lines of the drawn screen out inside r.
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
	// folders first; a folder with a single child folder is joined into one line
	want := []string{"api/src/", " main/a/", "  b/", "   api/src/main/a/b/B.kt", "  api/src/main/a/A.kt", " test/", "  api/src/test/T.kt", "docs/", " docs/x.md", "README.md"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s", strings.Join(got, "\n"))
	}
}

// ↑↓ move over the file rows and the folder rows; the cursor starts on the first file.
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
