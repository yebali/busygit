package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/state"
)

// 프로젝트마다 탭 하나를 연다. t로 열고 중괄호로 이동하며 x로 닫고 드래그로 순서를 바꾼다.

// tabMsg 는 새 탭으로 열 폴더를 읽은 결과다.
type tabMsg struct {
	dir     string
	d       *Data
	logr    *git.LogReader
	sig     git.Sig
	err     error
	restore bool // 지난번에 열어 둔 탭 복원
}

func (m *Model) curTab() int { return slices.Index(m.tabs, m.tabState) }

func (m *Model) alive(t *tabState) bool { return slices.Contains(m.tabs, t) }

// within 은 t를 현재 탭으로 삼아 f를 실행한다. 백그라운드 응답도 해당 탭에 반영하고 닫힌 탭의 응답은 버린다.
func (m *Model) within(t *tabState, f func() tea.Cmd) tea.Cmd {
	if t == m.tabState {
		return f()
	}
	if !m.alive(t) {
		return nil
	}
	cur := m.tabState
	m.tabState = t
	defer func() { m.tabState = cur }()
	return f()
}

func (m *Model) switchTo(i int) {
	if l := m.searchingFiles(); l != nil {
		l.cancelSearch()
	}
	m.tabState = m.tabs[i]
	m.search, m.ghost = nil, nil
}

// blocked 는 작업 후 현재 저장소를 다시 읽을 수 있도록 작업 중 탭 전환을 막는다.
func (m *Model) blocked() (tea.Cmd, bool) {
	if m.busyOp == "" {
		return nil, false
	}
	return m.toast(ToastTip, "Can't switch tabs now · "+m.busyOp, "Try again when it's done"), true
}

func (m *Model) goTab(i int) tea.Cmd {
	if i == m.curTab() {
		return nil
	}
	if cmd, busy := m.blocked(); busy {
		return cmd
	}
	m.switchTo(i)
	return nil
}

// stepTab 은 중괄호로 이전 또는 다음 탭으로 이동하며 끝에서 처음으로 순환한다.
func (m *Model) stepTab(k string) tea.Cmd {
	n := len(m.tabs)
	if n == 1 {
		return m.toast(ToastTip, "There's only one tab", "Open another with t")
	}
	d := 1
	if k == "{" {
		d = -1
	}
	return m.goTab((m.curTab() + d + n) % n)
}

func (m *Model) closeTab() tea.Cmd {
	if len(m.tabs) == 1 {
		return m.toast(ToastTip, "Didn't close the only tab", "Press q to quit")
	}
	if cmd, busy := m.blocked(); busy {
		return cmd
	}
	i, name := m.curTab(), filepath.Base(m.d.Snap.Dir)
	if m.logr != nil {
		m.logr.Close()
	}
	m.tabs = slices.Delete(m.tabs, i, i+1)
	m.switchTo(max(i-1, 0))
	m.saveTabs()
	return m.toast(ToastOK, "Closed the "+name+" tab")
}

// tabAt 은 dir을 보고 있는 탭의 인덱스를 반환한다. 없으면 -1이다.
func (m *Model) tabAt(dir string) int {
	return slices.IndexFunc(m.tabs, func(t *tabState) bool { return sameDir(t.d.Snap.Dir, dir) || sameDir(t.dir, dir) })
}

// sameDir 은 Git, 셸, 저장한 세션에서 받은 경로를 비교한다. Windows의 경로 표기 차이를 고려한다.
func sameDir(a, b string) bool {
	if a == b || filepath.Separator != '\\' || a == "" || b == "" {
		return a == b
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b || !strings.EqualFold(a, b) {
		return a == b
	}
	// 일부 Windows 디렉터리는 대소문자를 구분한다.
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

func (m *Model) openPicker() tea.Cmd {
	if cmd, busy := m.blocked(); busy {
		return cmd
	}
	return m.open(&picker{base: m.pickerBase()})
}

// openTab 은 dir을 읽어 새 탭에 열고 읽는 동안 탭 표시줄에 진행 상태를 표시한다.
func (m *Model) openTab(dir string) tea.Cmd {
	if m.opening != "" {
		return m.toast(ToastTip, "Still opening "+m.opening)
	}
	spin := m.startSpin()
	m.opening = filepath.Base(dir)
	return tea.Batch(m.loadTab(dir, false), spin)
}

// loadTab 은 dir을 읽어 tabMsg로 반환한다.
func (m *Model) loadTab(dir string, restore bool) tea.Cmd {
	return m.command(func(ctx context.Context) tea.Msg {
		sig, _ := git.ReadSig(ctx, dir) // 읽기 직전에 기록해 이후 변경을 다음 확인에서 감지한다.
		d, lr, err := loadData(ctx, dir, nil)
		return tabMsg{dir: dir, d: d, logr: lr, sig: sig, err: err, restore: restore}
	})
}

// spinning 은 작업 실행이나 탭 열기 및 복원으로 진행 표시가 필요한지 확인한다.
func (m *Model) spinning() bool {
	return m.busyOp != "" || m.opening != "" || len(m.pending) > 0 || slices.ContainsFunc(m.tabs, func(t *tabState) bool { return t.bgFetch })
}

// startSpin 은 작업 시작 전에 진행 표시 타이머를 시작한다. 이미 실행 중이면 추가하지 않는다.
func (m *Model) startSpin() tea.Cmd {
	if m.spinning() {
		return nil
	}
	return m.after(80*time.Millisecond, spinTick{})
}

func (m *Model) applyTab(msg tabMsg) tea.Cmd {
	if msg.restore {
		return m.applyRestore(msg)
	}
	m.opening = ""
	name := filepath.Base(msg.dir)
	if errors.Is(msg.err, git.ErrNotRepo) {
		return m.toast(ToastErr, name+" isn't a git repository")
	}
	if msg.err != nil {
		return m.toast(ToastErr, errLines(msg.err)...)
	}
	if i := m.tabAt(msg.d.Snap.Dir); i >= 0 { // 복원 중이던 탭을 먼저 직접 열었다.
		msg.logr.Close()
		return m.goTab(i)
	}
	m.remember(msg.d.Snap.Dir)
	t := &tabState{dir: msg.dir, d: msg.d, logr: msg.logr, sig: msg.sig}
	m.tabs = append(m.tabs, t)
	m.saveTabs()
	hint := "Switch tabs with { }"
	if m.busyOp == "" {
		m.switchTo(len(m.tabs) - 1)
	} else { // 작업 중이면 탭만 열고 전환하지 않는다.
		hint = "Switch to it with { } when the current task is done"
	}
	m.within(t, func() tea.Cmd { m.initTab(); return nil })
	return tea.Batch(readMoreIf(msg.logr), m.toast(ToastOK, "Opened "+name+" in a new tab", hint))
}

// applyRestore 는 현재 탭을 유지하면서 복원한 탭을 저장된 위치에 끼워 넣는다.
func (m *Model) applyRestore(msg tabMsg) tea.Cmd {
	m.pending = without(m.pending, msg.dir)
	defer m.saveTabs() // 열 수 없는 폴더는 목록에서 뺀다.
	if msg.err != nil {
		why := errLines(msg.err)
		if _, err := os.Stat(msg.dir); err != nil {
			why = []string{"The folder is gone."}
		} else if errors.Is(msg.err, git.ErrNotRepo) {
			why = []string{"It's no longer a git repository."}
		}
		return m.toast(ToastTip, append([]string{"Couldn't reopen the " + filepath.Base(msg.dir) + " tab"}, why...)...)
	}
	if m.tabAt(msg.d.Snap.Dir) >= 0 { // 복원 도중 직접 연 탭
		msg.logr.Close()
		return nil
	}
	t := &tabState{dir: msg.dir, d: msg.d, logr: msg.logr, sig: msg.sig}
	rank := func(t *tabState) int {
		if i := slices.IndexFunc(m.order, func(p string) bool { return sameDir(p, t.d.Snap.Dir) || sameDir(p, t.dir) }); i >= 0 {
			return i
		}
		return len(m.order) // 저장 목록에 없는 시작 폴더는 마지막에 놓는다.
	}
	at := slices.IndexFunc(m.tabs, func(x *tabState) bool { return rank(x) > rank(t) })
	if at < 0 {
		at = len(m.tabs)
	}
	m.tabs = slices.Insert(m.tabs, at, t)
	m.within(t, func() tea.Cmd { m.initTab(); return nil })
	return readMoreIf(msg.logr)
}

func tabsPath(statePath string) string { return filepath.Join(filepath.Dir(statePath), "tabs.json") }

// restoreTabs 는 New에서 복원할 탭 중 아직 열지 않은 탭을 대기열에 넣는다. Init에서 대기열을 읽는다.
func (m *Model) restoreTabs() {
	m.order = state.LoadDirs(tabsPath(m.statePath))
	// 같은 저장소의 다른 작업 트리에서 시작하면 저장된 탭 자리를 이어받아 중복으로 열지 않는다.
	if s := m.d.Snap; !slices.ContainsFunc(m.order, func(p string) bool { return sameDir(p, s.Dir) }) {
		if i := slices.IndexFunc(m.order, func(p string) bool {
			return slices.ContainsFunc(s.Worktrees, func(w *git.Worktree) bool { return sameDir(w.Path, p) })
		}); i >= 0 {
			m.order[i] = s.Dir
		}
	}
	for _, p := range m.order {
		if m.tabAt(p) < 0 && !slices.ContainsFunc(m.pending, func(dir string) bool { return sameDir(dir, p) }) {
			m.pending = append(m.pending, p)
		}
	}
	m.saveTabs()
}

// saveTabs 는 열린 탭의 폴더를 순서대로 저장한다. 복원 도중 종료해도 이전 목록이 남도록 저장을 미루며 저장 실패는 알리지 않는다.
func (m *Model) saveTabs() {
	if m.statePath == "" || len(m.pending) > 0 {
		return
	}
	dirs := make([]string, len(m.tabs))
	for i, t := range m.tabs {
		dirs[i] = t.d.Snap.Dir
	}
	_ = state.SaveDirs(tabsPath(m.statePath), dirs)
}

const recentMax = 8

func recentPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "recent.json")
}

// setRecent 는 최근 목록을 바꾸고 저장한다. 저장에 실패해도 알림 없이 이번 실행에서 목록을 유지한다.
func (m *Model) setRecent(dirs []string) {
	dirs = dirs[:min(len(dirs), recentMax)]
	if slices.Equal(dirs, m.recent) {
		return
	}
	if m.recent = dirs; m.statePath != "" {
		_ = state.SaveDirs(recentPath(m.statePath), m.recent)
	}
}

func (m *Model) remember(dir string) {
	m.setRecent(append([]string{dir}, without(m.recent, dir)...))
}

func (m *Model) forget(dir string) { m.setRecent(without(m.recent, dir)) }

func without(dirs []string, dir string) []string {
	return slices.DeleteFunc(slices.Clone(dirs), func(s string) bool { return sameDir(s, dir) })
}

// 상단 탭 표시줄

// shortName 은 탭 이름의 앞 단어부터 줄인다.
func shortName(nm string) string {
	w := strings.Split(nm, "-")
	for len(w) > 1 && len(strings.Join(w, "-")) > 12 {
		w = w[1:]
	}
	s := strings.Join(w, "-")
	if s == nm {
		return nm
	}
	if r := []rune(s); len(r) > 12 {
		s = string(r[len(r)-11:])
	}
	return "…" + s
}

// renderTabs 는 프로젝트별 탭을 그리고 현재 탭을 배경색으로 구분한다. 공간이 부족하면 가져오기 표시와 브랜치를 빼고 이름을 줄인 뒤 현재 탭 주변만 표시한다.
func (m *Model) renderTabs(w int) string {
	head := fg(cBg).bold().on(cKey).r(" busygit ") + " "
	plus := fg(cKey).on(cBg2).r(" + New tab ") + fg(cKey).bold().r(" t")
	switch {
	case m.opening != "":
		plus = fg(cKey).bold().on(cBg2).r(" " + m.spinner() + " Opening " + m.opening + "… ")
	case len(m.pending) > 0:
		plus = fg(cKey).bold().on(cBg2).r(" " + m.spinner() + " Reopening " + count(len(m.pending), "tab") + "… ")
	}
	right := fg(cMut).r("origin  last fetch " + ago(m.now(), m.d.Snap.FetchedAt))
	switch {
	case m.busyOp != "":
		right = fg(cKey).r(m.spinner() + " " + m.busyOp + "…")
	case m.bgFetch:
		right = fg(cMut).r("origin  fetching…")
	case m.fetchFailed:
		right += fg(cDim).r(" · fetch failed")
	}
	cur, n := m.curTab(), len(m.tabs)
	sw := ansi.StringWidth
	room := w - sw(head) - sw(plus) - 1
	labs, showR, lv := m.fitTabs(w, cur, room, right)
	from, to := visibleTabs(labs, cur, room, lv)
	m.tabSpans = make([]Rect, n)
	var b strings.Builder
	b.WriteString(head)
	x := sw(head)
	put := func(s string) { b.WriteString(s); x += sw(s) }
	if from > 0 {
		put(fg(cKey).r(fmt.Sprintf("‹%d ", from)))
	}
	for i := from; i < to; i++ {
		lw := sw(labs[i])
		m.tabSpans[i] = Rect{x, 0, lw, 1}
		m.hit(m.tabSpans[i], func(m *Model) tea.Cmd { return m.goTab(i) })
		if i == cur {
			m.hit(Rect{x + lw - 2, 0, 2, 1}, func(m *Model) tea.Cmd { return m.closeTab() })
		}
		put(labs[i] + " ")
	}
	if to < n {
		put(fg(cKey).r(fmt.Sprintf("%d› ", n-to)))
	}
	if m.opening == "" {
		m.hit(Rect{x, 0, sw(plus), 1}, func(m *Model) tea.Cmd { return m.press("t") })
	}
	put(plus)
	if showR && x+sw(right)+2 <= w {
		put(strings.Repeat(" ", w-x-sw(right)-1) + right)
	}
	return fit(b.String(), w)
}

// mouseTab 은 탭 표시줄에서 드래그로 순서를 바꾼다. 처음 누르면 클릭처럼 탭을 전환한다.
func (m *Model) mouseTab(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		mm := msg.Mouse()
		for i, r := range m.tabSpans {
			if mm.Button == tea.MouseLeft && in(r, mm.X, mm.Y) {
				m.tabDrag = m.tabs[i]
			}
		}
	case tea.MouseMotionMsg:
		t, mm := m.tabDrag, msg.Mouse()
		if t == nil || mm.Button != tea.MouseLeft { // 창 밖에서 놓으면 해제 이벤트가 오지 않는다.
			m.tabDrag = nil
			return nil, false
		}
		if i := slices.Index(m.tabs, t); i >= 0 && m.tabSpans != nil {
			if to := m.tabTarget(i, mm.X); to != i {
				m.tabs = slices.Insert(slices.Delete(m.tabs, i, i+1), to, t)
				m.tabSpans = nil
				m.saveTabs() // 드래그 종료를 놓쳐도 순서가 남도록 이동할 때마다 저장한다.
			}
		}
		return nil, true
	case tea.MouseReleaseMsg:
		if m.tabDrag != nil {
			m.tabDrag = nil
			return nil, true
		}
	}
	return nil, false
}

// tabTarget 은 i번 탭을 x로 끌었을 때의 위치를 반환한다. 이웃 탭 중앙을 넘어야 자리를 바꿔 너비가 달라도 왕복하지 않게 한다.
func (m *Model) tabTarget(i, x int) int {
	to := i
	for j, r := range m.tabSpans {
		if r.W == 0 {
			continue
		}
		if mid := r.X + r.W/2; j > i && x >= mid || j < i && x < mid && to == i {
			to = j
		}
	}
	return to
}

// 브랜치 창 위의 폴더 창

// pathLine 은 앞부분을 말줄임표로 줄여 경로를 w칸에 맞추고 마지막 폴더명을 강조한다.
func pathLine(p string, w int) string {
	name := filepath.Base(p)
	dir, room := strings.TrimSuffix(p, name), max(w-ansi.StringWidth(name), 0)
	if dw := ansi.StringWidth(dir); dw > room {
		dir = ansi.TruncateLeft(dir, dw-room+1, "…")
	}
	return fg(cMut).r(dir) + fg(cFg).bold().r(name)
}

func (m *Model) renderWD(r Rect) []string {
	on, s := m.focus == FocusWD, m.d.Snap
	right := fg(cDim).r(" " + count(len(s.Branches), "branch") + " ")
	if !sameDir(s.Dir, s.Top) {
		right = fg(cWt).r(" worktree ")
	}
	lead := " " + fg(cConn).r("▸ ")
	if on {
		lead = fg(cKey).r("▌▸ ")
	}
	in := r.W - 2
	room := in - 3 - ansi.StringWidth(right)
	if room < ansi.StringWidth(filepath.Base(s.Dir))+2 { // 좁으면 오른쪽 표시보다 폴더명을 우선한다.
		right, room = "", in-3
	}
	path := lead + pathLine(home(s.Dir), max(room, 4))
	line := fit(path, in-ansi.StringWidth(right)) + right
	m.anchorAt(FocusWD, true, r.X+1+min(ansi.StringWidth(path), in-ansi.StringWidth(right)), r.Y+1)
	if on {
		line = paint(line, cSel) // 색을 입힌 부분 뒤에도 배경을 이어 준다.
	}
	m.hit(r, func(m *Model) tea.Cmd { m.focus = FocusWD; return m.openPicker() })
	hint := fg(cKey).bold().r("enter") + fg(cMut).r(" open in a new tab")
	return box(r, 1, "Folder", hint, "", on, []string{line})
}

func (m *Model) wdKey(k string) (tea.Cmd, bool) {
	switch k {
	case "enter", "space":
		return m.openPicker(), true
	case "down", "right":
		m.focus = FocusTree
	case "up", "left":
	default:
		return nil, false
	}
	return nil, true
}

// 새 탭에서 열기

// pkRow 는 폴더 선택 목록의 한 행이다.
type pkRow struct {
	path, sec, br string // 저장소이면 현재 브랜치
	git, wt, gone bool
}

// picker 는 최근 폴더, 같은 폴더의 항목과 작업 트리를 한 목록에 표시한다. ~나 /로 경로 검색을 시작하고 Tab으로 완성한다.
type picker struct {
	q    string
	i    int
	base []pkRow  // 창을 열 때 읽어 두는 이름 검색용 목록
	memo struct { // 현재 검색어의 결과로 setQ에서 비운다.
		rows []pkRow
		ok   bool
	}
	ls struct { // 입력할 때마다 다시 읽지 않도록 보관한 경로 검색용 폴더 목록
		dir  string
		rows []pkRow
	}
}

// rowOf 는 폴더 존재 여부와 저장소 및 작업 트리 여부, 현재 브랜치를 읽는다.
func rowOf(p, sec string) pkRow {
	if _, err := os.Stat(p); err != nil {
		return pkRow{path: p, sec: sec, gone: true}
	}
	return repoRow(p, sec)
}

// repoRow 는 기존 폴더의 저장소와 작업 트리 여부 및 현재 브랜치를 읽는다.
func repoRow(p, sec string) pkRow {
	r := pkRow{path: p, sec: sec}
	g, err := os.Stat(filepath.Join(p, ".git"))
	if err != nil {
		return r
	}
	r.git, r.wt = true, !g.IsDir()
	r.br = headBranch(p, g.IsDir())
	return r
}

// headBranch 는 목록을 즉시 표시하도록 Git 실행 없이 HEAD 파일에서 브랜치를 읽는다. 분리된 HEAD이거나 읽지 못하면 빈 문자열이다.
func headBranch(dir string, isDir bool) string {
	gd := filepath.Join(dir, ".git")
	if !isDir { // 작업 트리의 .git 파일에는 gitdir 경로가 있다.
		b, err := fs.ReadFile(os.DirFS(dir), ".git")
		if err != nil {
			return ""
		}
		v, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
		if !ok {
			return ""
		}
		if !filepath.IsAbs(v) {
			v = filepath.Join(dir, v)
		}
		gd = v
	}
	b, err := fs.ReadFile(os.DirFS(gd), "HEAD")
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: refs/heads/")
	if !ok {
		return ""
	}
	return ref
}

func (m *Model) pickerBase() []pkRow {
	s := m.d.Snap
	seen := map[string]bool{}
	var out []pkRow
	add := func(r pkRow) {
		if p := filepath.Clean(r.path); !seen[p] {
			seen[p] = true
			out = append(out, r)
		}
	}
	for _, p := range m.recent {
		add(rowOf(p, "Recent"))
	}
	parent := filepath.Dir(s.Dir)
	for _, r := range listDirs(parent, "Same folder · "+home(parent)) {
		if r.git {
			add(r)
		}
	}
	for _, w := range s.Worktrees { // 이미 읽은 작업 트리 목록에 브랜치가 있다.
		if !sameDir(w.Path, s.Dir) {
			add(pkRow{path: w.Path, sec: "worktree · " + s.Name, br: w.Branch, git: true, wt: !w.Main})
		}
	}
	return out
}

// listDirs 는 숨김 폴더까지 포함해 dir의 폴더를 행으로 반환한다.
func listDirs(dir, sec string) []pkRow {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []pkRow
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if e.Type()&os.ModeSymlink != 0 { // 심볼릭 링크는 대상이 폴더일 때만 포함한다.
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				continue
			}
		} else if !e.IsDir() {
			continue
		}
		out = append(out, repoRow(p, sec))
	}
	return out
}

func pathMode(q string) bool {
	return strings.HasPrefix(q, "~") || strings.HasPrefix(filepath.ToSlash(q), "/") || filepath.IsAbs(q)
}

func expand(p string) string {
	if rest, ok := strings.CutPrefix(p, "~"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			return h + rest
		}
	}
	return p
}

// pathRows 는 마지막 / 앞의 폴더에서 뒤에 입력한 글자로 시작하는 폴더를 찾는다.
func (pk *picker) pathRows(q string) []pkRow {
	dir, pre := filepath.Split(filepath.FromSlash(q))
	if dir == "" {
		dir, pre = "~", ""
	}
	if pk.ls.rows == nil || pk.ls.dir != dir {
		pk.ls.dir, pk.ls.rows = dir, listDirs(expand(dir), strings.TrimSuffix(filepath.ToSlash(dir), "/")+"/")
	}
	var out []pkRow
	for _, r := range pk.ls.rows {
		n := filepath.Base(r.path)
		if (!strings.HasPrefix(n, ".") || strings.HasPrefix(pre, ".")) && strings.HasPrefix(strings.ToLower(n), strings.ToLower(pre)) {
			out = append(out, r)
		}
	}
	return out
}

func (pk *picker) rows() []pkRow {
	if pk.memo.ok {
		return pk.memo.rows
	}
	q := strings.TrimSpace(pk.q)
	var out []pkRow
	if pathMode(q) {
		out = pk.pathRows(q)
	} else {
		// 입력한 글자로 시작하는 이름을 우선한다. 그룹 제목이 반복되지 않게 해당 그룹 전체를 앞으로 옮긴다.
		lq := strings.ToLower(q)
		starts := func(r pkRow) int {
			if strings.HasPrefix(strings.ToLower(filepath.Base(r.path)), lq) {
				return 0
			}
			return 1
		}
		sec, best := map[string]int{}, map[string]int{}
		for _, r := range pk.base {
			if strings.Contains(strings.ToLower(filepath.Base(r.path)+" "+home(r.path)), lq) {
				out = append(out, r)
				if _, ok := sec[r.sec]; !ok {
					sec[r.sec], best[r.sec] = len(sec), 1
				}
				best[r.sec] = min(best[r.sec], starts(r))
			}
		}
		slices.SortStableFunc(out, func(a, b pkRow) int {
			return cmp.Or(cmp.Compare(best[a.sec], best[b.sec]), cmp.Compare(sec[a.sec], sec[b.sec]), cmp.Compare(starts(a), starts(b)))
		})
	}
	pk.memo.rows, pk.memo.ok = out, true
	return out
}

func (pk *picker) setQ(q string) { pk.q, pk.i, pk.memo.ok = q, 0, false }

func (pk *picker) key(m *Model, k string) tea.Cmd {
	rows := pk.rows()
	switch k {
	case "esc":
		if pk.q != "" {
			pk.setQ("")
		} else {
			m.closeModal()
		}
	case "up":
		pk.i = max(pk.i-1, 0)
	case "down":
		pk.i = min(pk.i+1, max(len(rows)-1, 0))
	case "tab":
		switch {
		case !pathMode(strings.TrimSpace(pk.q)):
			pk.setQ(strings.TrimSuffix(filepath.ToSlash(home(filepath.Dir(m.d.Snap.Dir))), "/") + "/")
		case pk.i < len(rows):
			q := filepath.ToSlash(home(rows[pk.i].path))
			if !rows[pk.i].git {
				q += "/"
			}
			pk.setQ(q)
		}
	case "enter":
		if pk.i < len(rows) {
			return pk.enter(m, rows[pk.i])
		}
	default:
		if q, ok := editText(pk.q, k); ok {
			pk.setQ(q)
		}
	}
	return nil
}

func (pk *picker) paste(_ *Model, s string) tea.Cmd { pk.setQ(pk.q + s); return nil }

// enter 는 열린 탭으로 이동하거나 저장소를 새 탭에서 연다. 일반 폴더는 들어가고 사라진 폴더는 최근 목록에서 뺀다.
func (pk *picker) enter(m *Model, r pkRow) tea.Cmd {
	if i := m.tabAt(r.path); i >= 0 {
		m.closeModal()
		if i == m.curTab() {
			return nil
		}
		m.switchTo(i)
		return m.toast(ToastTip, "Already open, so switched to the "+filepath.Base(r.path)+" tab")
	}
	if _, err := os.Stat(r.path); err != nil {
		m.forget(r.path)
		pk.base = slices.DeleteFunc(pk.base, func(x pkRow) bool { return x.path == r.path })
		pk.setQ(pk.q)
		return m.toast(ToastErr, home(r.path)+" doesn't exist", "It was probably moved or deleted. Removed it from Recent")
	}
	if !r.git {
		pk.setQ(filepath.ToSlash(home(r.path)) + "/")
		return nil
	}
	m.closeModal()
	return m.openTab(r.path)
}

func (pk *picker) view(m *Model) []string {
	w := min(96, m.w-2)
	in := w - 2
	q := strings.TrimSpace(pk.q)
	pm, rows := pathMode(q), pk.rows()
	var body []string
	if pk.q != "" {
		body = append(body, " "+fg(cKey).bold().r("›")+" "+pk.q+fg(cKey).r("▏"))
	} else {
		body = append(body, " "+fg(cKey).bold().r("›")+" "+fg(cKey).r("▏")+fg(cDim).r("Search by name, or type a path starting with ~/"))
	}
	sep := fg(cLine).r(strings.Repeat("─", in))
	body = append(body, sep)
	type item struct {
		hdr string
		i   int
	}
	var list []item
	sel := 0
	for i, r := range rows {
		if i == 0 || rows[i-1].sec != r.sec {
			list = append(list, item{hdr: r.sec, i: -1})
		}
		if i == pk.i {
			sel = len(list)
		}
		list = append(list, item{i: i})
	}
	nq := q
	if pm {
		_, nq = filepath.Split(filepath.FromSlash(q))
	}
	if len(rows) == 0 { // 입력 줄에 경로가 있으므로 반복 표시하지 않는다.
		msg := fmt.Sprintf("No project matches ‘%s’ · press tab to search by path", q)
		switch {
		case pm && nq != "":
			msg = fmt.Sprintf("No folder starts with ‘%s’", nq)
		case pm:
			msg = "No folders in here"
		}
		body = append(body, " "+fg(cMut).r(msg))
	}
	lh := max(min(len(list), m.h-12), 3)
	top := max(min(sel-lh/2, len(list)-lh), 0)
	for _, it := range list[top:min(top+lh, len(list))] {
		if it.i < 0 {
			body = append(body, " "+fg(cDim).r(it.hdr))
			continue
		}
		r, on := rows[it.i], it.i == pk.i
		line := m.pickerLine(r, nq, in, pm, on)
		body = append(body, line)
		m.hit(Rect{1, len(body), in, 1}, func(m *Model) tea.Cmd {
			if pk.i == it.i {
				return pk.enter(m, r)
			}
			pk.i = it.i
			return nil
		})
	}
	k := func(s string) string { return fg(cKey).bold().r(s) }
	foot := " " + k("↑↓") + fg(cMut).r(" choose  ") + k("enter") + fg(cMut).r(" open  ") + k("tab") + fg(cMut).r(" search by path  open projects switch to their tab")
	if pm {
		foot = " " + k("↑↓") + fg(cMut).r(" choose  ") + k("tab") + fg(cMut).r(" complete  ") + k("enter") + fg(cMut).r(" open (or go into a folder)")
	}
	body = append(body, sep, foot)
	hint := k("esc") + fg(cMut).r(" close")
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r("Open in a new tab"), hint, "", body)
}

// 한글 입력 모드의 단축키

// jamoKeys 는 두벌식 자모와 같은 자리에 있는 영문 키를 연결한다.
var jamoKeys = map[rune]string{
	'ㅂ': "q", 'ㅈ': "w", 'ㄷ': "e", 'ㄱ': "r", 'ㅅ': "t", 'ㅛ': "y", 'ㅕ': "u", 'ㅑ': "i", 'ㅐ': "o", 'ㅔ': "p",
	'ㅁ': "a", 'ㄴ': "s", 'ㅇ': "d", 'ㄹ': "f", 'ㅎ': "g", 'ㅗ': "h", 'ㅓ': "j", 'ㅏ': "k", 'ㅣ': "l",
	'ㅋ': "z", 'ㅌ': "x", 'ㅊ': "c", 'ㅍ': "v", 'ㅠ': "b", 'ㅜ': "n", 'ㅡ': "m",
	'ㅃ': "Q", 'ㅉ': "W", 'ㄸ': "E", 'ㄲ': "R", 'ㅆ': "T", 'ㅒ': "O", 'ㅖ': "P",
}

// latinKey 는 자모 하나를 영문 키로 읽는다. 터미널이 보낸 BaseCode를 우선하고 없으면 두벌식 위치를 쓴다.
func latinKey(msg tea.KeyPressMsg, k string) string {
	r := []rune(msg.Text)
	if len(r) != 1 {
		return k
	}
	l, ok := jamoKeys[r[0]]
	if !ok {
		return k
	}
	if b := msg.BaseCode; b >= 'a' && b <= 'z' {
		l = string(b)
		if msg.Mod.Contains(tea.ModShift) {
			l = strings.ToUpper(l)
		}
	}
	return l
}

func (m *Model) tabLabel(i, lv, cur int) string { // 0은 이름과 브랜치, 1은 이름, 2는 줄인 이름
	s, on := m.tabs[i].d.Snap, i == cur
	st := fg(cMut).on(cBg2)
	if on {
		st = fg(cInk).bold().on(cFocus)
	}
	name := filepath.Base(s.Dir)
	if lv >= 2 {
		name = shortName(name)
	}
	out := st.r(" " + name)
	if lv == 0 && s.Here != "" {
		bs := fg(mix(cWt, cBg, 0.6)).on(cBg2)
		switch {
		case on && m.hereFlash:
			bs = fg(cInk).bold().on(cKey)
		case on:
			bs = fg(cInk).on(cFocus)
		}
		out += bs.r(" ✓" + s.Here)
	}
	out += st.r(" ")
	if on {
		out += fg(mix(cInk, cFocus, 0.6)).on(cFocus).r("× ")
	}
	return out
}

func visibleTabs(labs []string, cur, room, lv int) (int, int) {
	n, sw := len(labs), ansi.StringWidth
	from, to := 0, n
	if lv > 2 { // 현재 탭 주변과 양쪽에 숨은 탭 수만 표시한다.
		from, to = cur, cur
		used := sw(labs[cur]) + 1 + 8
		for {
			if l, r := from-1, to+1; r < n && used+sw(labs[r])+1 <= room {
				to, used = r, used+sw(labs[r])+1
			} else if l >= 0 && used+sw(labs[l])+1 <= room {
				from, used = l, used+sw(labs[l])+1
			} else {
				break
			}
		}
		to++
	}

	return from, to
}

func (m *Model) fitTabs(w, cur, room int, right string) ([]string, bool, int) {
	sw, n := ansi.StringWidth, len(m.tabs)
	labs := make([]string, n)
	sum := func() int {
		t := 0
		for _, l := range labs {
			t += sw(l) + 1
		}
		return t
	}
	showR, lv := w >= 110, 0
	for ; lv <= 2; lv++ {
		for i := range labs {
			labs[i] = m.tabLabel(i, lv, cur)
		}
		if showR && sum()+sw(right)+2 <= room {
			break
		}
		if showR = false; sum() <= room {
			break
		}
	}

	return labs, showR, lv
}

func (m *Model) pickerTag(r pkRow) string {
	var tag string
	switch {
	case r.gone:
		tag = fg(cErr).r(" gone ")
	case m.tabAt(r.path) >= 0:
		tag = fg(cInk).bold().on(cFocus).r(" open ")
	case r.wt:
		tag = fg(mix(cWt, cBg, 0.75)).r(" worktree ✓" + r.br + " ")
	case r.git && r.br != "":
		tag = fg(cDim).r(" ✓" + r.br + " ")
	case !r.git:
		tag = fg(cDim).r(" folder ")
	}

	return tag
}

func (m *Model) pickerLine(r pkRow, nq string, in int, pm, on bool) string {
	name := filepath.Base(r.path)
	ic, st := fg(cConn).r(" ▸ "), fg(cMut)
	switch {
	case r.gone:
		ic, st = fg(cDim).r(" ▸ "), fg(cDim)
	case r.git:
		ic, st = fg(cAhead).r(" ● "), fg(cFg)
		if on {
			st = st.bold()
		}
	}
	nm := st.r(name)
	if sc, idx := fuzzy(nq, name); sc >= 60 { // 입력한 글자에 밑줄을 긋는다.
		nm = markAt(name, idx, st)
	}
	mark := " "
	if on {
		mark = fg(cKey).r("▌")
	}
	left := mark + ic + nm
	if !pm {
		left += "  " + fg(cDim).r(home(r.path))
	}
	tag := m.pickerTag(r)
	line := fit(left, max(in-ansi.StringWidth(tag)-1, 0)) + " " + tag
	line = fit(line, in)
	if on {
		line = paint(line, cSel)
	}

	return line
}
