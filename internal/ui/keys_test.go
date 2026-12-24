package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestKeyHintsFollowPane 에서는 키 안내는 초점 창의 키를 시작 기호와 q 사이에 표시한다.
func TestKeyHintsFollowPane(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	for _, c := range []struct {
		focus     Focus
		tags      bool
		has, nots []string
	}{
		{FocusWD, false, []string{"enter open project", "{ } switch tab", "x close tab"}, []string{"checkout", "push"}},
		{FocusTree, false, []string{"space checkout", "[ ] tags", "p pull", "d delete", "y copy path", "c copy name"}, []string{"switch tab", "scroll", "discard"}},
		{FocusTree, true, []string{"[ ] branches", "/ search", "c copy name", "f fetch"}, []string{"checkout", "push"}},
		{FocusGraph, false, []string{"← branches", "enter files", "c copy ID", "space checkout", "m merge"}, []string{"delete", "copy path"}},
		{FocusDiff, false, []string{"↑↓ scroll  ← files"}, []string{"checkout", "fetch", "discard"}},
	} {
		if m.focus = c.focus; m.tagView != c.tags {
			m.switchView()
		}
		line := ansi.Strip(m.renderKeys(0, 1<<10)) // 모든 항목을 표시할 수 있는 너비의 실제 출력
		for _, s := range append([]string{": commands", "? all keys", "q quit"}, c.has...) {
			if !strings.Contains(line, s) {
				t.Errorf("focus %v tags %v: missing %q in %q", c.focus, c.tags, s, line)
			}
		}
		for _, s := range c.nots {
			if strings.Contains(line, s) {
				t.Errorf("focus %v tags %v: has %q in %q", c.focus, c.tags, s, line)
			}
		}
	}
}

func TestKeyHintsVim(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	m.focus = FocusTree
	line := strings.TrimSpace(ansi.Strip(m.renderKeys(0, 1<<10)))
	for _, s := range []string{"jkl move", "dd delete", "yy copy path"} {
		if !strings.Contains(line, s) {
			t.Errorf("Branches: missing %q in %q", s, line)
		}
	}
	if !strings.HasSuffix(line, "VIM") || strings.Contains(line, "↑↓") {
		t.Errorf("Branches: %q", line)
	}
	c := vimCart(t, false)
	line = ansi.Strip(c.renderKeys(0, 1<<10))
	for _, s := range []string{"V range", "dd discard", "jk move  h branches"} {
		if !strings.Contains(line, s) {
			t.Errorf("Files: missing %q in %q", s, line)
		}
	}
	c.focus = FocusDTree // 변경 내용 창의 트리에서도 같은 목록을 쓴다.
	if line := ansi.Strip(c.renderKeys(0, 1<<10)); !strings.Contains(line, "V range") {
		t.Errorf("diff tree: missing \"V range\" in %q", line)
	}
	off := vimModel(t, false)
	if line := ansi.Strip(off.renderKeys(0, 1<<10)); strings.Contains(line, "VIM") || strings.Contains(line, "dd ") {
		t.Errorf("off: %q", line)
	}
}

func TestKeyHintsPending(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	m.focus = FocusTree
	drive(t, m, key("5"), key("d"))
	if line := strings.TrimSpace(ansi.Strip(m.renderKeys(0, 1<<10))); !strings.HasSuffix(line, "5d") {
		t.Errorf("pending: %q", line)
	}
	c := vimCart(t, false)
	drive(t, c, key("V"))
	if line := strings.TrimSpace(ansi.Strip(c.renderKeys(0, 1<<10))); !strings.HasSuffix(line, "-- RANGE --") {
		t.Errorf("range: %q", line)
	}
	// 좁으면 표시를 유지하고 안내를 줄인다.
	if line := strings.TrimSpace(ansi.Strip(m.renderKeys(0, 40))); !strings.HasSuffix(line, "5d") {
		t.Errorf("narrow pending: %q", line)
	}
}

func TestKeyHintClickVim(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	deletable(t, m)
	m.hits = nil
	line := ansi.Strip(m.renderKeys(0, 1<<10))
	x := strings.Index(line, "dd delete")
	if x < 0 {
		t.Fatalf("no dd hint in %q", line)
	}
	x = len([]rune(line[:x]))
	drive(t, m, tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("click dd delete: %T", m.mod)
	}
}

func TestCopyIDHintAfterKeyboardSelection(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	var got string
	m.copyText = func(s string) error { got = s; return nil }
	out := drive(t, m, key("4"), key("down"))
	line := strings.Split(out, "\n")[m.h-1]
	before, _, ok := strings.Cut(line, "c copy ID")
	if !ok {
		t.Fatalf("missing commit copy shortcut in %q", line)
	}
	drive(t, m, tea.MouseClickMsg{X: ansi.StringWidth(before), Y: m.h - 1, Button: tea.MouseLeft})
	if got != hx("d8") {
		t.Errorf("click copy ID = %q, want %q", got, hx("d8"))
	}
}

func TestCtrlCStillQuits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		focus  Focus
		busy   string
		before string
	}{
		{"folder pane", FocusWD, "", ""},
		{"files pane", FocusFiles, "", ""},
		{"diff tree", FocusDTree, "", ""},
		{"diff pane", FocusDiff, "", ""},
		{"searching branches", FocusTree, "", "/"},
		{"dialog with a text field over the branches", FocusTree, "", "?"},
		{"dialog without a text field over the branches", FocusTree, "", "B"},
		{"after q in the branches during an operation", FocusTree, "Rebasing", "q"},
		{"after q in the commits during an operation", FocusGraph, "Rebasing", "q"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 160, 50)
			m.choose("feature/old-report")
			m.focus, m.busyOp = tc.focus, tc.busy
			m.copyText = func(s string) error { t.Fatalf("unexpected clipboard write %q", s); return nil }
			drive(t, m, append(keys(tc.before), key("ctrl+c"))...)
			if !m.stopped() {
				t.Error("Ctrl+C did not quit")
			}
		})
	}
}

func TestHelpVimRows(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	keysOf := func() []string {
		var ks []string
		for _, r := range (&help{}).rows(m) {
			ks = append(ks, r[0])
		}
		return ks
	}
	ks := strings.Join(keysOf(), "|")
	for _, want := range []string{"|dd|", "|yy|", "gg  G", "ctrl+f  ctrl+b", "ctrl+w hjkl  w", "n  N", "|V|", "|za|", "ctrl+n  ctrl+p"} {
		if !strings.Contains("|"+ks+"|", want) {
			t.Errorf("help rows missing %q: %s", want, ks)
		}
	}
	if strings.Contains(ks, "1–5") {
		t.Errorf("help still lists 1–5: %s", ks)
	}
	deletable(t, m)
	h := &help{}
	for i, r := range h.rows(m) {
		if r[0] == "dd" {
			h.i = i
		}
	}
	m.open(h)
	drive(t, m, key("enter"))
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("help dd row: %T", m.mod)
	}
}
