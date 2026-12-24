package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// TestCopySelectedName 에서는 브랜치 창의 복사 키가 종료하지 않고 선택한 행의 이름을 복사하는지 확인한다.
func TestCopySelectedName(t *testing.T) {
	t.Parallel()
	command := tea.KeyPressMsg{Code: 'c', Mod: tea.ModSuper}
	for _, tc := range []struct {
		name, sel string
		key       tea.KeyPressMsg
		vim       bool
		say       string
	}{
		{"control", "feature/cart", key("ctrl+c"), false, "Copied branch name · feature/cart"},
		{"command", "feature/cart", command, false, "Copied branch name · feature/cart"},
		{"meta", "feature/cart", tea.KeyPressMsg{Code: 'c', Mod: tea.ModMeta}, false, "Copied branch name · feature/cart"},
		{"control shift", "feature/cart", tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl | tea.ModShift}, false, "Copied branch name · feature/cart"},
		{"plain", "feature/cart", key("c"), false, "Copied branch name · feature/cart"},
		{"vim", "feature/cart", key("ctrl+c"), true, "Copied branch name · feature/cart"},
		{"vim command", "feature/cart", command, true, "Copied branch name · feature/cart"},
		{"only on origin", "feature/refund", key("ctrl+c"), false, "Copied branch name · feature/refund"},
		{"tag", tagID("v1.4.0"), key("ctrl+c"), false, "Copied tag name · v1.4.0"},
		{"group title", originGroup, key("ctrl+c"), false, "No branch selected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(withTags(withOriginOnly(fakeData())), 160, 50)
			m.sizes.Vim = tc.vim
			var got string
			m.copyText = func(s string) error { got = s; return nil }
			m.choose(tc.sel)
			out := drive(t, m, tc.key)
			if _, want, _ := strings.Cut(tc.say, " · "); got != want || !strings.Contains(out, tc.say) {
				t.Errorf("copy with %v = %q, want %q and %q on screen", tc.key, got, want, tc.say)
			}
			if m.stopped() || m.focus != FocusTree || m.sel != tc.sel || m.busyOp != "" || m.loadSeq != 0 {
				t.Errorf("copy with %v changed the selection, quit, or started a reload", tc.key)
			}
		})
	}
}

// TestCopyNameAfterSelecting 에서는 브랜치를 고르거나 복사를 실행하는 방법이 달라도 같은 이름을 복사하는지 확인한다.
func TestCopyNameAfterSelecting(t *testing.T) {
	t.Parallel()
	const want = "feature/old-report"
	for _, tc := range []struct {
		name string
		do   func(*testing.T, *Model)
	}{
		{"mouse", func(t *testing.T, m *Model) {
			t.Helper()
			out := drive(t, m)
			row := slices.IndexFunc(paneLines(out, m.p.Tree), func(l string) bool { return strings.Contains(l, want) })
			if row < 0 {
				t.Fatalf("%s is not in the pane:\n%s", want, out)
			}
			drive(t, m, tea.MouseClickMsg{X: m.p.Tree.X + 5, Y: m.p.Tree.Y + row, Button: tea.MouseLeft}, key("ctrl+c"))
		}},
		{"search", func(t *testing.T, m *Model) {
			t.Helper()
			drive(t, m, append(keys("/old-rep"), key("enter"), key("ctrl+c"))...)
		}},
		{"Korean input", func(t *testing.T, m *Model) {
			t.Helper()
			m.choose(want)
			drive(t, m, tea.KeyPressMsg{Code: 'ㅊ', Text: "ㅊ"})
		}},
		{"key hint", func(t *testing.T, m *Model) {
			t.Helper()
			m.choose(want)
			drive(t, m)
			m.hits = nil
			x := at(t, ansi.Strip(m.renderKeys(0, 1<<10)), "c copy name")
			drive(t, m, tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft})
		}},
		{"help row", func(t *testing.T, m *Model) {
			t.Helper()
			m.choose(want)
			drive(t, m, append(keys("?tag name"), key("enter"))...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 160, 50)
			var got []string
			m.copyText = func(s string) error { got = append(got, s); return nil }
			tc.do(t, m)
			if !slices.Equal(got, []string{want}) || m.stopped() || m.mod != nil || m.sel != want {
				t.Errorf("copied %q with %q selected, want only %q", got, m.sel, want)
			}
		})
	}
}

// TestCopyNameCutInPane 에서는 창이 좁아 이름이 줄어 보여도 전체 이름을 복사하는지 확인한다.
func TestCopyNameCutInPane(t *testing.T) {
	t.Parallel()
	d := fakeData()
	long := "feature/" + strings.Repeat("long-", 20) + "name"
	d.Snap.Branches = append(d.Snap.Branches, &git.Branch{Name: long, Tip: hx("d9"), Base: "develop"})
	m := fakeWith(d, 160, 50)
	var got string
	m.copyText = func(s string) error { got = s; return nil }
	m.choose(long)
	drive(t, m)
	if pane := branchPane(m); strings.Contains(pane, long) || !strings.Contains(pane, "…") {
		t.Fatalf("the name should be cut in the pane:\n%s", pane)
	}
	if drive(t, m, key("ctrl+c")); got != long {
		t.Errorf("copied %q, want %q", got, long)
	}
}

// TestCopyClipboardFailure 에서는 클립보드 오류를 성공으로 알리지 않고 다시 복사할 수 있는지 확인한다.
func TestCopyClipboardFailure(t *testing.T) {
	t.Parallel()
	for _, pane := range []string{"2", "4"} {
		m := fakeWith(fakeData(), 160, 50)
		m.copyText = func(string) error { return errors.New("clipboard unavailable") }
		out := drive(t, m, key(pane), key("down"), key("ctrl+c"))
		if !strings.Contains(out, "clipboard unavailable") || strings.Contains(out, "Copied") || m.stopped() || m.busyOp != "" {
			t.Errorf("pane %s: clipboard error missing or reported as success:\n%s", pane, out)
		}
		m.copyText = func(string) error { return nil }
		if out = drive(t, m, key("esc"), key("ctrl+c")); !strings.Contains(out, "Copied ") {
			t.Errorf("pane %s: copying again after the error:\n%s", pane, out)
		}
	}
}

// TestCopyNameDuringOperation 에서는 작업 중에 복사 키를 눌러도 종료를 예약하거나 클립보드를 바꾸지 않는지 확인한다.
func TestCopyNameDuringOperation(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.busyOp = "Rebasing"
	m.copyText = func(s string) error { t.Fatalf("unexpected clipboard write %q", s); return nil }
	out := drive(t, m, key("ctrl+c"))
	if m.stopped() || m.quitting || m.busyOp != "Rebasing" || !strings.Contains(out, "Already working on it") {
		t.Errorf("Ctrl+C during an operation: quitting %v, busy %q", m.quitting, m.busyOp)
	}
}
