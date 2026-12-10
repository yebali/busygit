package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// withTags tags main's tip (newest) and the release commit "버전 1.4.0".
func withTags(d *Data) *Data {
	now := time.Now()
	d.Snap.Tags = []*git.Tag{
		{Name: "v1.4.1", Hash: hx("m2"), Date: now.Add(-2 * time.Hour)},
		{Name: "v1.4.0", Hash: hx("r2"), Date: now.Add(-72 * time.Hour)},
	}
	return d
}

func TestTagsViewSwitchesWithBrackets(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	m.choose("feature/cart")
	if out := drive(t, m); !strings.Contains(out, "Branches  Tags · 2") || !strings.Contains(out, "◆ v1.4.1") { // the title, and the tag's chip in Commits
		t.Fatalf("branches view:\n%s", out)
	}
	m.focus = FocusGraph
	out := drive(t, m, key("]"))
	if !m.tagView || m.sel != tagID("v1.4.1") || m.focus != FocusTree {
		t.Fatalf("tags view %v sel %q focus %v", m.tagView, m.sel, m.focus)
	}
	for _, s := range []string{"Branches · 7  Tags", "◆ v1.4.1 2h  보안 패치", "◆ v1.4.0 3d  버전 1.4.0", "Changes · m200000 · v1.4.1", "[ ] branches"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q\n%s", s, out)
		}
	}
	if strings.Index(out, "◆ v1.4.1 2h") > strings.Index(out, "◆ v1.4.0 3d") {
		t.Error("newest tag is not first")
	}
	// Branch keys don't act on the branch hidden behind the tags view.
	if out = drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, whyTagView) {
		t.Fatalf("d in the tags view:\n%s", out)
	}
	// Each view comes back to its own selection.
	drive(t, m, key("down"), key("["))
	if m.tagView || m.sel != "feature/cart" {
		t.Fatalf("back to branches: %v %q", m.tagView, m.sel)
	}
	drive(t, m, key("]"))
	if m.sel != tagID("v1.4.0") {
		t.Fatalf("back to tags: %q", m.sel)
	}
}

func TestTagsSearchAndChip(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	drive(t, m, key("]"))
	drive(t, m, append([]tea.Msg{key("/")}, keys("1.4.0")...)...)
	if m.sel != tagID("v1.4.0") {
		t.Fatalf("search: %q", m.sel)
	}
	if out := drive(t, m, keys("x")...); !strings.Contains(out, "No tag matches '1.4.0x'") {
		t.Fatalf("no match:\n%s", out)
	}
	drive(t, m, key("esc"), key("["))
	// Picking a tag elsewhere (its ◆ chip in Commits) brings the tags view back.
	m.choose(tagID("v1.4.1"))
	if out := drive(t, m); !m.tagView || !strings.Contains(out, "◆ v1.4.1") {
		t.Fatalf("chip: %v", m.tagView)
	}
}

func TestTagsViewEmpty(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, key("]"))
	if m.sel != "" || !strings.Contains(out, "No tags yet") {
		t.Fatalf("sel %q\n%s", m.sel, out)
	}
	if out = drive(t, m, key("5")); !strings.Contains(out, "No tag selected") {
		t.Fatalf("5 with no tag:\n%s", out)
	}
	if drive(t, m, key("[")); m.sel != "develop" {
		t.Fatalf("back: %q", m.sel)
	}
}

// Clicking the other view's name in the pane title switches to it.
func TestTagsTitleClick(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	click := func(s string) { // the pane title is the pane's top line
		x := at(t, lineWith(drive(t, m), s), s)
		drive(t, m, tea.MouseClickMsg{X: x + 1, Y: m.p.Tree.Y, Button: tea.MouseLeft})
	}
	if click("Tags · 2"); !m.tagView {
		t.Fatal("click on Tags did not switch")
	}
	if click("Branches · 7"); m.tagView {
		t.Fatal("click on Branches did not switch back")
	}
}

// The Branches pane keeps its size when it switches to tags, however many tags there are.
func TestTagsViewKeepsPaneSize(t *testing.T) {
	t.Parallel()
	for _, d := range []*Data{fakeData(), withTags(fakeData())} {
		m := fakeWith(d, 160, 50)
		drive(t, m)
		tree := m.p.Tree
		if drive(t, m, key("]")); m.p.Tree != tree {
			t.Fatalf("%d tags: %+v → %+v", len(d.Snap.Tags), tree, m.p.Tree)
		}
	}
}
