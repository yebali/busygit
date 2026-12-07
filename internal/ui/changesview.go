package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// chgSource is what the Changes pane shows. If Hash is "", it is the uncommitted changes of the Dir worktree.
type chgSource struct{ Key, Hash, Dir string }

type changesMsg struct {
	tab   *tabState
	key   string
	gen   int
	edits int // fEdits when the read started
	files []git.FileChange
	err   error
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

// chgSrc is the change to show now: if a branch is selected (srcBranch), that worktree's uncommitted changes; if a commit is selected, that commit's changes.
// If there is nothing to read, it returns the empty-state text.
func (m *Model) chgSrc() (chgSource, string, string) {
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
	title := "Uncommitted · " + b.Name
	if b.WT == nil {
		return chgSource{}, title, "No worktree, so no uncommitted changes"
	}
	if b.WT.Dirty == 0 {
		return chgSource{}, title, "No uncommitted changes"
	}
	return chgSource{Key: "~" + b.Name, Dir: b.WT.Path}, title, ""
}

// hasFiles decides whether to show the diff pane. While a commit's files are being read, the current layout is kept so the pane does not flicker.
// If known is false, the files are still being read and the value is an estimate.
func (m *Model) hasFiles() (has, known bool) {
	src, _, empty := m.chgSrc()
	switch {
	case empty != "":
		return false, true
	case src.Key == m.filesKey:
		return len(m.files) > 0, true
	}
	return src.Hash == "" || m.p.DH > 0, false
}

// fileRow is one row of the files pane. F is -1 for a folder row.
type fileRow struct {
	Depth int
	Dir   string
	F     int // index into files
}

type fnode struct {
	dirs  map[string]*fnode
	files []git.FileChange
}

// fileTree reorders files into folder-tree order (folders first, then by name) and builds the rows. A folder whose only child is a folder is joined into a single row.
func fileTree(fs []git.FileChange) ([]git.FileChange, []fileRow) {
	root := &fnode{dirs: map[string]*fnode{}}
	for _, f := range fs {
		n := root
		segs := strings.Split(f.Path, "/")
		for _, s := range segs[:len(segs)-1] {
			if n.dirs[s] == nil {
				n.dirs[s] = &fnode{dirs: map[string]*fnode{}}
			}
			n = n.dirs[s]
		}
		n.files = append(n.files, f)
	}
	var order []git.FileChange
	var rows []fileRow
	var walk func(n *fnode, depth int)
	walk = func(n *fnode, depth int) {
		for _, name := range slices.Sorted(maps.Keys(n.dirs)) {
			c := n.dirs[name]
			for len(c.dirs) == 1 && len(c.files) == 0 {
				for k, v := range c.dirs {
					name, c = name+"/"+k, v
				}
			}
			rows = append(rows, fileRow{Depth: depth, Dir: name + "/", F: -1})
			walk(c, depth+1)
		}
		// by name, not git's order (tracked before untracked), so staging or unstaging a file leaves it where it is
		slices.SortFunc(n.files, func(a, b git.FileChange) int { return strings.Compare(a.Path, b.Path) })
		for _, f := range n.files {
			rows = append(rows, fileRow{Depth: depth, F: len(order)})
			order = append(order, f)
		}
	}
	walk(root, 0)
	return order, rows
}

// shownFiles is the file list to show now (nil if the loaded files belong to a different source).
func (m *Model) shownFiles(src chgSource) []git.FileChange {
	if src.Key != "" && src.Key == m.filesKey {
		return m.files
	}
	return nil
}

func (m *Model) curFile(src chgSource) (git.FileChange, bool) {
	fs := m.shownFiles(src)
	if len(fs) == 0 {
		return git.FileChange{}, false
	}
	m.fi = max(min(m.fi, len(fs)-1), 0)
	return fs[m.fi], true
}

// syncChanges issues a read command if the changes/diff to show are not loaded yet. Worktree changes are re-read every time the status is re-read.
func (m *Model) syncChanges() tea.Cmd {
	src, _, empty := m.chgSrc()
	if empty != "" {
		return nil
	}
	gen := m.gen
	if src.Hash != "" {
		gen = 0 // a commit never changes
	}
	var cmds []tea.Cmd
	tab := m.tabState
	if (src.Key != m.filesKey || gen != m.filesGen) && (src.Key != m.filesWant || gen != m.filesWantGen) {
		m.filesWant, m.filesWantGen = src.Key, gen
		read, edits := m.readFiles, m.fEdits
		if len(m.stageQ) > 0 {
			edits = -1 // git is partway through the shown stages, so this read is never current
		}
		cmds = append(cmds, func() tea.Msg {
			fs, err := read(context.Background(), src)
			return changesMsg{tab: tab, key: src.Key, gen: gen, edits: edits, files: fs, err: err}
		})
	}
	if f, ok := m.curFile(src); ok {
		dk := src.Key + "\x00" + f.Path
		if (dk != m.diffKey || gen != m.diffGen) && (dk != m.diffWant || gen != m.diffWantGen) {
			m.diffWant, m.diffWantGen = dk, gen
			read := m.readDiff
			cmds = append(cmds, func() tea.Msg {
				d, err := read(context.Background(), src, f)
				return diffMsg{tab: tab, key: dk, gen: gen, d: d, err: err}
			})
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) applyChanges(msg changesMsg) tea.Cmd {
	if msg.key != m.filesWant || msg.gen != m.filesWantGen {
		return nil
	}
	if msg.key == m.filesKey && msg.edits != m.fEdits { // read before a stage shown ahead of git: the reread after the stage brings the list (filesWant stays, so this gen isn't read again)
		return nil
	}
	m.filesWant = ""
	if msg.err != nil {
		return m.toast(ToastErr, strings.Split(msg.err.Error(), "\n")...)
	}
	m.filesEdits = msg.edits
	if msg.key != m.filesKey {
		m.fi, m.fTop, m.dTop, m.fmarks = 0, 0, 0, nil
	}
	m.files, m.frows = fileTree(msg.files)
	if len(m.fmarks) > 0 { // marks stay only on files still changed, so they are always among the shown files
		keep := map[string]bool{}
		for _, f := range m.marked(m.files) {
			keep[f.Path] = true
		}
		m.fmarks = keep
	}
	m.filesKey, m.filesGen = msg.key, msg.gen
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

// toFiles goes to the file list. If there are no files, the empty-state text is shown as a toast.
func (m *Model) toFiles() tea.Cmd {
	src, _, empty := m.chgSrc()
	if empty != "" {
		return m.toast(ToastTip, empty)
	}
	if fs := m.shownFiles(src); src.Key == m.filesKey && len(fs) == 0 {
		return m.toast(ToastTip, "No changed files")
	}
	m.focus = FocusFiles
	return nil
}

// goPane jumps straight to a pane by number key: 1 working folder · 2 branches · 3 changed files down the left column, 4 commit graph · 5 diff down the right.
// The way in matches the arrows (4 is → into the graph; 3 and 5 are like enter, going to the changes of the selected branch or commit).
func (m *Model) goPane(k string) tea.Cmd {
	switch k {
	case "1":
		if m.p.WD.H == 0 {
			return m.toast(ToastTip, "The window is too short for the Folder pane", "Make it taller to bring it back")
		}
		m.focus = FocusWD
	case "2":
		m.focus = FocusTree
	case "4":
		if m.focus != FocusGraph {
			return m.toGraph()
		}
	default: // 3, 5
		if m.focus != FocusFiles && m.focus != FocusDiff {
			if cmd := m.toFiles(); m.focus != FocusFiles {
				return cmd // toast saying there is no file to view
			}
		}
		m.focus = FocusFiles
		if k == "5" && m.p.DiffB.W > 0 {
			m.focus = FocusDiff
		}
	}
	return nil
}

func (m *Model) filesKey2(k string) (tea.Cmd, bool) {
	src, _, _ := m.chgSrc()
	n := len(m.shownFiles(src))
	switch k {
	case "up", "down":
		d := 1
		if k == "up" {
			d = -1
		}
		m.fi = max(min(m.fi+d, n-1), 0)
		m.fFollow = true
	case "right", "enter":
		if n > 0 {
			m.focus = FocusDiff
		}
	case "left": // go back to where we came from
		m.focus = FocusGraph
		if m.srcBranch {
			m.focus = FocusTree
		}
	case "space", "a", "s", "u", "d": // here, not the branch keys of the same letters
		if src.Hash != "" {
			return m.toast(ToastTip, "Only uncommitted changes can be staged or discarded"), true
		}
		return m.markKey(k, src), true
	default:
		return nil, false
	}
	return nil, true
}

// markKey: space marks the file under the cursor, a marks every file (or clears them when all are marked).
// s stages, u unstages and d asks to discard the marked files, or else the one under the cursor.
func (m *Model) markKey(k string, src chgSource) tea.Cmd {
	fs := m.shownFiles(src)
	f, ok := m.curFile(src)
	if !ok {
		return nil
	}
	if m.fmarks == nil && (k == "space" || k == "a") {
		m.fmarks = map[string]bool{}
	}
	targets := func() []git.FileChange {
		if t := m.marked(fs); len(t) > 0 {
			return t
		}
		return []git.FileChange{f}
	}
	switch k {
	case "space":
		if m.fmarks[f.Path] {
			delete(m.fmarks, f.Path)
		} else {
			m.fmarks[f.Path] = true
		}
	case "a":
		all := len(m.fmarks) == len(fs) // marks are only ever on shown files
		clear(m.fmarks)
		if !all {
			for _, f := range fs {
				m.fmarks[f.Path] = true
			}
		}
	case "s", "u":
		return m.stageNow(src, targets(), k == "s")
	case "d":
		if m.filesEdits != m.fEdits { // the list shows stages git hasn't done, or that haven't been reread yet
			return m.toast(ToastTip, "Wait a moment · staging is still going")
		}
		m.askDiscard(src, targets())
	}
	return nil
}

// marked is the marked files among fs, in list order.
func (m *Model) marked(fs []git.FileChange) []git.FileChange {
	var out []git.FileChange
	for _, f := range fs {
		if m.fmarks[f.Path] {
			out = append(out, f)
		}
	}
	return out
}

// askDiscard confirms discarding fs in src's worktree. Cancel is the default button: it can't be undone.
func (m *Model) askDiscard(src chgSource, fs []git.FileChange) {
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
			m.fmarks = nil
			return m.toast(ToastOK, "Discarded "+count(len(fs), "file"))
		}, true)
	}})
}

func (m *Model) diffKey2(k string) (tea.Cmd, bool) {
	switch k {
	case "up":
		m.dTop = max(m.dTop-1, 0)
	case "down":
		m.dTop++
	case "left":
		m.focus = FocusFiles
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

// wtLegend is the Files pane foot for a worktree's changes, in the colors of fileColor.
var wtLegend = fg(cWt).r("staged") + "  " + fg(cErr).r("unstaged") + fg(cMut).r(" · M A D R kind")

func splitPath(p string) (name, dir string) {
	i := strings.LastIndex(p, "/")
	return p[i+1:], p[:i+1]
}

// fileLine is one file row: status letter, name, and the added/removed line counts on the right. In a worktree's changes (wt) the letter and name take fileColor; a marked name is violet.
func (m *Model) fileLine(f git.FileChange, depth, w int, sel, wt bool) string {
	on := sel && m.focus == FocusFiles
	mark := " "
	if on {
		mark = fg(cKey).r("▌")
	}
	name, _ := splitPath(f.Path)
	c, ns := fileColor(f, wt), fg(cFg)
	switch {
	case m.fmarks[f.Path]:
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
	left := mark + filePad(depth, w) + fg(c).bold().r(string(f.Status)) + " " + ns.r(name)
	line := fit(fit(left, max(w-ansi.StringWidth(right), 1))+right, w)
	switch {
	case on:
		line = paint(line, "#2B3550")
	case sel:
		line = paint(line, cSel)
	}
	return line
}

func filePad(depth, w int) string { return strings.Repeat(" ", min(depth*2, max(w-14, 0))) }

// dirLine is a folder row. When narrow, it shortens the start (so the end nearest the file stays).
func dirLine(row fileRow, w int) string {
	pad := filePad(row.Depth, w)
	d, room := row.Dir, max(w-3-len(pad), 1)
	if dw := ansi.StringWidth(d); dw > room {
		d = ansi.TruncateLeft(d, dw-room+1, "…")
	}
	return fit(" "+pad+fg(cConn).r("▾ ")+fg(cMut).r(d), w)
}

func tabs(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "\t", "    "), "\r", "") }

func (m *Model) diffLines(f git.FileChange, w int, wt bool) []string {
	name, dir := splitPath(f.Path)
	ns := fg(cFg)
	if wt {
		ns = fg(fileColor(f, true))
	}
	head := fg(cMut).r(" "+dir) + ns.bold().r(name)
	out := []string{fit(head, w)}
	d := m.diff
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

const chgLegend = "M modified  A added  D deleted  R renamed"

// renderFiles draws the files pane (border included). Folder rows cannot be selected and ↑↓ moves over files only.
func (m *Model) renderFiles(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	src, title, empty := m.chgSrc()
	fs := m.shownFiles(src)
	m.hit(r, func(m *Model) tea.Cmd {
		if len(m.shownFiles(src)) > 0 {
			m.focus = FocusFiles
		}
		return nil
	})
	w, ih := r.W-2, r.H-2
	hint := ""
	var body []string
	if len(fs) == 0 {
		msg := empty
		if msg == "" && src.Key == m.filesKey {
			msg = "No changed files"
		}
		body = []string{"", " " + fg(cMut).r(msg)}[min(max(2-ih, 0), 1):]
	} else {
		hint = fg(cMut).r(count(len(fs), "file"))
		if src.Hash != "" {
			a, d := 0, 0
			for _, f := range fs {
				a, d = a+f.Add, d+f.Del
			}
			hint += " " + fg(cWt).r("+"+commas(a)) + " " + fg(cErr).r("−"+commas(d))
		}
		m.curFile(src)
		if m.fFollow {
			at := slices.IndexFunc(m.frows, func(x fileRow) bool { return x.F == m.fi })
			if at < m.fTop {
				m.fTop = at
			} else if at >= m.fTop+ih {
				m.fTop = at - ih + 1
			}
			m.fFollow = false
		}
		m.fTop = max(min(m.fTop, len(m.frows)-ih), 0)
		for i := 0; i < ih && m.fTop+i < len(m.frows); i++ {
			row := m.frows[m.fTop+i]
			if row.F < 0 {
				body = append(body, dirLine(row, w))
				continue
			}
			body = append(body, m.fileLine(fs[row.F], row.Depth, w, row.F == m.fi, src.Hash == ""))
			name, _ := splitPath(fs[row.F].Path)
			m.anchorAt(FocusFiles, row.F == m.fi, r.X+min(4+len(filePad(row.Depth, w))+ansi.StringWidth(name), w), r.Y+1+i) // mark, pad, status, space, name
			fi := row.F
			m.hit(Rect{r.X + 1, r.Y + 1 + i, w, 1}, func(m *Model) tea.Cmd { m.fi, m.focus = fi, FocusFiles; return nil })
		}
	}
	foot := fg(cMut).r(chgLegend)
	if src.Hash == "" {
		foot = wtLegend
	}
	if k := len(m.fmarks); k > 0 && len(fs) > 0 { // the legend gives way while files are marked (the keys are on the bottom line)
		foot = fg(cMark).bold().r(fmt.Sprintf("%d of %d marked", k, len(fs)))
	}
	return box(r, 3, title, hint, foot, m.focus == FocusFiles, body)
}

// renderDiff draws the diff pane (border included). The top line is the file's full path.
func (m *Model) renderDiff(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	src, _, _ := m.chgSrc()
	f, ok := m.curFile(src)
	title, hint := "diff", ""
	var body []string
	if ok {
		m.hit(r, func(m *Model) tea.Cmd { m.focus = FocusDiff; return nil })
		w, ih := r.W-2, r.H-2
		title, _ = splitPath(f.Path)
		body = m.diffLines(f, w, src.Hash == "")
		var lines []string
		if src.Key+"\x00"+f.Path == m.diffKey {
			lines = m.diffBody(w)
		}
		m.dTop = max(min(m.dTop, len(lines)-(ih-len(body))), 0)
		body = append(body, lines[m.dTop:]...)
	}
	if m.focus == FocusDiff {
		hint = "↑↓ scroll  ← files"
	}
	return box(r, 5, title, fg(cMut).r(hint), "", m.focus == FocusDiff, body)
}
