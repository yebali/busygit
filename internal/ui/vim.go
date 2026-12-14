package ui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) vimOn() bool { return m.sizes.Vim }

// toggleVim 은 Vim 키 사용 여부를 전환하고 창 크기와 함께 저장한다.
func (m *Model) toggleVim() tea.Cmd {
	m.sizes.Vim = !m.sizes.Vim
	msg := "Vim keys off"
	if m.sizes.Vim {
		msg = "Vim keys on"
	}
	return tea.Batch(m.saveSizes(), m.toast(ToastOK, msg))
}

// vimState 는 입력 중인 Vim 키 조합을 담는다.
type vimState struct {
	pend  string          // 다음 입력을 기다리는 첫 키 g, d, y, z, Ctrl+W
	count int             // 이동 전에 입력한 횟수로 0은 생략
	list  *fileList       // V 범위의 파일 목록으로 초점을 잃거나 다른 출처를 읽으면 선택을 끝낸다.
	key   string          // V 범위를 시작한 목록의 출처
	adir  string          // V 범위의 시작 행으로 폴더는 경로, 파일은 afi로 식별한다.
	afi   int             // V 범위의 시작 파일 인덱스
	added map[string]bool // 범위를 줄일 때 해당 표시만 지우도록 V로 선택한 경로를 기록한다.
}

var vimArrows = map[string]string{"h": "left", "j": "down", "k": "up", "l": "right"}

// vimKey 는 Vim 키를 press가 처리하는 입력으로 변환한다.
func (m *Model) vimKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if m.mod != nil || m.typing() { // 대화상자나 검색창 뒤에 대기 중인 조합을 남기지 않는다.
		m.vim.pend, m.vim.count = "", 0
	}
	switch {
	case k == "ctrl+c":
		return m.press(k)
	case m.typing(): // 여기서는 글자를 텍스트로 취급한다.
		switch k {
		case "ctrl+n":
			k = "down"
		case "ctrl+p":
			k = "up"
		}
		return m.press(k)
	}
	k = latinKey(msg, k)
	if m.mod != nil {
		if a, ok := vimArrows[k]; ok {
			k = a
		}
		return m.press(k)
	}
	return m.normal(k)
}

// typing 은 키가 검색창이나 대화상자의 텍스트 필드에 입력되는지 확인한다.
func (m *Model) typing() bool {
	_, ok := m.mod.(paster)
	return m.search != nil || m.searchingFiles() != nil || ok
}

// far 는 창의 양 끝을 넘을 만큼 큰 이동량이며 moveBy가 범위를 제한한다.
const far = 1 << 30

// normal 은 대화상자가 없는 화면에서 키를 처리하고 V 범위를 커서에 맞춘다.
func (m *Model) normal(k string) tea.Cmd {
	acts := m.vim.pend == "" && (k == "s" || k == "u" || k == "space" || k == "a") || m.vim.pend == "d" && k == "d"
	if acts { // 표시를 유지한 채 범위를 끝내면 공백과 a로 다시 변경할 수 있다.
		m.endRange()
	}
	cmd := m.normalKey(k)
	if m.rangeLive() {
		m.syncRange()
	} else {
		m.endRange()
	}
	return cmd
}

// normalKey 는 횟수와 키 조합, 기존 단축키를 한 번에 하나씩 처리한다.
func (m *Model) normalKey(k string) tea.Cmd {
	if m.isVimCount(k) {
		m.vim.count = m.vim.count*10 + int(k[0]-'0')
		return nil
	}
	pend, count := m.vim.pend, m.vim.count
	n := max(count, 1)
	m.vim.pend, m.vim.count = "", 0
	if pend != "" { // 조합을 완성하지 못하는 키는 조합과 함께 버린다.
		return m.sequence(pend, k)
	}
	switch k {
	case "j":
		if n == 1 { // 첫 브랜치에서 k로 폴더 창에 갈 수 있도록 press를 거친다.
			return m.press("down")
		}
		m.moveBy(n)
	case "k":
		if n == 1 {
			return m.press("up")
		}
		m.moveBy(-n)
	case "h", "l":
		return m.press(vimArrows[k])
	case "G":
		m.moveBy(far)
	case "g", "d", "y", "z", "ctrl+w":
		m.vim.pend, m.vim.count = k, count // 횟수는 표시만 유지하고 조합을 반복하지 않는다.
	case "V":
		return m.startRange()
	case "esc":
		m.endRange()
		return m.press(k)
	default:
		return m.vimScroll(k, n)
	}
	return nil
}

// paneDirs 는 각 창에서 Ctrl+W와 hjkl로 갈 위치를 goPane 키에 연결한다. 변경 내용 창에서는 트리와 본문을 구분한다.
var paneDirs = map[Focus]map[string]string{
	FocusWD:    {"j": "2", "l": "4"},
	FocusTree:  {"j": "3", "k": "1", "l": "4"},
	FocusFiles: {"k": "2", "l": "5"},
	FocusGraph: {"h": "2", "j": "5"},
	FocusDTree: {"h": "3", "k": "4", "l": "diff"},
	FocusDiff:  {"h": "tree", "k": "4"},
}

// sequence 는 pend로 시작한 두 키 조합을 완성한다.
func (m *Model) sequence(pend, k string) tea.Cmd {
	switch pend + " " + k {
	case "g g":
		m.moveBy(-far)
	case "d d", "y y":
		return m.press(k)
	case "z a":
		if m.focus == FocusTree && m.sel == originGroup {
			m.foldOrigin()
		}
	case "ctrl+w w":
		return m.press("tab")
	default:
		p, ok := paneDirs[m.focus][k]
		switch {
		case !ok || pend != "ctrl+w":
		case p == "tree":
			m.focus = FocusDTree
		case p == "diff":
			m.focus = FocusDiff
		default:
			return m.goPane(p)
		}
	}
	return nil
}

// moveBy 는 초점 창 안에서 양 끝을 넘지 않게 d행 이동한다. 거리와 무관하게 선택은 한 번만 바꾼다.
func (m *Model) moveBy(d int) {
	switch m.focus {
	case FocusWD:
		if d > 0 {
			m.focus = FocusTree
		}
	case FocusTree:
		ids := selIDs(m.treeRows())
		if len(ids) == 0 {
			return
		}
		m.choose(ids[clamp(0, len(ids)-1, max(slices.Index(ids, m.sel), 0)+d, 0)])
	case FocusGraph:
		if len(m.d.Log) > 0 {
			m.gTo(m.d.Log[clamp(0, len(m.d.Log)-1, m.rowOf(m.gCursor)+d, 0)].Hash)
		}
	case FocusFiles, FocusDTree:
		m.listOf(m.focus).l.move(d)
	case FocusDiff:
		m.dTop = max(m.dTop+d, 0) // 그릴 때 아래쪽 범위를 제한한다.
	}
}

// selIDs 는 선택할 수 있는 브랜치, 태그, 그룹 제목을 순서대로 반환한다.
func selIDs(rows []TreeRow) []string {
	var out []string
	for _, r := range rows {
		if id := r.id(); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// page 는 초점 창의 내부 높이를 최소 1로 반환한다.
func (m *Model) page() int {
	var r Rect
	switch m.focus {
	case FocusTree:
		r = m.p.Tree
	case FocusGraph:
		r = m.p.Graph
	case FocusFiles:
		r = m.p.Files
	case FocusDiff, FocusDTree:
		r = m.p.DiffB
	}
	return max(r.H-2, 1)
}

func (m *Model) halfPage() int { return max(m.page()/2, 1) }

// startRange 는 파일 목록의 커서에서 V 범위를 시작하거나 진행 중인 범위를 끝낸다.
func (m *Model) startRange() tea.Cmd {
	if m.vim.list != nil {
		m.endRange()
		return nil
	}
	if m.focus != FocusFiles && m.focus != FocusDTree {
		return nil
	}
	v := m.listOf(m.focus)
	if v.src.Hash != "" {
		return m.toast(ToastTip, "Only uncommitted changes can be staged or discarded")
	}
	if len(v.l.shown(v.src)) == 0 {
		return nil
	}
	if v.l.marks == nil {
		v.l.marks = map[string]bool{}
	}
	m.vim.list, m.vim.key, m.vim.adir, m.vim.afi, m.vim.added = v.l, v.l.key, v.l.dir, v.l.fi, map[string]bool{}
	m.syncRange()
	return nil
}

func (m *Model) endRange() { m.vim.list, m.vim.added = nil, nil }

// rangeLive 는 같은 탭과 출처의 목록에 초점이 있고 스테이징이나 버리기로 표시가 지워지지 않았는지 확인한다.
func (m *Model) rangeLive() bool {
	if m.vim.list == nil || m.focus != FocusFiles && m.focus != FocusDTree {
		return false
	}
	l := m.listOf(m.focus).l
	return l == m.vim.list && l.key == m.vim.key && l.marks != nil
}

// syncRange 는 시작점과 커서 사이의 파일과 폴더 내용을 표시한다. 범위를 벗어나도 공백이나 a로 만든 표시는 유지한다.
func (m *Model) syncRange() {
	l := m.vim.list
	rows := l.shownRows()
	a := slices.IndexFunc(rows, func(r fileRow) bool {
		if m.vim.adir != "" {
			return r.F < 0 && r.Path == m.vim.adir
		}
		return r.F == m.vim.afi
	})
	c := l.curRow(rows)
	if a < 0 || c < 0 { // 시작 행이 접혔거나 사라졌다.
		m.endRange()
		return
	}
	in := map[string]bool{}
	for _, r := range rows[min(a, c) : max(a, c)+1] {
		fs := l.files[r.Lo:r.Hi]
		if r.F >= 0 {
			fs = l.files[r.F : r.F+1]
		}
		for _, f := range fs {
			in[f.Path] = true
			if !l.marks[f.Path] {
				l.marks[f.Path], m.vim.added[f.Path] = true, true
			}
		}
	}
	for p := range m.vim.added {
		if !in[p] {
			delete(l.marks, p)
			delete(m.vim.added, p)
		}
	}
}

// vimIndicator 는 키 안내 오른쪽에 입력 중인 조합, V 범위 또는 VIM을 표시한다.
func (m *Model) vimIndicator() string {
	switch {
	case !m.vimOn():
		return ""
	case m.mod != nil: // 대화상자의 첫 키 입력에서 열기 전의 키를 버린다.
		return "VIM"
	case m.vim.count > 0 || m.vim.pend != "":
		s := m.vim.pend
		if m.vim.count > 0 {
			s = strconv.Itoa(m.vim.count) + s
		}
		return s
	case m.rangeLive():
		return "-- RANGE --"
	}
	return "VIM"
}

var vimArrowText = strings.NewReplacer("↑↓→", "jkl", "↑↓", "jk", "↓", "j", "←", "h", "→", "l")

// vimHints 는 방향키를 hjkl로 바꾸고 dd, yy와 미커밋 파일의 V를 안내한다.
func vimHints(hs []keyHint, files bool) []keyHint {
	out := make([]keyHint, 0, len(hs)+1)
	for _, h := range hs {
		switch h.k {
		case "":
			h.label = vimArrowText.Replace(h.label)
		case "d", "y":
			h.k += h.k
		}
		out = append(out, h)
		if files && h.k == "a" {
			out = append(out, keyHint{"V", "range"})
		}
	}
	return out
}

// vimHelp 는 Vim 전용 도움말 행이다. 첫 항목은 숫자 이동을 대체하고 선택하면 도움말만 닫는다.
var vimHelp = [][2]string{
	{"ctrl+w hjkl  w", "Jump to the pane in that direction · w next pane"},
	{"gg  G", "Top · bottom"},
	{"ctrl+d  ctrl+u", "Half page down · up · a count before any move repeats it (5j)"},
	{"ctrl+f  ctrl+b", "Page down · up (inside tmux, ctrl+b goes to tmux)"},
	{"n  N", "Next · previous hit of the last search"},
	{"V", "In Files or the diff's file tree: mark a range of uncommitted files with j k · esc to stop"},
	{"za", "Fold or open 'origin only'"},
	{"ctrl+n  ctrl+p", "Move in lists you can type into (commands, help, new tab)"},
}

func vimOnly(k string) bool {
	return slices.ContainsFunc(vimHelp, func(r [2]string) bool { return r[0] == k })
}

// vimHelpKeys 는 Vim용으로 한 번 변환해 둔 도움말 목록이다.
var vimHelpKeys = func() [][2]string {
	keys := map[string]string{"d": "dd", "y": "yy", "↑↓": "jk  ↑↓", "←→  tab": "hl  ←→  tab"}
	var out [][2]string
	for _, r := range helpKeys {
		switch {
		case r[0] == "1–5":
			out = append(out, vimHelp...)
			continue
		case keys[r[0]] != "":
			r[0] = keys[r[0]]
		}
		out = append(out, r)
	}
	return out
}()

// helpRows 는 현재 Vim 설정에 맞는 전체 도움말 키를 반환한다.
func (m *Model) helpRows() [][2]string {
	if m.vimOn() {
		return vimHelpKeys
	}
	return helpKeys
}

func (m *Model) vimScroll(k string, n int) tea.Cmd {
	switch k {
	case "n", "N":
		step := 1
		if k == "N" {
			step = -1
		}
		m.repeatSearch(step)
	case "ctrl+d":
		m.moveBy(n * m.halfPage())
	case "ctrl+u":
		m.moveBy(-n * m.halfPage())
	case "ctrl+f":
		m.moveBy(n * m.page())
	case "ctrl+b":
		m.moveBy(-n * m.page())
	default:
		return m.press(k)
	}
	return nil
}

func (m *Model) isVimCount(k string) bool {
	return len(k) == 1 && (k >= "1" && k <= "9" || k == "0" && m.vim.count > 0) && m.vim.pend == ""
}
