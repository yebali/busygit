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

func TestChangesFollowTreeSelection(t *testing.T) {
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

func TestChangesNoWorktree(t *testing.T) {
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.choose("feature/old-report")
	if out := drive(t, m); !strings.Contains(out, "No worktree, so no uncommitted changes") {
		t.Fatal("missing no-worktree text")
	}
}

func TestArrowRightGoesToWIPRow(t *testing.T) {
	m := cartModel(t, false)
	drive(t, m, key("right"), key("right"))
	if m.gCursor != "~feature/cart" || m.focus != FocusFiles {
		t.Fatalf("cursor %q focus %v", m.gCursor, m.focus)
	}
}

func TestFocusChainRightLeft(t *testing.T) {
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
	m := cartModel(t, true)
	if out := drive(t, m, key("right"), key("right")); !strings.Contains(out, "Too big · showing the first 1,000 lines") {
		t.Fatal("cut notice missing")
	}
}

func TestMergeCommitTitle(t *testing.T) {
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.focus = FocusGraph
	m.gCursor = hx("d7")
	if out := drive(t, m, key("down"), key("up")); !strings.Contains(out, "Changes · d700000 ") || !strings.Contains(out, "1 file +1 −1") {
		t.Fatalf("title missing:\n%s", lineWith(out, "Changes"))
	}
}

func TestNoWorktreeBranchGoesToTipCommit(t *testing.T) {
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, false)
	m.choose("feature/old-report")
	out := drive(t, m, key("right"), key("right"))
	if m.gCursor != hx("o4") || m.focus != FocusFiles || !strings.Contains(out, "README.md") {
		t.Fatalf("cursor %q focus %v", m.gCursor, m.focus)
	}
}

func TestFileTreeCompactsAndOrders(t *testing.T) {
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

// ↑↓ skip folder lines and move over files only.
func TestFilesArrowsSkipDirRows(t *testing.T) {
	m := cartModel(t, false)
	out := drive(t, m, key("enter"), key("down"), key("down"), key("down"))
	if f, _ := m.curFile(chgSource{Key: m.filesKey}); m.focus != FocusFiles || f.Path != "src/cart/Total.kt" || !strings.Contains(out, "─ 5 Total.kt ") {
		t.Fatalf("focus %v file %q", m.focus, f.Path)
	}
}
