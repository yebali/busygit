package ui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

func TestFileSearchLateCommitResult(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	clickCommit(t, m, hx("d7"))
	m.Update(key("down"))
	late := changesMsg{tab: m.tabState, list: &m.pick, key: m.pick.want, gen: m.pick.wantGen, files: []git.FileChange{{Path: "delayed.txt", Status: 'A'}}}
	if late.key == "" || late.key == hx("d7") {
		t.Fatalf("down from d7 requested %q, want another commit", late.key)
	}
	drive(t, m, key("up"), key("/"), key("z"), late)
	if m.pick.search == nil || m.pick.search.q != "z" || m.pick.key != hx("d7") || !strings.HasSuffix(m.diffKey, "z.txt") {
		t.Errorf("drive(d7 → next → d7 /z, late response) = search %+v, key %q, diff %q, want d7 /z on z.txt", m.pick.search, m.pick.key, m.diffKey)
	}
}

func TestFileSearchLateDiff(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	fakeChanges(m, true)
	drive(t, m, key("3"), key("enter"), key("down"), key("down"), key("/"))
	m.Update(key("p"))
	late := diffMsg{tab: m.tabState, key: m.diffWant, gen: m.diffWantGen}
	if !strings.HasSuffix(late.key, "CartApi.kt") {
		t.Fatalf("drive(/p) requested %q, want CartApi.kt", late.key)
	}
	drive(t, m, key("esc"), late)
	if m.focus != FocusDiff || m.dTop != 2 || !strings.HasSuffix(m.diffKey, "Cart.kt") {
		t.Errorf("drive(/p esc, late diff) = focus %d scroll %d diff %q, want original Cart.kt at 2", m.focus, m.dTop, m.diffKey)
	}
}

func TestFileSearchCancelDiffScroll(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	fakeChanges(m, true)
	drive(t, m, key("3"), key("enter"), key("down"), key("down"), key("/"), key("p"))
	drive(t, m, key("esc"))
	if m.focus != FocusDiff || m.dTop != 2 || !strings.HasSuffix(m.diffKey, "Cart.kt") {
		t.Errorf("drive(diff scrolled 2 /p esc) = focus %d scroll %d diff %q, want Cart.kt at 2", m.focus, m.dTop, m.diffKey)
	}
}

func TestFileSearchClickPreview(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	clickCommit(t, m, hx("d7"))
	drive(t, m, key("enter"), key("up"), key("/"), key("z"))
	_, dr := m.diffRects(m.p.DiffB)
	drive(t, m, tea.MouseClickMsg{X: dr.X + 3, Y: dr.Y + 1, Button: tea.MouseLeft})
	if m.focus != FocusDiff || m.pick.dir != "" || m.pick.fi != 1 || m.pick.search != nil || !strings.HasSuffix(m.diffKey, "z.txt") {
		t.Errorf("click preview(z.txt) = focus %d dir %q file %d search %+v diff %q, want z.txt open", m.focus, m.pick.dir, m.pick.fi, m.pick.search, m.diffKey)
	}
}

func TestFileSearchResize(t *testing.T) {
	t.Parallel()
	for _, pane := range []string{"3", "5"} {
		t.Run(pane, func(t *testing.T) {
			t.Parallel()
			m := hereModel(t)
			nestedFiles(m)
			query := "main"
			if pane == "5" {
				clickCommit(t, m, hx("d7"))
				query = "z"
			}
			drive(t, m, key(pane), key("/"), tea.PasteMsg{Content: query})
			for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 79, Height: 17}, {Width: 80, Height: 12}, {Width: 160, Height: 50}} {
				out := drive(t, m, size)
				l, r := &m.wt, m.p.Files
				if pane == "5" {
					l, r = &m.pick, m.p.DiffB
				}
				if at := l.curRow(l.shownRows()) - l.top; at < 0 || at >= r.H-3 {
					t.Errorf("resize(%dx%d) = hit row %d, want visible in %d rows", size.Width, size.Height, at, r.H-3)
				}
				for _, line := range strings.Split(out, "\n") {
					if w := ansi.StringWidth(line); w != size.Width {
						t.Errorf("resize(%dx%d) = line width %d, want %d", size.Width, size.Height, w, size.Width)
					}
				}
			}
		})
	}
}

func TestFileSearchPendingPreview(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	drive(t, m, key("3"))
	m.diff.Binary = true
	m.Update(key("/"))
	m.Update(key("p"))
	diff := strings.Join(paneLines(ansi.Strip(m.View().Content), m.p.DiffB), "\n")
	if !strings.Contains(diff, "CartApi.kt") || strings.Contains(diff, "Binary file") {
		t.Errorf("View(/p pending) = %q, want CartApi.kt without previous file metadata", diff)
	}
}

func TestFileSearchResizeThenCancel(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("3"), key("/"), key("g"), key("enter"))
	drive(t, m, key("/"), key("m"), tea.WindowSizeMsg{Width: 40, Height: 12})
	drive(t, m, key("esc"))
	if at := m.wt.curRow(m.wt.shownRows()) - m.wt.top; at < 0 || at >= m.p.Files.H-2 {
		t.Errorf("drive(resize to 40x12 esc) = cursor row %d, want original file visible within %d rows", at, m.p.Files.H-2)
	}
}

func TestFileSearchEmptyCommit(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	m.readFiles = func(ctx context.Context, src chgSource) ([]git.FileChange, error) { return nil, nil }
	clickCommit(t, m, hx("d7"))
	drive(t, m, key("/"))
	if m.focus != FocusGraph || m.searchingFiles() != nil || m.t == nil || m.p.DiffB.H > 0 {
		t.Errorf("drive(empty commit /) = focus %d, search %p, toast %v, diff height %d, want graph with notice and no search", m.focus, m.searchingFiles(), m.t, m.p.DiffB.H)
	}
}

func TestFileSearchVimFromFolder(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("3"), key("up"))
	m.sizes.Vim = true
	drive(t, m, key("n"))
	if m.wt.dir != "docs/" {
		t.Errorf("drive(n without history) = %q, want docs/", m.wt.dir)
	}
	drive(t, m, key("/"), key("."), key("enter"), key("k"), key("enter"), key("n"))
	if m.wt.dir != "" || m.wt.fi != 0 || m.wt.fold["docs/"] {
		t.Errorf("drive(n on folded docs/) = %q %d %v, want docs/a.md visible", m.wt.dir, m.wt.fi, m.wt.fold)
	}
	drive(t, m, key("k"), key("N"))
	if !strings.HasSuffix(m.diffKey, "src/main.go") {
		t.Errorf("drive(N on first folder) = %q, want wrap to src/main.go", m.diffKey)
	}
}

func TestFileSearchLongQuery(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	clickCommit(t, m, hx("d7"))
	q := strings.Repeat("긴경로/", 25) + "z.txt"
	out := drive(t, m, tea.WindowSizeMsg{Width: 80, Height: 20}, key("/"), tea.PasteMsg{Content: q})
	tree, _ := m.diffRects(m.p.DiffB)
	line := ansi.Cut(strings.Split(out, "\n")[tree.Y], tree.X, tree.X+tree.W)
	if m.pick.search == nil || m.pick.search.q != q || !strings.Contains(line, "0/0") || !strings.Contains(line, "txt") || ansi.StringWidth(line) != tree.W {
		t.Errorf("drive(long path) = %q at width %d, want visible suffix, 0/0 and unchanged input", line, tree.W)
	}
}
