package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/state"
)

// vimModel 은 자체 상태 파일을 쓰는 테스트 모델이다. off를 지정하지 않으면 Vim을 켠다.
func vimModel(t *testing.T, on bool) *Model {
	t.Helper()
	m := fakeWith(fakeData(), 160, 50)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	m.sizes.Vim = on
	drive(t, m)
	return m
}

func paletteRun(t *testing.T, m *Model, q string) {
	t.Helper()
	drive(t, m, append(append([]tea.Msg{key("ctrl+p")}, keys(q)...), key("enter"))...)
}

func TestToggleVimFromPalette(t *testing.T) {
	t.Parallel()
	m := vimModel(t, false)
	paletteRun(t, m, "vim")
	if !m.vimOn() || !state.Load(m.statePath).Vim {
		t.Fatalf("on: vimOn %v saved %v", m.vimOn(), state.Load(m.statePath).Vim)
	}
	paletteRun(t, m, "vim")
	if m.vimOn() || state.Load(m.statePath).Vim {
		t.Fatalf("off: vimOn %v saved %v", m.vimOn(), state.Load(m.statePath).Vim)
	}
}

func TestResetSizesKeepsVim(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	m.sizes.Left = 0.3
	drive(t, m, key("="))
	if m.sizes.Left != 0 || !m.sizes.Vim || !state.Load(m.statePath).Vim {
		t.Fatalf("sizes %+v saved %+v", m.sizes, state.Load(m.statePath))
	}
}

func TestPaletteVimAliases(t *testing.T) {
	t.Parallel()
	for q, want := range map[string]string{"quit": "q", "tabnew": "t", "tabclose": "x"} {
		m := vimModel(t, true)
		drive(t, m, append([]tea.Msg{key("ctrl+p")}, keys(q)...)...)
		p := m.mod.(*palette)
		if len(p.items) == 0 || p.items[0].c.Key != want {
			t.Errorf("%q: first item %+v, want key %q", q, p.items, want)
		}
	}
}

// pickIDs 는 브랜치 창에서 선택 가능한 행을 위에서 아래 순으로 반환한다.
func pickIDs(m *Model) []string { return selIDs(m.treeRows()) }

// onRow 는 selIDs의 i번째 행을 선택하고 브랜치 창에 초점을 둔다.
func onRow(m *Model, i int) {
	m.focus = FocusTree
	m.choose(pickIDs(m)[i])
}

// deletable 은 d로 삭제할 수 있는 브랜치를 선택하고 이름을 반환한다.
func deletable(t *testing.T, m *Model) string {
	t.Helper()
	m.focus = FocusTree
	for _, r := range m.treeRows() {
		if r.B != nil && m.Why("d", r.B) == "" {
			m.choose(r.id())
			return r.B.Name
		}
	}
	t.Fatal("no deletable branch")
	return ""
}

func TestVimOffUnchanged(t *testing.T) {
	t.Parallel()
	m := vimModel(t, false)
	onRow(m, 1)
	sel := m.sel
	drive(t, m, key("j"))
	if m.sel != sel {
		t.Fatalf("j moved with Vim keys off: %s → %s", sel, m.sel)
	}
	deletable(t, m)
	drive(t, m, key("d"))
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("d did not open the delete dialog: %T", m.mod)
	}
}

func TestVimHJKL(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 1)
	ids := pickIDs(m)
	drive(t, m, key("j"))
	if m.sel != ids[2] {
		t.Fatalf("j: sel %s, want %s", m.sel, ids[2])
	}
	drive(t, m, key("k"))
	if m.sel != ids[1] {
		t.Fatalf("k: sel %s, want %s", m.sel, ids[1])
	}
	drive(t, m, key("l"))
	if m.focus != FocusGraph {
		t.Fatalf("l: focus %v", m.focus)
	}
	drive(t, m, key("h"))
	if m.focus != FocusTree {
		t.Fatalf("h: focus %v", m.focus)
	}
}

func TestVimTextFieldsType(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	drive(t, m, append([]tea.Msg{key("ctrl+p")}, keys("jkdg")...)...)
	if p := m.mod.(*palette); p.q != "jkdg" {
		t.Errorf("palette query %q", p.q)
	}
	m.closeModal()
	drive(t, m, append([]tea.Msg{key("?")}, keys("jk")...)...)
	if h := m.mod.(*help); h.q != "jk" {
		t.Errorf("help filter %q", h.q)
	}
	m.closeModal()
	drive(t, m, append([]tea.Msg{key("/")}, keys("jj")...)...)
	if m.search == nil || m.search.q != "jj" {
		t.Errorf("search %+v", m.search)
	}
	drive(t, m, key("esc"))
	onRow(m, 1)
	drive(t, m, append([]tea.Msg{key("b")}, keys("jdd")...)...)
	if nb, ok := m.mod.(*newBox); !ok || nb.name != "jdd" {
		t.Errorf("new branch dialog %T %+v", m.mod, m.mod)
	}
	m.closeModal()
	drive(t, m, append([]tea.Msg{key("t")}, keys("~/j")...)...)
	if pk, ok := m.mod.(*picker); !ok || pk.q != "~/j" {
		t.Errorf("picker %T %+v", m.mod, m.mod)
	}
}

func TestVimCtrlNP(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	drive(t, m, key("ctrl+p"), key("ctrl+n"))
	if p := m.mod.(*palette); p.i != 1 {
		t.Fatalf("ctrl+n: i %d", p.i)
	}
	drive(t, m, key("ctrl+p"))
	if p := m.mod.(*palette); p.i != 0 {
		t.Fatalf("ctrl+p: i %d", p.i)
	}
}

func TestVimDialogHJKL(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	m.confirm("Sure?", nil, "Yes", nil)
	c := m.mod.(*confirmBox)
	drive(t, m, key("h"))
	if c.btn != 0 {
		t.Fatalf("h: btn %d", c.btn)
	}
	drive(t, m, key("l"))
	if c.btn != 1 {
		t.Fatalf("l: btn %d", c.btn)
	}
	m.closeModal()
	m.list("Pick", nil, []ListItem{{Label: "a"}, {Label: "b"}}, 0, nil, "OK", nil)
	l := m.mod.(*listBox)
	drive(t, m, key("j"))
	if l.i != 1 {
		t.Fatalf("j: i %d", l.i)
	}
	drive(t, m, key("k"))
	if l.i != 0 {
		t.Fatalf("k: i %d", l.i)
	}
}

func TestVimKoreanInput(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 1)
	ids := pickIDs(m)
	drive(t, m, tea.KeyPressMsg{Code: 'ㅓ', Text: "ㅓ"})
	if m.sel != ids[2] {
		t.Fatalf("ㅓ: sel %s, want %s", m.sel, ids[2])
	}
}

// vimCart 는 develop의 미커밋 파일 3개 중 첫 파일에 커서를 둔 Vim 모델이다.
func vimCart(t *testing.T, cut bool) *Model {
	t.Helper()
	m := hereModel(t)
	fakeChanges(m, cut)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	m.sizes.Vim = true
	drive(t, m, tea.WindowSizeMsg{Width: m.w, Height: m.h})
	m.toList(FocusFiles)
	if m.focus != FocusFiles {
		t.Fatalf("not in Files: %v", m.focus)
	}
	m.wt.dir, m.wt.fi = "", 0
	return m
}

func TestVimCountMovesOnce(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 0)
	ids := pickIDs(m)
	m.normal("5")
	m.normal("j")
	if m.sel != ids[5] || m.vim.count != 0 || m.vim.pend != "" {
		t.Fatalf("5j: sel %s want %s, count %d pend %q", m.sel, ids[5], m.vim.count, m.vim.pend)
	}
	m.normal("1")
	m.normal("0")
	m.normal("0")
	m.normal("k")
	if m.sel != ids[0] {
		t.Fatalf("100k: sel %s want %s", m.sel, ids[0])
	}
}

func TestVimTopBottom(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 1)
	ids := pickIDs(m)
	drive(t, m, key("G"))
	if m.sel != ids[len(ids)-1] {
		t.Fatalf("G: sel %s", m.sel)
	}
	drive(t, m, key("g"), key("g"))
	if m.sel != ids[0] {
		t.Fatalf("gg: sel %s", m.sel)
	}
	m.focus = FocusGraph
	drive(t, m, key("G"))
	if m.gCursor != m.d.Log[len(m.d.Log)-1].Hash {
		t.Fatalf("graph G: %s", m.gCursor)
	}
	drive(t, m, keys("gg")...)
	if m.gCursor != m.d.Log[0].Hash {
		t.Fatalf("graph gg: %s", m.gCursor)
	}

	c := vimCart(t, true)
	drive(t, c, key("G"))
	if c.wt.dir != "" || c.wt.fi != 2 {
		t.Fatalf("files G: dir %q fi %d", c.wt.dir, c.wt.fi)
	}
	drive(t, c, keys("gg")...)
	if c.wt.dir == "" {
		t.Fatalf("files gg: on file %d, want the folder row on top", c.wt.fi)
	}
	drive(t, c, key("G"), key("l"), key("G"))
	bottom := c.dTop
	drive(t, c, key("k"))
	if bottom < 100 || c.dTop != bottom-1 {
		t.Fatalf("diff G: dTop %d, then k %d (want clamped bottom)", bottom, c.dTop)
	}
}

// pageMoves 는 배치 변화를 고려해 키 입력 직전의 페이지 크기만큼 그래프 커서가 움직이는지 확인한다.
func pageMoves(t *testing.T, size func(*Model) int, down, up string) {
	t.Helper()
	m := vimModel(t, true)
	m.focus = FocusGraph
	m.gTo(m.d.Log[0].Hash)
	last := len(m.d.Log) - 1
	for _, c := range []struct {
		keys []string
		mul  int
	}{{[]string{down}, 1}, {[]string{up}, -1}, {[]string{"2", down}, 2}, {[]string{up}, -1}} {
		from, p := m.rowOf(m.gCursor), size(m)
		for _, k := range c.keys {
			drive(t, m, key(k))
		}
		if got, want := m.rowOf(m.gCursor), clamp(0, last, from+c.mul*p, 0); got != want {
			t.Fatalf("%v from %d: row %d want %d", c.keys, from, got, want)
		}
	}
}

func TestVimHalfPage(t *testing.T) {
	t.Parallel()
	pageMoves(t, (*Model).halfPage, "ctrl+d", "ctrl+u")
}

func TestVimFullPage(t *testing.T) {
	t.Parallel()
	pageMoves(t, (*Model).page, "ctrl+f", "ctrl+b")
}

func TestVimDigitsNotPanes(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 0)
	ids := pickIDs(m)
	drive(t, m, key("2"), key("esc"))
	if m.focus != FocusTree || m.vim.count != 0 {
		t.Fatalf("2 esc: focus %v count %d", m.focus, m.vim.count)
	}
	drive(t, m, key("4"), key("j"))
	if m.focus != FocusTree || m.sel != ids[4] {
		t.Fatalf("4j: focus %v sel %s want %s", m.focus, m.sel, ids[4])
	}
}

func TestVimSingleKStillLeavesToFolder(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 0)
	drive(t, m, key("k"))
	if m.focus != FocusWD {
		t.Fatalf("k on the top row: focus %v", m.focus)
	}
}

func TestVimDD(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	name := deletable(t, m)
	drive(t, m, key("d"))
	if m.mod != nil || m.vim.pend != "d" {
		t.Fatalf("d: mod %T pend %q", m.mod, m.vim.pend)
	}
	drive(t, m, key("d"))
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("dd: %T", m.mod)
	}
	m.closeModal()
	drive(t, m, key("d"), key("j"))
	if m.mod != nil || m.vim.pend != "" || m.sel != name {
		t.Fatalf("dj: mod %T pend %q sel %s", m.mod, m.vim.pend, m.sel)
	}
	drive(t, m, keys("3dd")...)
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("3dd: %T", m.mod)
	}
}

func TestVimDDInFiles(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	drive(t, m, keys("dd")...)
	c, ok := m.mod.(*confirmBox)
	if !ok || !strings.Contains(strings.Join(c.body, " "), "1 file") {
		t.Fatalf("dd in Files: %T %+v", m.mod, m.mod)
	}
}

func TestVimYY(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	m.focus = FocusTree
	for _, r := range m.treeRows() {
		if r.B != nil && r.B.WT == nil {
			m.choose(r.id())
			break
		}
	}
	drive(t, m, key("y"), key("j"))
	if m.t != nil {
		t.Fatalf("yj made a toast: %v", m.t.lines)
	}
	m.choose(m.sel)
	drive(t, m, keys("yy")...)
	if m.t == nil || !strings.Contains(strings.Join(m.t.lines, " "), "No worktree") {
		t.Fatalf("yy: toast %+v", m.t)
	}
}

func TestVimZA(t *testing.T) {
	t.Parallel()
	m := fakeWith(withOriginOnly(fakeData()), 160, 50)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	m.sizes.Vim = true
	drive(t, m)
	m.focus = FocusTree
	m.choose(originGroup)
	fold := m.originFold
	drive(t, m, keys("za")...)
	if m.originFold == fold {
		t.Fatal("za did not fold the origin only group")
	}
	onRow(m, 0)
	fold = m.originFold
	drive(t, m, keys("za")...)
	if m.originFold != fold {
		t.Fatal("za folded from another row")
	}
}

func TestVimCtrlW(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)                     // develop의 파일 세 개가 파일 창에 있으므로 변경 내용 창에서는 트리를 생략한다.
	diffPane := []Focus{FocusFiles, FocusDiff} // 파일에서 5를 누르면 변경 내용으로, 그 외에는 파일 창으로 간다.
	for _, c := range []struct {
		from Focus
		k    string
		want []Focus
	}{
		{FocusTree, "j", []Focus{FocusFiles}}, {FocusTree, "k", []Focus{FocusWD}}, {FocusTree, "l", []Focus{FocusGraph}},
		{FocusGraph, "h", []Focus{FocusTree}}, {FocusGraph, "j", diffPane},
		{FocusFiles, "k", []Focus{FocusTree}}, {FocusFiles, "l", diffPane},
		{FocusDiff, "h", []Focus{FocusFiles}}, {FocusDiff, "k", []Focus{FocusGraph}},
		{FocusWD, "j", []Focus{FocusTree}}, {FocusWD, "l", []Focus{FocusGraph}},
		{FocusTree, "w", []Focus{FocusGraph}},
	} {
		m.focus = c.from
		drive(t, m, key("ctrl+w"), key(c.k))
		if !slices.Contains(c.want, m.focus) {
			t.Errorf("from %v ctrl+w %s: focus %v want %v", c.from, c.k, m.focus, c.want)
		}
	}
}

func TestVimSearchNN(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	onRow(m, 0)
	sel := m.sel
	drive(t, m, key("n"))
	if m.sel != sel {
		t.Fatalf("n with no search moved to %s", m.sel)
	}
	drive(t, m, append(append([]tea.Msg{key("/")}, keys("feature")...), key("enter"))...)
	hits := m.hitsFor("feature")
	if len(hits) < 2 || m.sel != hits[0] {
		t.Fatalf("search: sel %s hits %v", m.sel, hits)
	}
	drive(t, m, key("n"))
	if m.sel != hits[1] {
		t.Fatalf("n: sel %s want %s", m.sel, hits[1])
	}
	drive(t, m, key("N"))
	if m.sel != hits[0] {
		t.Fatalf("N: sel %s want %s", m.sel, hits[0])
	}
}

func marksOf(m *Model) []string {
	v := m.listOf(FocusFiles)
	var out []string
	for _, f := range v.l.marked(v.l.shown(v.src)) {
		out = append(out, f.Path)
	}
	return out
}

func TestVimRangeAddsToMarks(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	fs := m.wt.files
	drive(t, m, key("space"), key("j"), key("V"), key("j"))
	if got := strings.Join(marksOf(m), ","); got != fs[0].Path+","+fs[1].Path+","+fs[2].Path {
		t.Fatalf("space j V j: marks %s", got)
	}
	drive(t, m, key("k"))
	if got := strings.Join(marksOf(m), ","); got != fs[0].Path+","+fs[1].Path {
		t.Fatalf("k shrinks: marks %s", got)
	}
	drive(t, m, keys("dd")...)
	c, ok := m.mod.(*confirmBox)
	if !ok || !strings.Contains(strings.Join(c.body, " "), "2 files") || m.vim.list != nil {
		t.Fatalf("dd: %T %+v ranging %v", m.mod, m.mod, m.vim.list != nil)
	}
}

func TestVimRangeEndKeepsMarks(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"esc", "V"} {
		m := vimCart(t, false)
		drive(t, m, key("V"), key("j"), key(end))
		if m.vim.list != nil || len(marksOf(m)) != 2 {
			t.Fatalf("%s: ranging %v marks %v", end, m.vim.list != nil, marksOf(m))
		}
		drive(t, m, key("j"))
		if len(marksOf(m)) != 2 {
			t.Fatalf("%s then j: marks %v", end, marksOf(m))
		}
	}
}

func TestVimRangeOnlyUncommitted(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	fakeChanges(m, false)
	m.choose("feature/old-report") // 작업 트리가 없으면 오른쪽 키 두 번으로 끝 커밋의 파일 트리에 진입한다.
	drive(t, m, key("l"), key("l"))
	if m.focus != FocusDTree {
		t.Fatalf("not in the diff tree: %v", m.focus)
	}
	drive(t, m, key("V"))
	if m.vim.list != nil || m.t == nil || !strings.Contains(strings.Join(m.t.lines, " "), "Only uncommitted changes") {
		t.Fatalf("V on a commit: list %v toast %+v", m.vim.list, m.t)
	}
}

func TestVimRangeEndsOnLeave(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	drive(t, m, key("V"), key("h"))
	if m.vim.list != nil {
		t.Fatal("leaving Files kept the range going")
	}
}

func TestVimRangeEndsOnTabSwitch(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	drive(t, m, key("V"))
	other := *m.tabState // 다른 탭의 파일 창에서 마지막 파일을 선택하고 표시를 비운다.
	other.wt.fi, other.wt.marks = 2, nil
	m.tabState = &other
	drive(t, m, key("k"))
	if m.vim.list != nil || len(marksOf(m)) != 0 {
		t.Fatalf("range carried into another tab: ranging %v marks %v", m.vim.list != nil, marksOf(m))
	}
}

func TestVimRangeEndsAfterHintStage(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	drive(t, m, key("V"), key("j"))
	m.press("s") // 키 안내와 팔레트가 쓰는 방식
	if m.vimIndicator() == "-- RANGE --" {
		t.Fatal("range still shown after staging the marked files")
	}
	drive(t, m, key("k"))
	if m.vim.list != nil || len(marksOf(m)) != 0 {
		t.Fatalf("k after a hint-line stage: ranging %v marks %v", m.vim.list != nil, marksOf(m))
	}
}

func TestVimRangeSpaceUnmarks(t *testing.T) {
	t.Parallel()
	m := vimCart(t, false)
	drive(t, m, key("V"), key("j"), key("space"))
	if got := len(marksOf(m)); got != 1 {
		t.Fatalf("space in a range: %d marks, want 1 (%v)", got, marksOf(m))
	}
	drive(t, m, key("j"))
	if got := len(marksOf(m)); got != 1 {
		t.Fatalf("j after space: %d marks (%v)", got, marksOf(m))
	}
}

func TestVimPendingClearedByDialog(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	deletable(t, m)
	drive(t, m, key("5"), key("d"))
	m.confirm("Error", nil, "OK", nil) // d 입력이 대기 중일 때 대화상자가 열린다.
	drive(t, m, key("esc"), key("d"))
	if m.mod != nil {
		t.Fatalf("a single d after a dialog ran delete: %T", m.mod)
	}
	if m.vim.count != 0 {
		t.Fatalf("count survived the dialog: %d", m.vim.count)
	}
}

func TestVimKoreanDD(t *testing.T) {
	t.Parallel()
	m := vimModel(t, true)
	deletable(t, m)
	o := tea.KeyPressMsg{Code: 'ㅇ', Text: "ㅇ"}
	drive(t, m, o, o)
	if _, ok := m.mod.(*listBox); !ok {
		t.Fatalf("ㅇㅇ: %T", m.mod)
	}
}
