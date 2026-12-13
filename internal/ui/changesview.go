package ui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// chgSource is a list of changed files to read. If Hash is "", it is the uncommitted changes of the Dir worktree.
type chgSource struct{ Key, Hash, Dir string }

type changesMsg struct {
	tab   *tabState
	list  *fileList // the list it was read for
	key   string
	gen   int
	edits int // fEdits when the read started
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

// wtChanges is the uncommitted changes of worktree wt, titled with its branch's name. With no worktree or no changes, it returns the empty-state text.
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

// wtSrc is what the Files pane (3) lists: the uncommitted changes of this tab's folder, where the ✓ branch is checked out.
func (m *Model) wtSrc() (chgSource, string, string) {
	name := "detached HEAD"
	if b := m.here(); b != nil {
		name = b.Name
	}
	return wtChanges(name, m.hereWT())
}

// pickSrc is the changes picked outside the Files pane: if a branch is selected (srcBranch), that worktree's uncommitted changes; if a commit is selected, that commit's changes.
// If there is nothing to read, it returns the empty-state text.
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

// listView is a file list as a pane shows it: the list, the changes it holds (or why there are none), its title, and the pane ← goes back to.
type listView struct {
	l            *fileList
	src          chgSource
	title, empty string
	back         Focus
}

// listOf is the list focus f is on. The Files pane (FocusFiles) lists this folder's uncommitted changes. The Diff pane's tree (FocusDTree, and FocusDiff beside it)
// lists the Files pane's after coming from it, else pickSrc's; changes the Files pane already lists share its list, so both panes keep one cursor on them.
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

// diffOnly reports whether the Diff pane lists the Files pane's files: then it leaves out its tree, and the Files pane stands in for it.
func (m *Model) diffOnly() bool { return m.listOf(FocusDTree).l == &m.wt }

// diffRects is splitDiff for the Diff pane r as it is drawn: with no tree (zero width) when diffOnly.
func (m *Model) diffRects(r Rect) (tree, diff Rect) {
	tree, diff = splitDiff(r)
	if m.diffOnly() {
		return Rect{}, Rect{r.X + 1, r.Y + 1, r.W - 2, diff.H}
	}
	return tree, diff
}

// has reports whether v lists files. known is false while they are still being read.
func (v listView) has() (has, known bool) {
	switch {
	case v.empty != "":
		return false, true
	case v.src.Key == v.l.key:
		return len(v.l.files) > 0, true
	}
	return false, false
}

// hasFiles decides whether to show the Diff pane. While a commit's files are being read, the current layout is kept so the pane does not flicker.
// If known is false, the files are still being read and the value is an estimate.
func (m *Model) hasFiles() (has, known bool) {
	v := m.listOf(FocusDTree)
	if has, known = v.has(); !known {
		has = v.src.Hash == "" || m.p.DH > 0
	}
	return has, known
}

// syncChanges issues read commands for the file lists and the diff to show that aren't loaded yet. Worktree changes are re-read every time the status is re-read.
func (m *Model) syncChanges() tea.Cmd {
	var cmds []tea.Cmd
	for _, f := range []Focus{FocusFiles, FocusDTree} { // the Diff pane's list may be the Files pane's: readList skips what is loaded or being read
		if v := m.listOf(f); v.empty == "" {
			cmds = append(cmds, m.readList(v.l, v.src))
		}
	}
	v := m.listOf(FocusDTree)
	if f, ok := v.l.cur(v.src); ok { // a folder row has no diff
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

// srcGen is the state generation src's files belong to: a commit never changes, uncommitted changes go with every reread of the state.
func srcGen(m *Model, src chgSource) int {
	if src.Hash != "" {
		return 0
	}
	return m.gen
}

// readList reads src's files into l unless they are loaded or being read already.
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
		edits = -1 // git is partway through the shown stages, so this read is never current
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
	if msg.key == l.key && msg.edits != m.fEdits { // read before a stage shown ahead of git: the reread after the stage brings the list (want stays, so this gen isn't read again)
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

// toGraph goes to the commit graph. If a branch was being viewed, the cursor goes on that branch's ◌ row (or its tip row if there is none).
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

// toList goes to the file list pane f: the Files pane, or the Diff pane's tree. With nothing to list, a toast says why instead.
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

// goPane jumps straight to a pane by number key: 1 working folder · 2 branches · 3 uncommitted files down the left column, 4 commit graph · 5 diff down the right.
// The way in matches the arrows (4 is → into the graph, 5 is enter into the files of the selected branch or commit); 3 and 5 say so when there is nothing to show.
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
	default: // 5: the diff of the file under the tree's cursor, or the tree when the cursor is on a folder
		if m.focus != FocusDTree && m.focus != FocusDiff {
			if cmd := m.toList(FocusDTree); m.focus != FocusDTree {
				return cmd // toast saying there is no file to view
			}
		}
		m.focus = FocusDTree
		if m.p.DiffB.W > 0 && m.listOf(FocusDTree).l.dir == "" {
			m.focus = FocusDiff
		}
	}
	return nil
}

// listKey is the keys of a file list pane (the Files pane, the Diff pane's tree): ↑↓ move over its rows; on a folder enter folds or opens it and → only opens it;
// on a file enter and → go into its diff; ← goes back where the list came from. space, a, s, u and d mark, stage, unstage and discard uncommitted files.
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
	case "space", "a", "s", "u", "d": // here, not the branch keys of the same letters
		if v.src.Hash != "" {
			return m.toast(ToastTip, "Only uncommitted changes can be staged or discarded"), true
		}
		return m.markKey(l, k, v.src), true
	default:
		return nil, false
	}
	return nil, true
}

// markKey: space marks the file under the cursor (on a folder, its files), a marks every file (or clears them when all are marked).
// s stages, u unstages and d asks to discard the marked files, or else the ones under the cursor.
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
	case "space": // clears the marks when they are all marked
		all := len(l.marked(under)) == len(under)
		for _, f := range under {
			if all {
				delete(l.marks, f.Path)
			} else {
				l.marks[f.Path] = true
			}
		}
	case "a":
		all := len(l.marks) == len(fs) // marks are only ever on shown files
		clear(l.marks)
		if !all {
			for _, f := range fs {
				l.marks[f.Path] = true
			}
		}
	case "s", "u":
		return m.stageNow(l, src, targets(), k == "s")
	case "d":
		if l.edits != m.fEdits { // the list shows stages git hasn't done, or that haven't been reread yet
			return m.toast(ToastTip, "Wait a moment · staging is still going")
		}
		m.askDiscard(l, src, targets())
	}
	return nil
}

// askDiscard confirms discarding fs in src's worktree. Cancel is the default button: it can't be undone.
func (m *Model) askDiscard(l *fileList, src chgSource, fs []git.FileChange) {
	body := []string{"Puts " + count(len(fs), "file") + " back to the last commit in " + home(src.Dir)}
	n := 0
	for _, f := range fs {
		if f.Status == 'A' { // not in the last commit, staged or not: restore deletes it as clean does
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
		// It moves no ref, so only the state is reread (light). With no file left, relayout takes focus back where it came from.
		return m.startOp("Discarding", func(ctx context.Context) error { return git.Discard(ctx, r, fs) }, func(m *Model) tea.Cmd {
			l.marks = nil
			return m.toast(ToastOK, "Discarded "+count(len(fs), "file"))
		}, true)
	}})
}

// diffKey2 is the keys of the diff on the right of the Diff pane: ↑↓ scroll, ← goes to the file tree on its left.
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

// fileColor is a file's color. In a worktree's changes (wt) it follows git status: green staged, red not staged (changed or untracked), and the letter says the kind; in a commit it is the kind.
func fileColor(f git.FileChange, wt bool) string {
	switch {
	case !wt:
		return stColor[f.Status]
	case f.Staged:
		return cWt
	}
	return cErr
}

// wtMark marks a branch checked out in another worktree (Branches pane, and the slot of a new worktree).
var wtMark = fg(cWt).r("[W]")

// wtLegend is the foot of a list of a worktree's changes, in the colors of fileColor.
var wtLegend = fg(cWt).r("staged") + "  " + fg(cErr).r("unstaged") + fg(cMut).r(" · M A D R kind")

const chgLegend = "M modified  A added  D deleted  R renamed"

func splitPath(p string) (name, dir string) {
	i := strings.LastIndex(p, "/")
	return p[i+1:], p[:i+1]
}

// fileLine is one file row: status letter, name, and the added/removed line counts on the right. In a worktree's changes (wt) the letter and name take fileColor; a marked name is violet.
// sel is the list's cursor row, on when that list has the focus.
func fileLine(f git.FileChange, depth, w int, sel, on, wt, marked bool, match matchSpan) string {
	name, _ := splitPath(f.Path)
	c, ns := fileColor(f, wt), fg(cFg)
	switch {
	case marked:
		ns = fg(cMark)
	case wt: // the name says staged, unstaged or new by its color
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

// listRow lays out a file list row: the cursor mark (on), then left, and right flush right; the cursor row (sel) is painted.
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

// dirLine is a folder row: ▾ open, or ▸ folded with the count of the files it hides (n) on the right.
// When narrow, it shortens the start of the name (so the end nearest the files stays). It returns the name as drawn.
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

// lineSums is the lines fs add and remove, as "+12 −4" in the colors of the file rows.
func lineSums(fs []git.FileChange) string {
	a, d := 0, 0
	for _, f := range fs {
		a, d = a+f.Add, d+f.Del
	}
	return fg(cWt).r("+"+commas(a)) + " " + fg(cErr).r("−"+commas(d))
}

// renderList draws the shown rows of l in r (inside a pane's border). Focus f is the pane's: it shows the cursor mark and takes clicks, and a click on a folder folds or opens it.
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
		m.anchorAt(f, sel, r.X+min(3+len(filePad(row.Depth, r.W))+ansi.StringWidth(name), r.W), r.Y+i) // mark, pad, status and space or fold glyph, name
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

// listHead is a file list pane's hint (its file count, and for a commit the lines added and removed) and foot (the legend, or how many files are marked).
func listHead(v listView) (hint, foot string) {
	fs := v.l.shown(v.src)
	hint, foot = fg(cMut).r(count(len(fs), "file")), wtLegend
	if v.src.Hash != "" {
		hint, foot = hint+" "+lineSums(fs), fg(cMut).r(chgLegend)
	}
	if k := len(v.l.marks); k > 0 { // the legend gives way while files are marked (the keys are on the bottom line)
		foot = fg(cMark).bold().r(fmt.Sprintf("%d of %d marked", k, len(fs)))
	}
	return hint, foot
}

// renderFiles draws the Files pane (border included): this folder's uncommitted changes, without the rows inside folded folders.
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

// renderDiff draws the Diff pane (border included): the file tree of the changes it shows on the left, the diff of the file under the tree's cursor on the right.
func (m *Model) renderDiff(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	v := m.listOf(FocusDTree)
	in := m.focus == FocusDTree || m.focus == FocusDiff
	if len(v.l.shown(v.src)) == 0 && v.l.search == nil { // still being read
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

// diffArea is the right of the Diff pane, w by h: the diff of the file under the tree's cursor (its full path on top), or on a folder row its path and what it holds.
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
