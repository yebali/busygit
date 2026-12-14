package ui

import (
	"cmp"
	"errors"
	"fmt"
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

// Multi-tab: one tab per project. t new tab, { } move, x close, drag a tab to reorder.

// tabMsg is the result of reading a folder opened as a new tab.
type tabMsg struct {
	dir     string
	d       *Data
	logr    *git.LogReader
	sig     git.Sig
	err     error
	restore bool // reopen a tab that was left open last time
}

func (m *Model) curTab() int { return slices.Index(m.tabs, m.tabState) }

func (m *Model) alive(t *tabState) bool { return slices.Contains(m.tabs, t) }

// within runs f as if tab t were the current tab: reads for a background tab also go into that tab. If the tab is closed, it is dropped.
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

// blocked: tabs are not switched during an operation (what runs after it finishes rereads the current tab's repo).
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

// stepTab goes to the previous ({) or next (}) tab. At the last tab it wraps around to the first.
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

// tabAt is the tab viewing dir, or -1 if there is none.
func (m *Model) tabAt(dir string) int {
	return slices.IndexFunc(m.tabs, func(t *tabState) bool { return sameDir(t.d.Snap.Dir, dir) || sameDir(t.dir, dir) })
}

// Windows paths may arrive from Git, the shell, or an older saved session.
func sameDir(a, b string) bool {
	if a == b || filepath.Separator != '\\' || a == "" || b == "" {
		return a == b
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b || !strings.EqualFold(a, b) {
		return a == b
	}
	// Some Windows directories are case-sensitive.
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

// openTab reads dir and opens it as a new tab. While reading, the tab line shows that it is opening.
func (m *Model) openTab(dir string) tea.Cmd {
	if m.opening != "" {
		return m.toast(ToastTip, "Still opening "+m.opening)
	}
	spin := m.startSpin()
	m.opening = filepath.Base(dir)
	return tea.Batch(m.loadTab(dir, false), spin)
}

// loadTab reads dir and returns it as a tabMsg.
func (m *Model) loadTab(dir string, restore bool) tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		sig, _ := git.ReadSig(ctx, dir) // before reading: anything that changes afterwards is caught by the next check
		d, lr, err := loadData(ctx, dir, nil)
		return tabMsg{dir: dir, d: d, logr: lr, sig: sig, err: err, restore: restore}
	}
}

// spinning reports whether there is work for the spinner (operation, opening a new tab, reopening past tabs).
func (m *Model) spinning() bool {
	return m.busyOp != "" || m.opening != "" || len(m.pending) > 0 || slices.ContainsFunc(m.tabs, func(t *tabState) bool { return t.bgFetch })
}

// startSpin starts the spinner tick. Call it before starting work: if it is already spinning, it does not start another chain.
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
	if i := m.tabAt(msg.d.Snap.Dir); i >= 0 { // the tab that was being reopened got opened first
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
	} else { // during an operation, do not switch; just leave it open
		hint = "Switch to it with { } when the current task is done"
	}
	m.within(t, func() tea.Cmd { m.initTab(); return nil })
	return tea.Batch(readMoreIf(msg.logr), m.toast(ToastOK, "Opened "+name+" in a new tab", hint))
}

// applyRestore is the result of reopening one tab left open last time. It leaves the current tab as is and slots the reopened one into its saved position.
func (m *Model) applyRestore(msg tabMsg) tea.Cmd {
	m.pending = without(m.pending, msg.dir)
	defer m.saveTabs() // folders that could not be opened drop out of the list
	if msg.err != nil {
		why := errLines(msg.err)
		if _, err := os.Stat(msg.dir); err != nil {
			why = []string{"The folder is gone."}
		} else if errors.Is(msg.err, git.ErrNotRepo) {
			why = []string{"It's no longer a git repository."}
		}
		return m.toast(ToastTip, append([]string{"Couldn't reopen the " + filepath.Base(msg.dir) + " tab"}, why...)...)
	}
	if m.tabAt(msg.d.Snap.Dir) >= 0 { // opened directly in the meantime
		msg.logr.Close()
		return nil
	}
	t := &tabState{dir: msg.dir, d: msg.d, logr: msg.logr, sig: msg.sig}
	rank := func(t *tabState) int {
		if i := slices.IndexFunc(m.order, func(p string) bool { return sameDir(p, t.d.Snap.Dir) || sameDir(p, t.dir) }); i >= 0 {
			return i
		}
		return len(m.order) // tabs that were not saved (the folder started this time) go last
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

// restoreTabs is called by New: it queues the tabs left open last time that are not yet open for reopening (Init reads the queue).
func (m *Model) restoreTabs() {
	m.order = state.LoadDirs(tabsPath(m.statePath))
	// Started in another worktree of a saved tab's repository: this tab takes that tab's place, so the repository does not open twice.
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

// saveTabs saves the folders of the open tabs in order. It is deferred while past tabs are being reopened (if the user exits before then, the previous list stays as is).
// It does not report a failure to save (convenience feature).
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

// setRecent changes the recent list and saves it. Even if saving fails, the list is used for this run (it is a convenience feature, so it does not report it).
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

// ───────── tab line (top) ─────────

// shortName shortens a tab name: it drops leading words first (storefront-backend → …backend).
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

// renderTabs is the top line: one tab per project; the current tab is distinguished only by the focus-color background (no numbers).
// If it does not all fit, it drops the fetch indicator on the right; if that is not enough, it shortens branch → name; finally only the area around the current tab is shown.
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
	lab := func(i, lv int) string { // lv 0 name and current branch · 1 name · 2 shortened name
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
	sw := ansi.StringWidth
	labs := make([]string, n)
	sum := func() int {
		t := 0
		for _, l := range labs {
			t += sw(l) + 1
		}
		return t
	}
	room, showR, lv := w-sw(head)-sw(plus)-1, w >= 110, 0
	for ; lv <= 2; lv++ {
		for i := range labs {
			labs[i] = lab(i, lv)
		}
		if showR && sum()+sw(right)+2 <= room {
			break
		}
		if showR = false; sum() <= room {
			break
		}
	}
	from, to := 0, n
	if lv > 2 { // only around the current tab, with the hidden count on each side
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

// mouseTab reorders tabs by dragging one along the tab line. The press itself still goes on as a click (it switches to the tab).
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
		if t == nil || mm.Button != tea.MouseLeft { // a button let go outside the window sends no release
			m.tabDrag = nil
			return nil, false
		}
		if i := slices.Index(m.tabs, t); i >= 0 && m.tabSpans != nil {
			if to := m.tabTarget(i, mm.X); to != i {
				m.tabs = slices.Insert(slices.Delete(m.tabs, i, i+1), to, t)
				m.tabSpans = nil
				m.saveTabs() // saved at each move, so a drag never ends without its order kept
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

// tabTarget is where tab i goes when dragged to x: past the middle of a tab on either side, it takes that tab's place.
// Going by the middle keeps a narrow tab dragged over a wide one from swapping back and forth.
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

// ───────── Folder pane (above the Branches pane) ─────────

// pathLine fits a path into w cells: shortens the front with …, and keeps the last folder name bright.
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
	if room < ansi.StringWidth(filepath.Base(s.Dir))+2 { // when narrow, the folder name takes priority over the right-hand indicator
		right, room = "", in-3
	}
	path := lead + pathLine(home(s.Dir), max(room, 4))
	line := fit(path, in-ansi.StringWidth(right)) + right
	m.anchorAt(FocusWD, true, r.X+1+min(ansi.StringWidth(path), in-ansi.StringWidth(right)), r.Y+1)
	if on {
		line = paint(line, cSel) // so the background continues behind the painted pieces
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

// ───────── open in a new tab ─────────

// pkRow is one folder line in the picker list.
type pkRow struct {
	path, sec, br string // br: current branch if it is a repo
	git, wt, gone bool
}

// picker shows recent · same-folder · worktree entries as one list. Starting with ~ or / searches by path, and tab fills it in.
type picker struct {
	q    string
	i    int
	base []pkRow  // list for searching by name (read on open)
	memo struct { // lines for the current q (setQ clears it)
		rows []pkRow
		ok   bool
	}
	ls struct { // all lines of the folder read for a path search (so it is not reread on every typed character)
		dir  string
		rows []pkRow
	}
}

// rowOf reads whether the folder exists, whether it is a repo/worktree, and the current branch.
func rowOf(p, sec string) pkRow {
	if _, err := os.Stat(p); err != nil {
		return pkRow{path: p, sec: sec, gone: true}
	}
	return repoRow(p, sec)
}

// repoRow reads whether an existing folder is a repo/worktree, and its current branch.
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

// headBranch reads the current branch from the HEAD file (it does not call git, so the list appears immediately). Returns "" for a detached HEAD or if it cannot be read.
func headBranch(dir string, isDir bool) string {
	gd := filepath.Join(dir, ".git")
	if !isDir { // worktree: the .git file has "gitdir: <path>"
		b, err := os.ReadFile(gd)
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
	b, err := os.ReadFile(filepath.Join(gd, "HEAD"))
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
	for _, w := range s.Worktrees { // the branch is already in the loaded worktree list
		if !sameDir(w.Path, s.Dir) {
			add(pkRow{path: w.Path, sec: "worktree · " + s.Name, br: w.Branch, git: true, wt: !w.Main})
		}
	}
	return out
}

// listDirs reads the folders in dir (including hidden ones) as lines.
func listDirs(dir, sec string) []pkRow {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []pkRow
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if e.Type()&os.ModeSymlink != 0 { // a symlink only if what it points to is a folder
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

// pathRows are the lines for a path search: folders inside the folder before the last / that start with the characters after it.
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
		// lines whose name starts with the typed text first (mon → monitor, cpp.common comes after). So that group headers are not repeated, the whole group containing such lines moves to the front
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

// enter: if it is an open project, go to that tab; if the folder does not exist, remove it from recent; if it is a non-repo folder, enter it; if it is a repo, open it in a new tab.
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
	if len(rows) == 0 { // the path is shown on the input line, so it is not repeated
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
		if sc, idx := fuzzy(nq, name); sc >= 60 { // underline the typed characters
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
		line := fit(left, max(in-ansi.StringWidth(tag)-1, 0)) + " " + tag
		line = fit(line, in)
		if on {
			line = paint(line, cSel)
		}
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

// ───────── keys in Korean input mode ─────────

// jamoKeys maps Dubeolsik jamo → the Latin key at the same position.
var jamoKeys = map[rune]string{
	'ㅂ': "q", 'ㅈ': "w", 'ㄷ': "e", 'ㄱ': "r", 'ㅅ': "t", 'ㅛ': "y", 'ㅕ': "u", 'ㅑ': "i", 'ㅐ': "o", 'ㅔ': "p",
	'ㅁ': "a", 'ㄴ': "s", 'ㅇ': "d", 'ㄹ': "f", 'ㅎ': "g", 'ㅗ': "h", 'ㅓ': "j", 'ㅏ': "k", 'ㅣ': "l",
	'ㅋ': "z", 'ㅌ': "x", 'ㅊ': "c", 'ㅍ': "v", 'ㅠ': "b", 'ㅜ': "n", 'ㅡ': "m",
	'ㅃ': "Q", 'ㅉ': "W", 'ㄸ': "E", 'ㄲ': "R", 'ㅆ': "T", 'ㅒ': "O", 'ㅖ': "P",
}

// latinKey reads the key a single jamo came in as a Latin key. If the terminal reports the physical key (BaseCode), it uses that; otherwise it uses the Dubeolsik position.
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
