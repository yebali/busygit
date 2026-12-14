package ui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// nestedFiles 는 중첩 폴더에 미커밋 파일을 두고 모든 커밋에 docs/b.md와 z.txt를 제공한다.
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

// TestFilesFoldFolder 에서는 폴더 행에서도 커서가 멈춘다. Enter는 접힘을 전환하고 오른쪽 키는 펼치기만 한다. 접으면 숨긴 파일 수를 표시한다.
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
	checkReopenedFolder(t, m)
}

// TestDiffTreeFoldsStayAcrossCommits 에서는 커밋을 이동해도 접힘은 유지된다. 접힌 폴더 안으로 갈 커서는 폴더에 머물며 변경 내용은 없다.
func TestDiffTreeFoldsStayAcrossCommits(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	nestedFiles(m)
	m.focus = FocusGraph
	m.gCursor = hx("d7")
	out := drive(t, m, key("down"), key("up"), key("enter"), key("up"), key("enter")) // d7의 docs/ 폴더를 접는다.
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

// TestClickFoldsFolder 에서는 폴더 행을 클릭하면 접히고 다시 클릭하면 펼쳐진다.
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

// TestStageFolder 에서는 폴더에서 공백은 내부 파일을 표시하고 s는 모두 스테이징한다.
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

func checkReopenedFolder(t *testing.T, m *Model) {
	t.Helper()
	var out string
	if out = drive(t, m, key("right")); !strings.Contains(out, "▾ src/") || !strings.Contains(out, "Cart.kt") {
		t.Fatalf("→ did not open src/:\n%s", out)
	}
	if drive(t, m, key("right")); !m.wt.fold["docs/"] || m.wt.fold["src/"] || m.wt.dir != "src/" || m.focus != FocusFiles { // 열린 폴더에서 오른쪽 키는 무시한다.
		t.Fatalf("→ on an open folder: folds %v cursor %q focus %v", m.wt.fold, m.wt.dir, m.focus)
	}
	out = drive(t, m, key("down"), key("enter"), key("down"))
	if m.wt.dir != "" || m.wt.files[m.wt.fi].Path != "src/main.go" || !strings.Contains(lineWith(out, "▸ cart/"), "2 files") || !strings.Contains(out, "new") {
		t.Fatalf("cursor %q file %s\n%s", m.wt.dir, m.wt.files[m.wt.fi].Path, out)
	}
}
