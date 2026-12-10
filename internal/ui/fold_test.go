package ui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// nestedFiles plugs in uncommitted files in nested folders (rows: docs/ a.md · src/ cart/ Cart.kt CartApi.kt · main.go), and docs/b.md and z.txt for any commit.
func nestedFiles(m *Model) {
	m.readFiles = func(_ context.Context, src chgSource) ([]git.FileChange, error) {
		if src.Hash == "" {
			return []git.FileChange{
				{Path: "docs/a.md", Status: 'M', Add: 1, Del: 1},
				{Path: "src/cart/Cart.kt", Status: 'M', Add: 4, Del: 1},
				{Path: "src/cart/CartApi.kt", Status: 'M', Add: 2, Del: 2},
				{Path: "src/main.go", Status: 'A', Add: 12, Untracked: true},
			}, nil
		}
		return []git.FileChange{{Path: "docs/b.md", Status: 'M', Add: 1}, {Path: "z.txt", Status: 'M', Add: 1}}, nil
	}
	m.readDiff = func(context.Context, chgSource, git.FileChange) (git.FileDiff, error) {
		return git.ParseDiff("@@ -1 +1 @@\n-old\n+new\n"), nil
	}
}

// ↑↓ stop on folder rows too; enter there folds or opens the folder, → only opens it, and a folded folder counts the files it hides.
func TestFilesFoldFolder(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	out := drive(t, m, key("enter"), key("up"))
	if m.focus != FocusFiles || m.wt.dir != "docs/" || !strings.Contains(out, "enter fold folder") || !strings.Contains(out, "1 file +1 −1") {
		t.Fatalf("focus %v cursor on %q\n%s", m.focus, m.wt.dir, out)
	}
	out = drive(t, m, key("enter"))
	if !strings.Contains(out, "▸ docs/") || strings.Contains(out, "a.md") || !strings.Contains(out, "enter open folder") {
		t.Fatalf("docs/ not folded:\n%s", out)
	}
	out = drive(t, m, key("down"), key("enter"))
	if m.wt.dir != "src/" || !strings.Contains(lineWith(out, "▸ src/"), "3 files") || strings.Contains(out, "Cart.kt") || len(m.wt.shownRows()) != 2 {
		t.Fatalf("src/ not folded (cursor on %q):\n%s", m.wt.dir, out)
	}
	if out = drive(t, m, key("right")); !strings.Contains(out, "▾ src/") || !strings.Contains(out, "Cart.kt") {
		t.Fatalf("→ did not open src/:\n%s", out)
	}
	if drive(t, m, key("right")); !m.wt.fold["docs/"] || m.wt.fold["src/"] || m.wt.dir != "src/" || m.focus != FocusFiles { // → on an open folder does nothing
		t.Fatalf("→ on an open folder: folds %v cursor %q focus %v", m.wt.fold, m.wt.dir, m.focus)
	}
	out = drive(t, m, key("down"), key("enter"), key("down"))
	if m.wt.dir != "" || m.wt.files[m.wt.fi].Path != "src/main.go" || !strings.Contains(lineWith(out, "▸ cart/"), "2 files") || !strings.Contains(out, "new") {
		t.Fatalf("cursor %q file %s\n%s", m.wt.dir, m.wt.files[m.wt.fi].Path, out)
	}
}

// In the Diff pane's tree, folds stay from one commit's files to the next; a cursor that would land in a folded folder lands on its row instead, and a folder row has no diff.
func TestDiffTreeFoldsStayAcrossCommits(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	nestedFiles(m)
	m.focus = FocusGraph
	m.gCursor = hx("d7")
	out := drive(t, m, key("down"), key("up"), key("enter"), key("up"), key("enter")) // fold docs/ in d7's files
	if m.focus != FocusDTree || !m.pick.fold["docs/"] || !strings.Contains(out, "▸ docs/") {
		t.Fatalf("focus %v folds %v\n%s", m.focus, m.pick.fold, out)
	}
	at := m.pick.key
	out = drive(t, m, key("left"), key("down"), key("enter"), key("5"))
	if m.pick.key == at || m.pick.dir != "docs/" || m.focus != FocusDTree || !strings.Contains(lineWith(out, "▸ docs/"), "1 file") || !strings.Contains(out, "z.txt") {
		t.Fatalf("next commit %s: cursor %q focus %v\n%s", m.pick.key, m.pick.dir, m.focus, out)
	}
	if out = drive(t, m, key("down")); m.pick.files[m.pick.fi].Path != "z.txt" || !strings.Contains(out, "new") {
		t.Fatalf("file %s\n%s", m.pick.files[m.pick.fi].Path, out)
	}
}

// A click on a folder row folds it, and a second click opens it.
func TestClickFoldsFolder(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	out := drive(t, m, key("enter"))
	y := slices.IndexFunc(paneLines(out, m.p.Files), func(l string) bool { return strings.Contains(l, "▾ src/") })
	if y < 0 {
		t.Fatalf("no src/ row\n%s", out)
	}
	x, y := m.p.Files.X+4, m.p.Files.Y+y
	if out := drive(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); m.wt.dir != "src/" || !m.wt.fold["src/"] || !strings.Contains(out, "▸ src/") {
		t.Fatalf("cursor %q folds %v\n%s", m.wt.dir, m.wt.fold, out)
	}
	if drive(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}); m.wt.fold["src/"] {
		t.Fatal("second click kept src/ folded")
	}
}

// On a folder row, space marks its files and s stages them all.
func TestStageFolder(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "pkg/a.txt", "new\n")
	r.Write(r.Dir, "pkg/b.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	if out := drive(t, m, key("enter"), key("up"), key("space")); m.wt.dir != "pkg/" || !strings.Contains(out, "2 of 3 marked") {
		t.Fatalf("cursor %q\n%s", m.wt.dir, out)
	}
	if drive(t, m, key("space")); len(m.wt.marks) != 0 {
		t.Fatalf("space again keeps marks %v", m.wt.marks)
	}
	drive(t, m, key("s"))
	if st := r.Git("status", "--porcelain"); st != " M f1.txt\nA  pkg/a.txt\nA  pkg/b.txt" {
		t.Fatalf("status %q", st)
	}
}
