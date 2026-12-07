package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The key-hint line lists the keys of the focused pane, between : ? and q.
func TestKeyHintsFollowPane(t *testing.T) {
	m := fakeWith(withTags(fakeData()), 160, 50)
	for _, c := range []struct {
		focus     Focus
		tags      bool
		has, nots []string
	}{
		{FocusWD, false, []string{"enter open project", "{ } switch tab", "x close tab"}, []string{"checkout", "push"}},
		{FocusTree, false, []string{"space checkout", "[ ] tags", "p pull", "d delete", "y copy path"}, []string{"switch tab", "scroll", "discard"}},
		{FocusTree, true, []string{"[ ] branches", "/ search", "f fetch"}, []string{"checkout", "push"}},
		{FocusGraph, false, []string{"← branches", "enter files", "space checkout", "m merge"}, []string{"delete", "copy path"}},
		{FocusDiff, false, []string{"↑↓ scroll  ← files"}, []string{"checkout", "fetch", "discard"}},
	} {
		if m.focus = c.focus; m.tagView != c.tags {
			m.switchView()
		}
		line := ansi.Strip(m.renderKeys(0, 1<<10)) // the line as drawn, wide enough for every entry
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
