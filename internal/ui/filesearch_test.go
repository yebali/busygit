package ui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

func TestFileSearchPreview(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("3"), key("space"))
	m.wt.fold = map[string]bool{"src/": true, "src/cart/": true}
	out := drive(t, m, keys("/CART/ca")...)
	if m.focus != FocusFiles || m.wt.fi != 1 || m.wt.dir != "" || len(m.wt.fold) != 0 || !strings.Contains(out, "1/2") || !strings.Contains(out, "src/cart/Cart.kt") {
		t.Fatalf("drive(/CART/ca) = cursor %q/%d, folds %v, want first file visible with diff\n%s", m.wt.dir, m.wt.fi, m.wt.fold, out)
	}
	raw := m.View().Content
	for _, part := range []string{fg(cMut).under().r("cart/"), fg(cErr).bold().under().r("Ca")} {
		if !strings.Contains(raw, part) {
			t.Errorf("View(/CART/ca) missing underlined segment %q", part)
		}
	}
	out = drive(t, m, key("up"))
	if !strings.Contains(out, "2/2") || !strings.HasSuffix(m.diffKey, "src/cart/CartApi.kt") || !strings.Contains(out, "1 of 4 marked") {
		t.Errorf("drive(up) = %q, want second diff and original mark\n%s", m.diffKey, out)
	}
}

func TestFileSearchCancel(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("3"))
	m.wt.fold = map[string]bool{"src/": true, "src/cart/": true}
	drive(t, m, key("/"), key("k"), key("down"), key("esc"))
	if m.wt.fi != 0 || !m.wt.fold["src/"] || !m.wt.fold["src/cart/"] || m.wt.search != nil {
		t.Errorf("drive(esc) = cursor %d, folds %v, want original file and both folds", m.wt.fi, m.wt.fold)
	}
}

func TestFileSearchAccept(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("/"), key("d"), key("enter"), key("3"), key("space"))
	branch := m.sel
	m.wt.fold = map[string]bool{"src/": true, "src/cart/": true}
	drive(t, m, key("/"), tea.PasteMsg{Content: " cart/ "}, key("down"), key("enter"))
	if m.wt.fi != 2 || m.focus != FocusFiles || len(m.wt.fold) != 0 || m.sel != branch || m.lastSearch != "d" || m.search != nil || !m.wt.marks["docs/a.md"] {
		t.Errorf("drive(/ cart/ ↓ enter) = cursor %d, focus %v, folds %v, branch %q/%q, marks %v, want CartApi.kt, %s/d and docs/a.md marked", m.wt.fi, m.focus, m.wt.fold, m.sel, m.lastSearch, m.wt.marks, branch)
	}
	drive(t, m, key("enter"))
	if m.focus != FocusDiff {
		t.Errorf("drive(enter after selection) = %v, want FocusDiff", m.focus)
	}
}

func TestFileSearchInput(t *testing.T) {
	t.Parallel()
	const path = "한글 문서/3 sadqu.kt"
	for _, tc := range []struct {
		name  string
		input []tea.Msg
	}{
		{"typed", keys(path)},
		{"partial paste", []tea.Msg{key("한"), key("글"), tea.PasteMsg{Content: " 문서/3 sadqu.kt"}}},
		{"pasted", []tea.Msg{tea.PasteMsg{Content: path + "\n"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := hereModel(t)
			m.readFiles = func(context.Context, chgSource) ([]git.FileChange, error) {
				return []git.FileChange{{Path: "a/other", Status: 'M'}, {Path: path, Status: 'R', From: "old.kt"}}, nil
			}
			drive(t, m, key("3"), key("/"))
			drive(t, m, tc.input...)
			if m.wt.search == nil || m.wt.search.q != path || m.wt.fi != 1 || len(m.wt.marks) > 0 || m.mod != nil || len(m.stageQ) != 0 {
				t.Fatalf("drive(%q) = search %+v, cursor %d, marks %v, want only second file selected", path, m.wt.search, m.wt.fi, m.wt.marks)
			}
			drive(t, m, key("down"), key("enter"), key("/"), tea.PasteMsg{Content: "old.kt"})
			if len(m.wt.search.hits) != 0 {
				t.Errorf("searchHits(old.kt) = %v, want no rename source", m.wt.search.hits)
			}
			drive(t, m, key("enter"))
			if m.wt.lastSearch != path || m.wt.fi != 1 {
				t.Errorf("drive(no match enter) = %q, %d, want %q, 1", m.wt.lastSearch, m.wt.fi, path)
			}
		})
	}
}

func TestFileSearchRefresh(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	drive(t, m, key("3"), key("down"), key("down"), key("/"), key("k"), key("down"))
	l := &m.wt
	a, b, c := l.files[0], l.files[1], l.files[2]
	l.load(l.key, l.gen, []git.FileChange{b, c})
	if l.fi != 0 || len(l.search.hits) != 2 {
		t.Errorf("load(remove first) = %d, hits %v, want CartApi.kt at 0 of 2", l.fi, l.search.hits)
	}
	l.load(l.key, l.gen, []git.FileChange{a, c})
	if l.fi != 0 || l.files[l.fi].Path != a.Path {
		t.Errorf("load(remove current) = %d, want first remaining hit", l.fi)
	}
	out := drive(t, m, key("z"), key("down"))
	if l.fi != 1 || !strings.Contains(out, "No file matches 'kz'") {
		t.Errorf("drive(kz ↓) = %d, want original Total.kt and no matches\n%s", l.fi, out)
	}
	drive(t, m, key("backspace"))
	if l.fi != 0 {
		t.Errorf("drive(backspace) = %d, want first result", l.fi)
	}
	drive(t, m, key("backspace"))
	if l.fi != 1 || len(l.search.hits) > 0 {
		t.Errorf("drive(clear) = %d, hits %v, want original position without hits", l.fi, l.search.hits)
	}
	l.load(l.key, l.gen, nil)
	if l.search != nil {
		t.Errorf("load(empty) = %+v, want closed search", l.search)
	}
}

func TestFileSearchFoldsAndVim(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	drive(t, m, key("3"), key("up"), key("enter"))
	m.wt.fold["src/"] = true
	m.sizes.Vim = true
	drive(t, m, key("/"), key("."), key("down"))
	if !m.wt.fold["docs/"] || m.wt.fold["src/"] || m.wt.fi != 1 {
		t.Errorf("drive(/. ↓) = folds %v, cursor %d, want only src/ open at Cart.kt", m.wt.fold, m.wt.fi)
	}
	drive(t, m, key("esc"))
	if m.wt.dir != "docs/" || len(m.wt.fold) != 2 {
		t.Errorf("drive(esc) = %q %v, want docs/ and two folds", m.wt.dir, m.wt.fold)
	}
	drive(t, m, key("/"), key("k"), key("enter"), key("V"), key("n"))
	if m.wt.fi != 2 || m.vim.list != nil || len(m.wt.marks) != 1 || !m.wt.marks["src/cart/Cart.kt"] {
		t.Errorf("drive(V n) = cursor %d, marks %v, want CartApi.kt and only Cart.kt marked", m.wt.fi, m.wt.marks)
	}
	drive(t, m, key("n"), key("N"), key("V"), key("/"), key("j"), key("esc"))
	if m.wt.fi != 2 || m.vim.list != nil || m.wt.lastSearch != "k" {
		t.Errorf("drive(n N V /j esc) = cursor %d, history %q, want 2, k and range ended", m.wt.fi, m.wt.lastSearch)
	}
	drive(t, m, key("j"), key("N"))
	if m.wt.fi != 2 {
		t.Errorf("drive(N from main.go) = %d, want 2", m.wt.fi)
	}
}

func TestFileSearchPaletteAndClick(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	out := drive(t, m, key("3"), key(":"), tea.PasteMsg{Content: "파일 검색"})
	if !strings.Contains(out, "Search files") {
		t.Fatalf("drive(:파일 검색) = %s, want Search files", out)
	}
	out = drive(t, m, key("enter"), key("k"), tea.WindowSizeMsg{Width: 72, Height: 24})
	if m.wt.search == nil || !strings.Contains(out, "1/3") {
		t.Fatalf("drive(palette enter k) = %s, want file query with 1/3", out)
	}
	out = drive(t, m, key("down"), key("enter"))
	y := slices.IndexFunc(paneLines(out, m.p.Files), func(s string) bool { return strings.Contains(s, "Total.kt") })
	if y < 0 {
		t.Fatalf("drive(enter) = %s, want Total.kt visible", out)
	}
	drive(t, m, tea.MouseClickMsg{X: m.p.Files.X + 4, Y: m.p.Files.Y + y, Button: tea.MouseLeft})
	if m.wt.fi != 2 || !strings.HasSuffix(m.diffKey, "Total.kt") {
		t.Errorf("click(Total.kt) = %d %q, want 2 and Total.kt diff", m.wt.fi, m.diffKey)
	}
}

func FuzzFileSearchHighlight(f *testing.F) {
	f.Add("K/한글", "k/한")
	f.Add("src/cart/Cart.kt", "CART/ca")
	f.Add("한글 문서/3 sadqu.kt", "3 sad")
	f.Add("file", "")
	f.Fuzz(func(t *testing.T, path, q string) {
		if !utf8.ValidString(path) || strings.IndexFunc(path, unicode.IsControl) >= 0 {
			t.Skip()
		}
		got := findSpan(path, q).paint(path, fg(cFg), fg(cFg).under())
		if ansi.Strip(got) != path {
			t.Errorf("paint(%q, %q) = %q, want unchanged path", path, q, ansi.Strip(got))
		}
	})
}

func TestFileSearchTabSwitch(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	m.tabs = append(m.tabs, hereModel(t).tabState)
	drive(t, m, key("3"), key("/"), key("t"), key("enter"), key("/"), key("a"), key("down"))
	m.switchTo(1)
	if m.wt.search != nil || m.wt.lastSearch != "" {
		t.Errorf("switchTo(1) = %+v, %q, want no search history", m.wt.search, m.wt.lastSearch)
	}
	m.switchTo(0)
	if m.wt.fi != 0 || m.wt.search != nil || m.wt.lastSearch != "t" {
		t.Errorf("switchTo(0) = cursor %d, %+v, %q, want 0, closed, t", m.wt.fi, m.wt.search, m.wt.lastSearch)
	}
}

func TestFileSearchStageOnlyMarked(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "pkg/a.txt", "new\n")
	r.Write(r.Dir, "pkg/b.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	drive(t, m, key("3"), key("space"), key("/"), key("b"), key("enter"), key("s"))
	if got, want := r.Git("status", "--porcelain", "-uall"), " M f1.txt\nA  pkg/a.txt\n?? pkg/b.txt"; got != want {
		t.Errorf("git status after search then stage = %q, want %q", got, want)
	}
}

func TestFileSearchWhileLoading(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	m.Update(key("3"))
	drive(t, m, key("/"), key("a"))
	l := &m.wt
	drive(t, m, changesMsg{tab: m.tabState, list: l, key: l.want, gen: l.wantGen, files: []git.FileChange{{Path: "b.go", Status: 'M'}, {Path: "za.go", Status: 'M'}}})
	if l.search == nil || l.search.q != "a" || l.fi != 1 {
		t.Fatalf("applyChanges(/a) = %+v, cursor %d, want active query a and za.go", l.search, l.fi)
	}
	drive(t, m, key("left"))
	if l.search != nil || l.fi != 0 || m.focus != FocusTree {
		t.Errorf("drive(left) = %+v, cursor %d focus %d, want closed search, cursor 0 and branches", l.search, l.fi, m.focus)
	}
}

func clickCommit(t *testing.T, m *Model, hash string) {
	t.Helper()
	out := drive(t, m)
	g := m.p.Graph
	y := slices.IndexFunc(paneLines(out, g), func(line string) bool { return strings.Contains(line, short(hash)) })
	if y < 0 {
		t.Fatalf("renderGraph() = %s, want visible commit %q", out, hash)
	}
	drive(t, m, tea.MouseClickMsg{X: g.X + g.W - 4, Y: g.Y + y, Button: tea.MouseLeft})
	if m.focus != FocusGraph || m.gCursor != hash {
		t.Fatalf("clickCommit(%q) = %v %q, want FocusGraph at requested commit", hash, m.focus, m.gCursor)
	}
}

func TestFileSearchFromCommit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys []tea.Msg
		from Focus
	}{
		{"commit", nil, FocusGraph},
		{"tree", []tea.Msg{key("enter")}, FocusDTree},
		{"diff", []tea.Msg{key("5")}, FocusDiff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := hereModel(t)
			nestedFiles(m)
			drive(t, m, key("3"), key("/"), key("k"), key("enter"), key("space"))
			clickCommit(t, m, hx("d7"))
			drive(t, m, tc.keys...)
			before := m.sel
			out := drive(t, m, key("/"), tea.PasteMsg{Content: "TXT"})
			diff := strings.Join(paneLines(out, m.p.DiffB), "\n")
			if m.focus != FocusDTree || !strings.Contains(diff, "/ TXT") || !strings.Contains(diff, "1/1") || !strings.HasSuffix(m.diffKey, "z.txt") {
				t.Fatalf("drive(%s /TXT) = focus %v diff %q, want file search in pane 5 on z.txt\n%s", tc.name, m.focus, m.diffKey, diff)
			}
			if m.wt.search != nil || m.wt.fi != 1 || m.wt.lastSearch != "k" || !m.wt.marks["src/cart/Cart.kt"] || m.sel != before || m.gCursor != hx("d7") {
				t.Errorf("drive(%s /TXT) = %d %q %v %q %q, want unchanged Files, branch and commit", tc.name, m.wt.fi, m.wt.lastSearch, m.wt.marks, m.sel, m.gCursor)
			}
			drive(t, m, key("esc"))
			if m.focus != tc.from || m.pick.search != nil || !strings.HasSuffix(m.diffKey, "docs/b.md") {
				t.Errorf("drive(esc) = focus %v diff %q, want %v and docs/b.md", m.focus, m.diffKey, tc.from)
			}
		})
	}
}

func TestFileSearchInCommitTree(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	clickCommit(t, m, hx("d7"))
	drive(t, m, key("enter"), key("up"), key("enter"))
	m.sizes.Vim = true
	out := drive(t, m, key("/"), key("."))
	if !strings.Contains(out, "1/2") || m.pick.fold["docs/"] || m.pick.dir != "" {
		t.Fatalf("drive(/.) = %v %q, want docs/b.md visible as 1/2\n%s", m.pick.fold, m.pick.dir, out)
	}
	drive(t, m, key("down"), key("enter"))
	if m.focus != FocusDTree || m.pick.fi != 1 || !m.pick.fold["docs/"] || m.pick.lastSearch != "." {
		t.Errorf("drive(down enter) = %v %d %v %q, want z.txt with docs/ folded and query .", m.focus, m.pick.fi, m.pick.fold, m.pick.lastSearch)
	}
	drive(t, m, key("enter"), key("n"))
	if m.focus != FocusDTree || !strings.HasSuffix(m.diffKey, "docs/b.md") {
		t.Errorf("drive(enter n) = %v %q, want docs/b.md in pane 5", m.focus, m.diffKey)
	}
	drive(t, m, key("N"), key("/"), key("d"), key("s"), key("u"), key("space"), key("q"), key("esc"))
	if m.mod != nil || m.pick.fi != 1 || len(m.stageQ) > 0 || m.pick.lastSearch != "." {
		t.Errorf("drive(N /dsu q esc) = %d %q, want no file operation and z.txt selected", m.pick.fi, m.pick.lastSearch)
	}
}

func TestFileSearchCommitLoading(t *testing.T) {
	t.Parallel()
	m := hereModel(t)
	nestedFiles(m)
	clickCommit(t, m, hx("d7"))
	m.Update(key("down"))
	drive(t, m, key("/"), tea.PasteMsg{Content: "z.txt"})
	l := &m.pick
	if l.search == nil || l.want == l.key || len(l.search.hits) > 0 {
		t.Fatalf("drive(/z.txt while loading) = %+v key %q pending %q, want no previous hits", l.search, l.key, l.want)
	}
	drive(t, m, changesMsg{tab: m.tabState, list: l, key: l.want, gen: l.wantGen, files: []git.FileChange{{Path: "a.md", Status: 'M'}, {Path: "new-z.txt", Status: 'A'}}})
	if l.search == nil || l.fi != 1 || !strings.HasSuffix(m.diffKey, "new-z.txt") {
		t.Errorf("applyChanges(/z.txt) = %+v %q, want new-z.txt in new commit", l.search, m.diffKey)
	}
	drive(t, m, key("esc"))
	if l.fi != 0 || m.focus != FocusGraph || !strings.HasSuffix(m.diffKey, "a.md") {
		t.Errorf("drive(esc) = %d %v %q, want new commit's original a.md and graph focus", l.fi, m.focus, m.diffKey)
	}
}
