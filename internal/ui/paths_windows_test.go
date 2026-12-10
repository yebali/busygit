package ui

import (
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestWindowsPickerAndRestoredPath(t *testing.T) {
	t.Parallel()
	r, _, m := twoRepos(t)
	other := filepath.Join(r.Root, "기능 [work tree]")
	r.Git("worktree", "add", "-q", "-b", "feature/example", other)
	for _, q := range []string{`C:\`, `C:/`, `\\server\share\프로젝트`} {
		if !pathMode(q) {
			t.Errorf("expected a folder search for %q", q)
		}
	}
	drive(t, m, key("t"), tea.PasteMsg{Content: other}, key("enter"))
	if len(m.tabs) != 2 || m.d.Snap.Dir != other {
		t.Fatalf("opened %q with %d tabs", m.d.Snap.Dir, len(m.tabs))
	}
	oldPath := filepath.ToSlash(other)
	if m.tabAt(oldPath) != m.curTab() {
		t.Fatalf("saved path %q did not match %q", oldPath, other)
	}
	m.recent = []string{oldPath}
	m.remember(other)
	if len(m.recent) != 1 || m.recent[0] != other {
		t.Fatalf("recent folders: %v", m.recent)
	}
}
