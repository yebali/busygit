package ui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

func lineWith(out, s string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

func TestGraphShowsChipsAndColumns(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50))
	for _, s := range []string{"Commits · all branches", " feature/cart ", "✓develop", "origin/bugfix/stock-count", "today ", "kim"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	if l := lineWith(out, "s200000"); !strings.Contains(l, "◉") && !strings.Contains(lineWith(out, "d700000"), "◉") {
		t.Errorf("merge dot missing")
	}
}

// The selected tip row lights up and eases back to a faint tint. Ticks run only for the latest selection and stop when the fade ends.
func TestGraphSelectedTipFades(t *testing.T) {
	t.Parallel()
	now := time.Now()
	clock := func() time.Time { return now }
	lit, rest := sty{bg: mix(cKey, cBg, .72)}.sgr(), sty{bg: mix(cKey, cBg, .22)}.sgr()
	m := fakeWith(fakeData(), 160, 50)
	m.now = clock
	m.choose("feature/old-report")
	drive(t, m)
	row := func() string { return lineWith(m.View().Content, "o400000") }
	if l := row(); !strings.Contains(l, lit) || strings.Contains(ansi.Strip(l), "▶") {
		t.Fatalf("just selected %q", l)
	}
	now = now.Add(tipFade / 2)
	if l := row(); strings.Contains(l, lit) || strings.Contains(l, rest) {
		t.Fatalf("half way %q", l)
	}
	m.after = func(_ time.Duration, msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }
	if _, cmd := m.Update(fadeTick{m.flashAt}); cmd == nil {
		t.Fatal("ticks stopped while fading")
	}
	if _, cmd := m.Update(fadeTick{m.flashAt.Add(-tipFade / 4)}); cmd != nil {
		t.Fatal("an earlier selection's ticks kept running")
	}
	now = now.Add(tipFade)
	if _, cmd := m.Update(fadeTick{m.flashAt}); cmd != nil {
		t.Fatal("ticks kept running after the fade")
	}
	if l := row(); !strings.Contains(l, rest) {
		t.Fatalf("faded %q", l)
	}
	// A branch only on origin lights its tip the same way.
	m = fakeWith(withOriginOnly(fakeData()), 160, 50)
	m.now = clock
	m.choose("feature/refund")
	drive(t, m)
	if l := lineWith(m.View().Content, "리포트 필터"); !strings.Contains(l, lit) {
		t.Fatalf("origin-only tip row %q", l)
	}
}

// If equal to origin, origin follows the name; if different, origin/name stands as a separate chip,
// and each commit in between gets ↑ (to push) or ↓ (to pull) before its hash. Shown even when the branch is not selected.
func TestGraphOriginMarks(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = hx("o2")
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriOut, Ahead: 2}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	out := ansi.Strip(strings.Join(m.renderGraph(m.p.Graph), "\n")) // Commits pane only
	for h, want := range map[string]string{"b200000": "↓", "o400000": "↑", "o300000": "↑", "o200000": " ", "d900000": " ", "b100000": " "} {
		if l := lineWith(out, h); !strings.Contains(l, " "+want+" "+h) {
			t.Errorf("%s mark want %q: %q", h, want, l)
		}
	}
	if !strings.Contains(lineWith(out, "b200000"), "origin/bugfix/stock-count") || !strings.Contains(lineWith(out, "o200000"), "origin/feature/old-report") {
		t.Error("origin label missing")
	}
	if l := lineWith(out, "d900000"); !strings.Contains(l, "✓develop  origin ") || strings.Contains(l, "┊") {
		t.Errorf("same-as-origin chip %q", l)
	}
	if l := lineWith(out, "주문 상태 enum"); strings.Contains(l, "origin") || strings.Contains(l, "↑") || strings.Contains(l, "↓") {
		t.Errorf("unrelated row marked %q", l)
	}
}

// A branch without a remote gets no mark before the hash, only a ∅ after its chip (same as the Branches pane).
func TestGraphNoRemoteBranch(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = ""
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	if len(m.oriMarks()) != 1 { // only b2, to pull
		t.Errorf("marks %v", m.oriMarks())
	}
	out := ansi.Strip(strings.Join(m.renderGraph(m.p.Graph), "\n"))
	if l := lineWith(out, hx("o4")[:7]); !strings.Contains(l, "feature/old-report  ∅") {
		t.Errorf("no-remote chip %q", l)
	}
}

func TestDiverge(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	short := func(hs []string) string {
		var out []string
		for _, h := range hs {
			out = append(out, strings.TrimRight(h, "0"))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ a, z, onlyA, onlyZ string }{
		{"d9", "c3", "d9 d8", "c3 c2 c1"},                         // diverges above the merge (d7)
		{"d7", "d5", "d7 s2 s1 d6", ""},                           // both parents of the merge
		{"o4", "d9", "o4 o3 o2 o1", "d9 d8 d7 s2 s1 d6 d5 d4 d3"}, // diverged long ago (nothing below the meeting point d2 is visited)
		{"b2", "b2", "", ""},
		{"b2", "zz", "", ""}, // outside the loaded history
	} {
		a, z := m.diverge(hx(c.a), hx(c.z))
		if short(a) != c.onlyA || short(z) != c.onlyZ {
			t.Errorf("%s..%s: %q | %q", c.a, c.z, short(a), short(z))
		}
	}
}

func TestGraphRangeTitle(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 30)
	out := drive(t, m)
	h := m.p.Graph.H - 2
	if !strings.Contains(out, "1–"+strconv.Itoa(h)+"/"+strconv.Itoa(len(m.d.Log))) {
		t.Fatalf("title missing 1–%d/%d:\n%s", h, len(m.d.Log), lineWith(out, "Commits"))
	}
}

func TestGraphNarrowHidesAuthorDate(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 70, 40))
	if strings.Contains(out, "kim") {
		t.Fatal("author shown in narrow")
	}
	if !strings.Contains(out, "d900000"[:7]) {
		t.Fatal("hash missing in narrow")
	}
}

func TestGraphWheelKeepsCursor(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 20)
	drive(t, m)
	top, cur := m.gTop, m.gCursor
	g := m.p.Graph
	drive(t, m, tea.MouseWheelMsg{X: g.X + 5, Y: g.Y + 3, Button: tea.MouseWheelDown})
	if m.gTop != top+3 || m.gCursor != cur {
		t.Fatalf("top %d→%d cursor %q→%q", top, m.gTop, cur, m.gCursor)
	}
}

func TestGraphCursorSelectsChipBranch(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.focus = FocusGraph
	m.gCursor = hx("d8")
	drive(t, m, key("up"))
	if m.sel != "develop" {
		t.Fatalf("sel %s", m.sel)
	}
	drive(t, m, key("down"), key("down"))
	if m.sel != "feature/cart" || m.gCursor != "~feature/cart" {
		t.Fatalf("wip row: sel %s cursor %s", m.sel, m.gCursor)
	}
}

// Clicking a chip in the Commits pane selects that branch, not that commit (the chip hit is found before the row hit).
func TestGraphChipClickChoosesBranch(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m)
	r := m.p.Graph
	lines := m.renderGraph(r)
	for i, l := range lines {
		l = ansi.Strip(l)
		col := strings.Index(l, "feature/old-report")
		if col < 0 || strings.Contains(l, "origin/feature/old-report") {
			continue
		}
		x := r.X + ansi.StringWidth(l[:col]) + 2
		drive(t, m, tea.MouseClickMsg{X: x, Y: r.Y + i, Button: tea.MouseLeft})
		if m.sel != "feature/old-report" || m.focus != FocusTree {
			t.Fatalf("chip click: sel %q focus %v", m.sel, m.focus)
		}
		drive(t, m, tea.MouseClickMsg{X: r.X + r.W - 4, Y: r.Y + i, Button: tea.MouseLeft})
		if m.focus != FocusGraph {
			t.Fatalf("row click: focus %v", m.focus)
		}
		return
	}
	t.Fatal("old-report chip not found")
}
