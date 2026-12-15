package ui

import (
	"errors"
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

// TestGraphSelectedTipFades 에서는 최신 선택의 강조만 서서히 옅어지고 전환이 끝나면 갱신을 멈춘다.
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
	// 원격 전용 브랜치도 끝 커밋을 같은 방식으로 강조한다.
	m = fakeWith(withOriginOnly(fakeData()), 160, 50)
	m.now = clock
	m.choose("feature/refund")
	drive(t, m)
	if l := lineWith(m.View().Content, "리포트 필터"); !strings.Contains(l, lit) {
		t.Fatalf("origin-only tip row %q", l)
	}
}

// TestGraphOriginMarks 에서는 원격과 같으면 이름 뒤에 origin을 붙이고 다르면 별도 이름표를 쓴다. 선택 여부와 무관하게 사이 커밋에 방향을 표시한다.
func TestGraphOriginMarks(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = hx("o2")
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriOut, Ahead: 2}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	out := ansi.Strip(strings.Join(m.renderGraph(m.p.Graph), "\n")) // 커밋 창에만 적용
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

// TestGraphNoRemoteBranch 에서는 원격이 없으면 해시 앞을 비우고 이름표 뒤에 ∅만 표시한다.
func TestGraphNoRemoteBranch(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = ""
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	if len(m.oriMarks()) != 1 { // 받을 커밋은 b2 하나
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
		{"d9", "c3", "d9 d8", "c3 c2 c1"},                         // 병합 d7 위에서 갈라짐
		{"d7", "d5", "d7 s2 s1 d6", ""},                           // 병합의 두 부모
		{"o4", "d9", "o4 o3 o2 o1", "d9 d8 d7 s2 s1 d6 d5 d4 d3"}, // 오래전 갈라져도 합류점 d2 아래는 방문하지 않는다.
		{"b2", "b2", "", ""},
		{"b2", "zz", "", ""}, // 읽은 이력 밖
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

func TestCopySelectedCommitID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		key  tea.KeyPressMsg
		vim  bool
	}{
		{"command", tea.KeyPressMsg{Code: 'c', Mod: tea.ModSuper}, false},
		{"meta", tea.KeyPressMsg{Code: 'c', Mod: tea.ModMeta}, false},
		{"control", key("ctrl+c"), false},
		{"control shift", tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl | tea.ModShift}, false},
		{"plain", key("c"), false},
		{"vim", key("ctrl+c"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 160, 50)
			m.sizes.Vim = tc.vim
			var got string
			m.copyText = func(s string) error { got = s; return nil }
			drive(t, m)
			// 브랜치 끝(d9)과 다른 커밋을 마우스로 선택한다.
			want := hx("d8")
			x := m.p.Graph.X + m.p.Graph.W - 4
			y := m.p.Graph.Y + 1 + m.rowOf(want) - m.gTop
			out := drive(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tc.key)
			if got != want || !strings.Contains(out, "Copied commit ID · "+short(want)) {
				t.Errorf("copy(%v) = %q, want %q and confirmation", tc.key, got, want)
			}
			if m.stopped() || m.focus != FocusGraph || m.gCursor != want || m.busyOp != "" || m.loadSeq != 0 {
				t.Errorf("copy(%v) changed the selection, quit, or started a reload", tc.key)
			}
		})
	}
}

func TestCopyCommitWithoutID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, cursor, why string }{
		{"uncommitted", "~feature/cart", "Uncommitted changes have no commit ID"},
		{"missing", hx("gone"), "No commit selected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 160, 50)
			m.focus, m.gCursor = FocusGraph, tc.cursor
			m.copyText = func(s string) error { t.Fatalf("unexpected clipboard write %q", s); return nil }
			if out := drive(t, m, key("ctrl+c")); m.stopped() || !strings.Contains(out, tc.why) {
				t.Errorf("copy(%q) should keep the app open and show %q", tc.cursor, tc.why)
			}
		})
	}
}

func TestCopyCommitClipboardFailure(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.copyText = func(string) error { return errors.New("clipboard unavailable") }
	out := drive(t, m, key("4"), key("down"), key("c"))
	if !strings.Contains(out, "clipboard unavailable") || strings.Contains(out, "Copied commit ID") || m.busyOp != "" {
		t.Errorf("clipboard error missing or reported as success: %s", out)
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

// TestGraphChipClickChoosesBranch 에서는 이름표 클릭은 행보다 우선해 해당 브랜치를 선택한다.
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
