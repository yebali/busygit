package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/state"
)

func treeNames(m *Model) []string {
	var out []string
	for _, r := range m.treeRows() {
		if r.B != nil {
			out = append(out, r.B.Name)
		}
	}
	return out
}

func TestTreeRowTags(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50))
	if strings.Contains(out, "● feature/cart") {
		t.Error("a branch in another worktree is marked by [W] only, not also by a dot")
	}
	for _, s := range []string{"feature/cart [W]", "±3", "+3", "↓2", "guessed", "merged", "#12", "remote gone", "↓1"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{"to pull 1", "= origin", "⊙"} { // old origin marker
		if strings.Contains(out, s) {
			t.Errorf("old origin text %q", s)
		}
	}
}

// When narrow, the origin marker shrinks to its short form (∅ ✗) but is still kept.
func TestTreeOriginShortForms(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = ""
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	line := func(name string, w int) string { return ansi.Strip(m.treeLine(d.Snap.Get(name), w)) }
	if l := line("feature/old-report", 60); !strings.Contains(l, "no remote") {
		t.Errorf("wide %q", l)
	}
	if l := line("feature/old-report", 20); !strings.Contains(l, " ∅") || strings.Contains(l, "no remote") {
		t.Errorf("narrow %q", l)
	}
	if l := line("feature/signup", 24); !strings.Contains(l, " ✗") {
		t.Errorf("narrow gone %q", l)
	}
}

// The changed-file count sits in the right column (±3), not after the name, so it doesn't eat the name; the long origin form is used only when the whole name fits.
func TestTreeDirtyColumnKeepsName(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/cart").Origin = ""
	d.Ori["feature/cart"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	l := ansi.Strip(m.treeLine(d.Snap.Get("feature/cart"), 38)) // the width at which "no remote" fits when the name is cut to 10 columns
	if !strings.Contains(l, " feature/cart [W] ∅ ") || !strings.Contains(l, "±3") || strings.Contains(l, "changed") || strings.Contains(l, "no remote") {
		t.Errorf("dirty row %q", l)
	}
	if l := ansi.Strip(m.treeLine(d.Snap.Get("feature/signup"), 38)); strings.Contains(l, "±") {
		t.Errorf("clean row %q", l)
	}
}

// Root branches (main, develop, release) line up by the same rules as other branches: in progress → merged, most recent commit first.
func TestTreeFlatOrder(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	n := treeNames(m)
	if want := []string{"bugfix/stock-count", "feature/cart", "feature/old-report", "develop", "main", "release", "feature/signup"}; !slices.Equal(n, want) {
		t.Fatalf("order %v", n)
	}
	out := strings.Join(strings.Split(drive(t, m), "\n")[m.p.Tree.Y:m.p.Tree.Y+m.p.Tree.H], "\n") // leave out the ▸ of the Folder pane
	if strings.Contains(out, "▾") || strings.Contains(out, "▸") || strings.Contains(out, "└") {
		t.Fatalf("tree guides still drawn:\n%s", out)
	}
}

// enter on a branch with uncommitted changes opens them: the Files pane for the ✓ branch, the Diff pane's tree for another worktree's. Without any, it goes to the graph.
func TestTreeEnterOpensFilesOrGraph(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m, key("enter"))
	if m.focus != FocusDTree || !m.srcBranch {
		t.Fatalf("dirty branch: focus %v src %v", m.focus, m.srcBranch)
	}
	drive(t, m, key("left"))
	if m.focus != FocusTree {
		t.Fatalf("left from files: focus %v", m.focus)
	}
	hereDirty(m)
	m.choose("develop")
	if drive(t, m, key("enter")); m.focus != FocusFiles {
		t.Fatalf("dirty ✓ branch: focus %v", m.focus)
	}
	drive(t, m, key("2"))
	m.choose("feature/old-report")
	drive(t, m, key("enter"))
	if m.focus != FocusGraph || m.gCursor != hx("o4") {
		t.Fatalf("clean branch: focus %v cursor %q", m.focus, m.gCursor)
	}
}

func TestTreeLongKoreanNameFits(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Name = "feature/아주-긴-한글-브랜치-이름-테스트"
	d.Rels["feature/아주-긴-한글-브랜치-이름-테스트"] = d.Rels["feature/old-report"]
	m := fakeWith(d, 160, 50)
	m.sizes = state.Sizes{Left: 30.0 / 160}
	m.relayout()
	lines := m.renderTree(m.p.Tree)
	joined := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "…") || !strings.Contains(joined, "이름-테스트") {
		t.Fatalf("no ellipsis:\n%s", joined)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 30 {
			t.Fatalf("line %d width %d: %q", i, w, ansi.Strip(l))
		}
	}
}

func TestTreeHasNoSelectedBranchBand(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50))
	if strings.Contains(out, "selected branch") || strings.Contains(out, "[space]") {
		t.Fatalf("band still drawn:\n%s", out)
	}
}

func TestRebaseBlockedOnRootToast(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50), key("r"))
	if !strings.Contains(out, "✓ is a root branch · press space first") {
		t.Fatalf("no why toast:\n%s", out)
	}
}

func TestWhyDetachedHead(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Here = ""
	m := fakeWith(d, 160, 50)
	b := d.Snap.Get("feature/cart")
	for _, k := range []string{"r", "m"} {
		if got := m.Why(k, b); got != "No current branch" {
			t.Errorf("%s: %q", k, got)
		}
	}
	if out := drive(t, m); strings.Contains(out, "✓") && strings.Contains(out, "✓ develop") {
		t.Fatal("detached head should show no ✓ branch")
	}
}

func TestWhyBusyWorktree(t *testing.T) {
	t.Parallel()
	d := fakeData()
	b := d.Snap.Get("feature/cart")
	b.WT.Busy = true
	m := fakeWith(d, 160, 50)
	if got := m.Why("p", b); got != "A rebase is in progress in another tool" {
		t.Fatalf("%q", got)
	}
	if out := drive(t, m); !strings.Contains(out, "rebasing") {
		t.Fatal("busy tag missing")
	}
}

func TestTreeArrowsMoveSelection(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m, key("down"))
	if m.sel != "main" {
		t.Fatalf("down → %s", m.sel)
	}
	drive(t, m, key("up"))
	if m.sel != "develop" {
		t.Fatalf("up → %s", m.sel)
	}
	drive(t, m, key("up"), key("up"), key("up"), key("up"), key("up"))
	if m.sel != "bugfix/stock-count" {
		t.Fatalf("up past the top: %s", m.sel)
	}
}
