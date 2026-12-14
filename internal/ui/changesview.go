package ui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// chgSource 는 변경 파일의 출처다. Hash가 비면 Dir의 미커밋 변경을 읽는다.
type chgSource struct{ Key, Hash, Dir string }

type changesMsg struct {
	tab   *tabState
	list  *fileList // 읽기를 요청한 목록
	key   string
	gen   int
	edits int // 읽기 시작 시점의 fEdits
	files []git.FileChange
	err   error
}

// diffView 는 검색을 취소할 때 원래 보던 파일과 스크롤 위치를 함께 복원한다.
type diffView struct {
	diff    git.FileDiff
	diffKey string
	diffGen int
	dTop    int
}

type diffMsg struct {
	tab *tabState
	key string
	gen int
	d   git.FileDiff
	err error
}

func defaultReadFiles(ctx context.Context, src chgSource) ([]git.FileChange, error) {
	r := git.Runner{Dir: src.Dir}
	if src.Hash != "" {
		return git.CommitFiles(ctx, r, src.Hash)
	}
	return git.WorktreeFiles(ctx, r)
}

func defaultReadDiff(ctx context.Context, src chgSource, f git.FileChange) (git.FileDiff, error) {
	r := git.Runner{Dir: src.Dir}
	if src.Hash != "" {
		return git.CommitDiff(ctx, r, src.Hash, f)
	}
	return git.WorktreeDiff(ctx, r, f)
}

// wtChanges 는 브랜치명을 제목으로 작업 트리의 미커밋 변경을 반환한다. 작업 트리나 변경이 없으면 안내 문구를 반환한다.
func wtChanges(name string, wt *git.Worktree) (chgSource, string, string) {
	title := "Uncommitted · " + name
	switch {
	case wt == nil:
		return chgSource{}, title, "No worktree, so no uncommitted changes"
	case wt.Dirty == 0:
		return chgSource{}, title, "No uncommitted changes"
	}
	return chgSource{Key: "~" + wt.Path, Dir: wt.Path}, title, ""
}

// wtSrc 는 현재 탭 폴더의 미커밋 변경으로 3번 파일 창의 출처다.
func (m *Model) wtSrc() (chgSource, string, string) {
	name := "detached HEAD"
	if b := m.here(); b != nil {
		name = b.Name
	}
	return wtChanges(name, m.hereWT())
}

// pickSrc 는 선택한 브랜치의 미커밋 변경 또는 선택한 커밋의 변경을 반환한다. 읽을 내용이 없으면 사유를 반환한다.
func (m *Model) pickSrc() (chgSource, string, string) {
	var b *git.Branch
	if !m.srcBranch {
		if c := m.commit(m.gCursor); c != nil {
			if c.WIP == "" {
				return chgSource{Key: c.Hash, Hash: c.Hash, Dir: m.d.Snap.Top}, "Changes · " + short(c.Hash), ""
			}
			b = m.d.Snap.Get(c.WIP)
		}
	}
	if b == nil {
		b = m.selected()
	}
	if b == nil {
		if h, l := m.selRef(); h != "" {
			return chgSource{Key: h, Hash: h, Dir: m.d.Snap.Top}, "Changes · " + short(h) + " · " + l, ""
		}
		if m.sel == originGroup {
			return chgSource{}, "Changes", "enter folds or opens the origin only group"
		}
		if m.tagView {
			return chgSource{}, "Changes", "No tag selected"
		}
		return chgSource{}, "Changes", "No branch selected"
	}
	return wtChanges(b.Name, b.WT)
}

// listView 는 파일 목록과 변경 출처 또는 빈 사유, 제목, 왼쪽 키로 돌아갈 창을 담는다.
type listView struct {
	l            *fileList
	src          chgSource
	title, empty string
	back         Focus
}

// listOf 는 초점이 있는 파일 목록을 반환한다. 파일 창과 변경 내용 창이 같은 변경을 표시하면 목록과 커서를 공유한다.
func (m *Model) listOf(f Focus) listView {
	ws, wt, we := m.wtSrc()
	switch {
	case f == FocusFiles:
		return listView{&m.wt, ws, wt, we, FocusTree}
	case m.diffFrom3:
		return listView{&m.wt, ws, wt, we, FocusFiles}
	}
	v := listView{l: &m.pick, back: FocusGraph}
	if m.srcBranch {
		v.back = FocusTree
	}
	if v.src, v.title, v.empty = m.pickSrc(); v.src.Key != "" && v.src.Key == ws.Key {
		v.l = &m.wt
	}
	return v
}

// diffOnly 는 파일 창을 트리 대신 사용해 변경 내용만 표시할지 판단한다.
func (m *Model) diffOnly() bool { return m.listOf(FocusDTree).l == &m.wt }

// diffRects 는 변경 내용 창의 실제 배치를 계산한다. 트리를 생략하면 트리 너비는 0이다.
func (m *Model) diffRects(r Rect) (tree, diff Rect) {
	tree, diff = splitDiff(r)
	if m.diffOnly() {
		return Rect{}, Rect{r.X + 1, r.Y + 1, r.W - 2, diff.H}
	}
	return tree, diff
}

// has 는 표시할 파일이 있는지 반환한다. 읽는 중에는 known이 false다.
func (v listView) has() (has, known bool) {
	switch {
	case v.empty != "":
		return false, true
	case v.src.Key == v.l.key:
		return len(v.l.files) > 0, true
	}
	return false, false
}

// hasFiles 는 변경 내용 창의 표시 여부를 정한다. 깜빡임을 막기 위해 읽는 중에는 현재 배치를 유지하고 추정값을 반환한다.
func (m *Model) hasFiles() (has, known bool) {
	v := m.listOf(FocusDTree)
	if has, known = v.has(); !known {
		has = v.src.Hash == "" || m.p.DH > 0
	}
	return has, known
}

// syncChanges 는 아직 읽지 않은 목록과 변경 내용을 요청한다. 상태를 다시 읽을 때마다 작업 트리 변경도 갱신한다.
func (m *Model) syncChanges() tea.Cmd {
	var cmds []tea.Cmd
	for _, f := range []Focus{FocusFiles, FocusDTree} { // 같은 목록을 공유해도 readList가 중복 요청을 건너뛴다.
		if v := m.listOf(f); v.empty == "" {
			cmds = append(cmds, m.readList(v.l, v.src))
		}
	}
	v := m.listOf(FocusDTree)
	if f, ok := v.l.cur(v.src); ok { // 폴더 행에는 변경 내용이 없다.
		gen := srcGen(m, v.src)
		dk := v.src.Key + "\x00" + f.Path
		if dk == m.diffKey && gen == m.diffGen {
			m.diffWant = ""
		} else if dk != m.diffWant || gen != m.diffWantGen {
			m.diffWant, m.diffWantGen = dk, gen
			read, tab, src := m.readDiff, m.tabState, v.src
			cmds = append(cmds, func() tea.Msg {
				d, err := read(context.Background(), src, f)
				return diffMsg{tab: tab, key: dk, gen: gen, d: d, err: err}
			})
		}
	} else {
		m.diffWant = ""
	}
	return tea.Batch(cmds...)
}

// srcGen 은 파일 목록이 속한 상태 세대를 반환한다. 커밋은 고정되고 미커밋 변경은 상태를 읽을 때마다 바뀐다.
func srcGen(m *Model, src chgSource) int {
	if src.Hash != "" {
		return 0
	}
	return m.gen
}

// readList 는 이미 읽었거나 읽는 중인 경우를 제외하고 src의 파일을 l로 읽는다.
func (m *Model) readList(l *fileList, src chgSource) tea.Cmd {
	gen := srcGen(m, src)
	if src.Key == l.key && gen == l.gen {
		// 다른 커밋을 읽는 사이 원래 커밋으로 돌아왔다면 늦게 온 응답을 버린다.
		l.want = ""
		return nil
	}
	if src.Key == l.want && gen == l.wantGen {
		return nil
	}
	l.want, l.wantGen = src.Key, gen
	read, edits, tab := m.readFiles, m.fEdits, m.tabState
	if len(m.stageQ) > 0 {
		edits = -1 // 화면의 스테이징을 Git이 처리 중이므로 이 결과는 이미 오래됐다.
	}
	return func() tea.Msg {
		fs, err := read(context.Background(), src)
		return changesMsg{tab: tab, list: l, key: src.Key, gen: gen, edits: edits, files: fs, err: err}
	}
}

func (m *Model) applyChanges(msg changesMsg) tea.Cmd {
	l := msg.list
	if msg.key != l.want || msg.gen != l.wantGen {
		return nil
	}
	if msg.key == l.key && msg.edits != m.fEdits { // 화면에 먼저 반영한 스테이징 이전의 응답이다. want를 유지해 같은 세대의 재요청을 막고 작업 후 다시 읽는다.
		return nil
	}
	l.want = ""
	if msg.err != nil {
		return m.toast(ToastErr, strings.Split(msg.err.Error(), "\n")...)
	}
	l.edits = msg.edits
	l.load(msg.key, msg.gen, msg.files)
	return nil
}

func (m *Model) applyDiff(msg diffMsg) tea.Cmd {
	if msg.key != m.diffWant || msg.gen != m.diffWantGen {
		return nil
	}
	m.diffWant = ""
	if msg.err != nil {
		return m.toast(ToastErr, strings.Split(msg.err.Error(), "\n")...)
	}
	if msg.key != m.diffKey {
		m.dTop = 0
	}
	m.diff, m.diffKey, m.diffGen = msg.d, msg.key, msg.gen
	return nil
}

// toGraph 는 커밋 그래프로 이동한다. 브랜치를 보고 있었다면 해당 미커밋 행이나 끝 커밋을 선택한다.
func (m *Model) toGraph() tea.Cmd {
	m.focus = FocusGraph
	h, _ := m.selRef()
	if b := m.selected(); b != nil {
		h = m.wipOf(b)
	}
	if m.srcBranch && m.commit(h) != nil {
		m.gCursor = h
	}
	if m.commit(m.gCursor) == nil && len(m.d.Log) > 0 {
		m.gCursor = m.d.Log[0].Hash
	}
	m.srcBranch = false
	m.follow()
	return nil
}

// toList 는 파일 창이나 변경 내용 창의 트리로 이동한다. 목록이 비면 사유를 알린다.
func (m *Model) toList(f Focus) tea.Cmd {
	v := m.listOf(f)
	if has, known := v.has(); known && !has {
		if v.empty == "" {
			v.empty = "No changed files"
		}
		return m.toast(ToastTip, v.empty)
	}
	m.focus = f
	return nil
}

// goPane 은 숫자 키로 폴더, 브랜치, 미커밋 파일, 커밋 그래프, 변경 내용 창에 차례로 접근한다. 화살표와 같은 경로를 따르고 빈 목록은 사유를 알린다.
func (m *Model) goPane(k string) tea.Cmd {
	switch k {
	case "1":
		if m.p.WD.H == 0 {
			return m.toast(ToastTip, "The window is too short for the Folder pane", "Make it taller to bring it back")
		}
		m.focus = FocusWD
	case "2":
		m.focus = FocusTree
	case "3":
		return m.toList(FocusFiles)
	case "4":
		if m.focus != FocusGraph {
			return m.toGraph()
		}
	default: // 5번 창은 파일이면 변경 내용을, 폴더면 트리를 연다.
		if m.focus != FocusDTree && m.focus != FocusDiff {
			if cmd := m.toList(FocusDTree); m.focus != FocusDTree {
				return cmd // 볼 파일이 없음을 알린다.
			}
		}
		m.focus = FocusDTree
		if m.p.DiffB.W > 0 && m.listOf(FocusDTree).l.dir == "" {
			m.focus = FocusDiff
		}
	}
	return nil
}

// listKey 는 파일 목록 탐색을 처리한다. 폴더에서 Enter는 접기를 전환하고 오른쪽 키는 펼치기만 한다. 파일에서는 둘 다 변경 내용을 연다.
func (m *Model) listKey(k string) (tea.Cmd, bool) {
	v := m.listOf(m.focus)
	l := v.l
	switch k {
	case "left":
		m.focus = v.back
	case "up":
		l.move(-1)
	case "down":
		l.move(1)
	case "enter", "right":
		switch {
		case l.dir != "":
			if k == "enter" || l.fold[l.dir] {
				l.toggle()
			}
		case len(l.shown(v.src)) > 0:
			m.focus = FocusDiff
		}
	case "space", "a", "s", "u", "d": // 여기서는 같은 글자의 브랜치 단축키를 실행하지 않는다.
		if v.src.Hash != "" {
			return m.toast(ToastTip, "Only uncommitted changes can be staged or discarded"), true
		}
		return m.markKey(l, k, v.src), true
	default:
		return nil, false
	}
	return nil, true
}

// markKey 는 공백으로 현재 파일이나 폴더를, a로 전체를 표시하거나 해제한다. s, u, d는 표시한 파일이 없으면 커서 위치에 적용한다.
func (m *Model) markKey(l *fileList, k string, src chgSource) tea.Cmd {
	fs := l.shown(src)
	under := l.under(src)
	if len(under) == 0 {
		return nil
	}
	if l.marks == nil && (k == "space" || k == "a") {
		l.marks = map[string]bool{}
	}
	targets := func() []git.FileChange {
		if t := l.marked(fs); len(t) > 0 {
			return t
		}
		return under
	}
	switch k {
	case "space": // 전체가 표시돼 있으면 해제한다.
		all := len(l.marked(under)) == len(under)
		for _, f := range under {
			if all {
				delete(l.marks, f.Path)
			} else {
				l.marks[f.Path] = true
			}
		}
	case "a":
		all := len(l.marks) == len(fs) // 목록에 표시된 파일만 선택할 수 있다.
		clear(l.marks)
		if !all {
			for _, f := range fs {
				l.marks[f.Path] = true
			}
		}
	case "s", "u":
		return m.stageNow(l, src, targets(), k == "s")
	case "d":
		if l.edits != m.fEdits { // Git이 아직 처리하지 않았거나 다시 읽지 않은 스테이징을 표시 중이다.
			return m.toast(ToastTip, "Wait a moment · staging is still going")
		}
		m.askDiscard(l, src, targets())
	}
	return nil
}

// askDiscard 는 작업 트리의 변경을 버릴지 확인한다. 되돌릴 수 없으므로 취소가 기본값이다.
func (m *Model) askDiscard(l *fileList, src chgSource, fs []git.FileChange) {
	body := []string{"Puts " + count(len(fs), "file") + " back to the last commit in " + home(src.Dir)}
	n := 0
	for _, f := range fs {
		if f.Status == 'A' { // 마지막 커밋에 없는 파일은 스테이징 여부와 무관하게 삭제된다.
			n++
		}
	}
	if n > 0 {
		body = append(body, fg(cErr).r(count(n, "new file")+" will be deleted"))
	}
	body = append(body, "")
	for i, f := range fs {
		if i == 8 {
			body = append(body, fg(cMut).r(fmt.Sprintf("… and %d more", len(fs)-i)))
			break
		}
		body = append(body, fg(fileColor(f, true)).bold().r(string(f.Status))+" "+f.Path)
	}
	body = append(body, "", fg(cMut).r("This can't be undone"))
	m.open(&confirmBox{title: "Discard changes", body: body, ok: "Discard", run: func(m *Model) tea.Cmd {
		r := git.Runner{Dir: src.Dir}
		// 참조가 그대로이므로 상태만 다시 읽는다. 파일이 없어지면 원래 창으로 초점을 돌린다.
		return m.startOp("Discarding", func(ctx context.Context) error { return git.Discard(ctx, r, fs) }, func(m *Model) tea.Cmd {
			l.marks = nil
			return m.toast(ToastOK, "Discarded "+count(len(fs), "file"))
		}, true)
	}})
}

// diffKey2 는 위아래 키로 내용을 스크롤하고 왼쪽 키로 파일 트리에 돌아간다.
func (m *Model) diffKey2(k string) (tea.Cmd, bool) {
	switch k {
	case "up":
		m.dTop = max(m.dTop-1, 0)
	case "down":
		m.dTop++
	case "left":
		m.focus = FocusDTree
	default:
		return nil, false
	}
	return nil, true
}

func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

var stColor = map[byte]string{'M': cKey, 'A': cWt, 'D': cErr, 'R': cAhead}

// fileColor 는 작업 트리에서 스테이징된 파일은 녹색, 나머지는 빨간색으로 표시한다. 커밋에서는 변경 종류로 정한다.
func fileColor(f git.FileChange, wt bool) string {
	switch {
	case !wt:
		return stColor[f.Status]
	case f.Staged:
		return cWt
	}
	return cErr
}

// wtMark 는 다른 작업 트리에 체크아웃된 브랜치를 표시한다.
var wtMark = fg(cWt).r("[W]")

// wtLegend 는 작업 트리 변경 목록 하단에 fileColor와 같은 색의 범례를 표시한다.
var wtLegend = fg(cWt).r("staged") + "  " + fg(cErr).r("unstaged") + fg(cMut).r(" · M A D R kind")

const chgLegend = "M modified  A added  D deleted  R renamed"

func splitPath(p string) (name, dir string) {
	i := strings.LastIndex(p, "/")
	return p[i+1:], p[:i+1]
}

// fileLine 은 상태 문자와 이름, 오른쪽의 추가·삭제 줄 수를 그린다. 표시한 이름은 보라색이고 sel은 커서 행, on은 목록 초점을 뜻한다.
func fileLine(f git.FileChange, depth, w int, sel, on, wt, marked bool, match matchSpan) string {
	name, _ := splitPath(f.Path)
	c, ns := fileColor(f, wt), fg(cFg)
	switch {
	case marked:
		ns = fg(cMark)
	case wt: // 이름 색으로 스테이징 여부와 새 파일을 구분한다.
		ns = fg(c)
	}
	if sel {
		ns = ns.bold()
	}
	right := " " + fg(cMut).r("bin") + " "
	if !f.Binary {
		right = " " + fg(cWt).r("+"+commas(f.Add))
		if f.Del > 0 {
			right += " " + fg(cErr).r("−"+commas(f.Del))
		}
		right += " "
	}
	return listRow(filePad(depth, w)+fg(c).bold().r(string(f.Status))+" "+match.paint(name, ns, ns.under()), right, w, sel, on)
}

// listRow 는 커서와 왼쪽 내용을 배치하고 오른쪽 내용을 끝에 맞춘 뒤 선택 행을 칠한다.
func listRow(left, right string, w int, sel, on bool) string {
	mark := " "
	if on {
		mark = fg(cKey).r("▌")
	}
	line := fit(fit(mark+left, max(w-ansi.StringWidth(right), 1))+right, w)
	switch {
	case on:
		line = paint(line, "#2B3550")
	case sel:
		line = paint(line, cSel)
	}
	return line
}

func filePad(depth, w int) string { return strings.Repeat(" ", min(depth*2, max(w-14, 0))) }

// dirLine 은 접힘 상태와 숨겨진 파일 수를 표시하고 그린 이름을 반환한다. 좁으면 파일에 가까운 뒷부분을 남긴다.
func dirLine(row fileRow, w, n int, sel, on bool, match matchSpan) (string, string) {
	glyph, right := "▾ ", ""
	if n > 0 {
		glyph, right = "▸ ", " "+fg(cMut).r(count(n, "file"))+" "
	}
	pad := filePad(row.Depth, w)
	d, room := row.Dir, max(w-3-len(pad)-ansi.StringWidth(right), 1)
	ds := fg(cMut)
	if sel {
		ds = fg(cFg).bold()
	}
	name := match.paint(d, ds, ds.under())
	if dw := ansi.StringWidth(d); dw > room {
		name = ansi.TruncateLeft(name, dw-room+1, "…")
		d = ansi.Strip(name)
	}
	return listRow(pad+fg(cConn).r(glyph)+name, right, w, sel, on), d
}

func tabs(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\t", "    "), "\r", "") }

func diffLines(f git.FileChange, d git.FileDiff, w int, wt bool) []string {
	name, dir := splitPath(f.Path)
	ns := fg(cFg)
	if wt {
		ns = fg(fileColor(f, true))
	}
	head := fg(cMut).r(" "+dir) + ns.bold().r(name)
	out := []string{fit(head, w)}
	if d.Binary || f.Binary {
		return append(out, fit(" "+fg(cBehind).r("Binary file"), w))
	}
	if d.Cut {
		out = append(out, fit(" "+fg(cBehind).r(fmt.Sprintf("Too big · showing the first %s lines of +%s", commas(git.DiffLimit), commas(f.Add))), w))
	}
	return out
}

func (m *Model) diffBody(w int) []string {
	var out []string
	for _, l := range m.diff.Lines {
		if l.Kind == '@' {
			out = append(out, fit(" "+fg(cAhead).r(tabs(l.Text)), w))
			continue
		}
		num := func(n int) string {
			if n == 0 {
				return "     "
			}
			return fmt.Sprintf("%4d ", n)
		}
		sign, s := "  ", fg(cFg)
		bg := ""
		switch l.Kind {
		case '+':
			sign, s, bg = "+ ", fg("#A6EBBB"), "#16261C"
		case '-':
			sign, s, bg = "− ", fg("#FFA8A8"), "#2D191B"
		}
		line := fg(cDim).r(num(l.Old)+num(l.New)) + s.r(sign+tabs(l.Text))
		line = fit(line, w)
		if bg != "" {
			line = paint(line, bg)
		}
		out = append(out, line)
	}
	return out
}

// lineSums 는 추가·삭제 줄 수를 파일 행과 같은 색으로 표시한다.
func lineSums(fs []git.FileChange) string {
	a, d := 0, 0
	for _, f := range fs {
		a, d = a+f.Add, d+f.Del
	}
	return fg(cWt).r("+"+commas(a)) + " " + fg(cErr).r("−"+commas(d))
}

// renderList 는 창 안쪽에 보이는 행을 그린다. 초점에 따라 커서를 표시하고 폴더를 클릭하면 접거나 펼친다.
func (m *Model) renderList(v listView, r Rect, f Focus) []string {
	l, wt := v.l, v.src.Hash == ""
	var body []string
	if s := l.search; s != nil {
		body = append(body, s.line(r.W))
		r.Y++
		r.H--
	}
	if r.H <= 0 || len(l.shown(v.src)) == 0 {
		return body
	}
	rows := l.shownRows()
	cur := l.curRow(rows)
	if l.follow {
		if cur < l.top {
			l.top = cur
		} else if cur >= l.top+r.H {
			l.top = cur - r.H + 1
		}
		l.follow = false
	}
	l.top = max(min(l.top, len(rows)-r.H), 0)
	for i := 0; i < r.H && l.top+i < len(rows); i++ {
		row, sel := rows[l.top+i], l.top+i == cur
		on := sel && m.focus == f
		var line, name string
		if row.F < 0 {
			n := 0
			if l.fold[row.Path] {
				n = row.Hi - row.Lo
			}
			line, name = dirLine(row, r.W, n, sel, on, l.rowMatch(row))
		} else {
			fc := l.files[row.F]
			line = fileLine(fc, row.Depth, r.W, sel, on, wt, l.marks[fc.Path], l.rowMatch(row))
			name, _ = splitPath(fc.Path)
		}
		body = append(body, line)
		m.anchorAt(f, sel, r.X+min(3+len(filePad(row.Depth, r.W))+ansi.StringWidth(name), r.W), r.Y+i) // 표시, 여백, 상태와 공백 또는 접기 기호, 이름 순서
		m.hit(Rect{r.X, r.Y + i, r.W, 1}, func(m *Model) tea.Cmd {
			if l.search != nil {
				l.search, l.follow = nil, true
			}
			l.setCursor(row)
			m.focus = f
			if row.F < 0 {
				l.toggle()
			}
			return nil
		})
	}
	return body
}

// listHead 는 파일 수와 커밋의 변경량, 하단 범례나 표시한 파일 수를 반환한다.
func listHead(v listView) (hint, foot string) {
	fs := v.l.shown(v.src)
	hint, foot = fg(cMut).r(count(len(fs), "file")), wtLegend
	if v.src.Hash != "" {
		hint, foot = hint+" "+lineSums(fs), fg(cMut).r(chgLegend)
	}
	if k := len(v.l.marks); k > 0 { // 선택한 파일이 있으면 범례 대신 선택 수를 표시한다.
		foot = fg(cMark).bold().r(fmt.Sprintf("%d of %d marked", k, len(fs)))
	}
	return hint, foot
}

// renderFiles 는 접힌 폴더 안을 제외한 현재 폴더의 미커밋 파일과 테두리를 그린다.
func (m *Model) renderFiles(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	v := m.listOf(FocusFiles)
	m.hit(r, func(m *Model) tea.Cmd {
		if has, _ := m.listOf(FocusFiles).has(); has {
			m.focus = FocusFiles
		}
		return nil
	})
	hint, foot := "", wtLegend
	var body []string
	if len(v.l.shown(v.src)) == 0 && v.l.search == nil {
		msg := v.empty
		if msg == "" && v.src.Key == v.l.key {
			msg = "No changed files"
		}
		body = []string{"", " " + fg(cMut).r(msg)}[min(max(2-(r.H-2), 0), 1):]
	} else {
		hint, foot = listHead(v)
		list := Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
		body = m.renderList(v, list, FocusFiles)
	}
	return box(r, 3, v.title, hint, foot, m.focus == FocusFiles, body)
}

// renderDiff 는 왼쪽 파일 트리와 오른쪽 선택 파일의 변경 내용 및 테두리를 그린다.
func (m *Model) renderDiff(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	v := m.listOf(FocusDTree)
	in := m.focus == FocusDTree || m.focus == FocusDiff
	if len(v.l.shown(v.src)) == 0 && v.l.search == nil { // 아직 읽는 중
		return box(r, 5, v.title, "", "", in, nil)
	}
	tr, dr := m.diffRects(r)
	m.hit(r, func(m *Model) tea.Cmd { m.focus = FocusDTree; return nil })
	m.hit(dr, func(m *Model) tea.Cmd {
		if _, ok := v.l.cur(v.src); ok {
			v.l.acceptSearch()
			m.focus = FocusDiff
		}
		return nil
	})
	var tree []string
	if tr.W > 0 {
		tree = m.renderList(v, tr, FocusDTree)
	}
	diff := m.diffArea(v, dr.W, dr.H)
	body := make([]string, dr.H)
	for i := range body {
		t, d := "", ""
		if i < len(tree) {
			t = tree[i]
		}
		if i < len(diff) {
			d = diff[i]
		}
		body[i] = fit(d, dr.W)
		if tr.W > 0 {
			body[i] = fit(t, tr.W) + fg(cLine).r("│") + body[i]
		}
	}
	hint, foot := listHead(v)
	return box(r, 5, v.title, hint, foot, in, body)
}

// diffArea 는 오른쪽 영역에 파일 경로와 변경 내용을 표시한다. 폴더 행에서는 경로와 구성 내용을 표시한다.
func (m *Model) diffArea(v listView, w, h int) []string {
	if len(v.l.shown(v.src)) == 0 {
		return nil
	}
	if v.l.dir != "" {
		in := v.l.folder()
		return []string{fit(" "+fg(cMut).r(v.l.dir), w), fit(" "+count(len(in), "file")+" "+lineSums(in), w)}
	}
	f, ok := v.l.cur(v.src)
	if !ok {
		return nil
	}
	if v.src.Key+"\x00"+f.Path != m.diffKey {
		return diffLines(f, git.FileDiff{}, w, v.src.Hash == "")
	}
	head := diffLines(f, m.diff, w, v.src.Hash == "")
	lines := m.diffBody(w)
	m.dTop = max(min(m.dTop, len(lines)-(h-len(head))), 0)
	return append(head, lines[m.dTop:]...)
}
