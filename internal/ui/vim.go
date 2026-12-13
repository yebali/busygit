package ui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) vimOn() bool { return m.sizes.Vim }

// toggleVim flips the Vim keys switch and saves it with the pane sizes.
func (m *Model) toggleVim() tea.Cmd {
	m.sizes.Vim = !m.sizes.Vim
	msg := "Vim keys off"
	if m.sizes.Vim {
		msg = "Vim keys on"
	}
	return tea.Batch(m.saveSizes(), m.toast(ToastOK, msg))
}

// vimState is a Vim keys sequence in progress.
type vimState struct {
	pend  string          // first key of a sequence waiting for the next one: g d y z ctrl+w
	count int             // count typed before a move (0: none)
	list  *fileList       // V: the file list the range runs on (nil: no range); it ends if the list leaves the focus or is reread from elsewhere
	key   string          // V: the source the list held when the range started
	adir  string          // V: the row the range started on: a folder by path, or else file afi
	afi   int             // V: (see adir)
	added map[string]bool // V: files the range marked (paths), so shrinking it un-marks only those
}

var vimArrows = map[string]string{"h": "left", "j": "down", "k": "up", "l": "right"}

// vimKey is the key handling while Vim keys is on. It turns vim keys into the keys press already knows.
func (m *Model) vimKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if m.mod != nil || m.typing() { // a sequence doesn't wait behind a dialog or the search line
		m.vim.pend, m.vim.count = "", 0
	}
	switch {
	case k == "ctrl+c":
		return m.press(k)
	case m.typing(): // letters are text here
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

// typing reports whether the keys go to a text field: the search line, or a dialog that takes typed text.
func (m *Model) typing() bool {
	_, ok := m.mod.(paster)
	return m.search != nil || m.searchingFiles() != nil || ok
}

// far is a move past either end of any pane; moveBy clamps it.
const far = 1 << 30

// normal reads a key on the main screen (no dialog open), keeping a V range in step with the cursor.
func (m *Model) normal(k string) tea.Cmd {
	acts := m.vim.pend == "" && (k == "s" || k == "u" || k == "space" || k == "a") || m.vim.pend == "d" && k == "d"
	if acts { // the marks stay; the range is done, so space and a change them as usual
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

// normalKey reads one key: counts, sequences, and the keys press already knows.
func (m *Model) normalKey(k string) tea.Cmd {
	if len(k) == 1 && (k >= "1" && k <= "9" || k == "0" && m.vim.count > 0) && m.vim.pend == "" {
		m.vim.count = m.vim.count*10 + int(k[0]-'0')
		return nil
	}
	pend, count := m.vim.pend, m.vim.count
	n := max(count, 1)
	m.vim.pend, m.vim.count = "", 0
	if pend != "" { // a key that doesn't complete the sequence cancels it and is dropped
		return m.sequence(pend, k)
	}
	switch k {
	case "j":
		if n == 1 { // through press, so k on the top branch still steps up to the Folder pane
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
		m.vim.pend, m.vim.count = k, count // the count stays on show; it doesn't repeat the sequence
	case "V":
		return m.startRange()
	case "esc":
		m.endRange()
		return m.press(k)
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

// paneDirs is where ctrl+w h j k l goes from each pane, as goPane keys. The left column is 1 Folder, 2 Branches, 3 Files; the right is 4 Commits over 5 Diff,
// whose file tree (FocusDTree, "tree") sits left of the diff itself (FocusDiff, "diff").
var paneDirs = map[Focus]map[string]string{
	FocusWD:    {"j": "2", "l": "4"},
	FocusTree:  {"j": "3", "k": "1", "l": "4"},
	FocusFiles: {"k": "2", "l": "5"},
	FocusGraph: {"h": "2", "j": "5"},
	FocusDTree: {"h": "3", "k": "4", "l": "diff"},
	FocusDiff:  {"h": "tree", "k": "4"},
}

// sequence completes a two-key sequence started by pend.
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

// moveBy moves the focused pane's cursor d rows, stopping at the first or last row. The selection changes once, however far it goes.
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
		m.dTop = max(m.dTop+d, 0) // drawing clamps the bottom
	}
}

// selIDs is the selectable rows (branches, tags, group titles) in order.
func selIDs(rows []TreeRow) []string {
	var out []string
	for _, r := range rows {
		if id := r.id(); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// page is the focused pane's inner height (at least 1).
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

// startRange starts (or, when one is going, ends) a V range at the cursor of the focused file list.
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

// rangeLive reports whether a V range is going on the focused list as it started: same list (so same tab), same source, marks not cleared
// (staging or discarding clears them, also from the hint line or palette).
func (m *Model) rangeLive() bool {
	if m.vim.list == nil || m.focus != FocusFiles && m.focus != FocusDTree {
		return false
	}
	l := m.listOf(m.focus).l
	return l == m.vim.list && l.key == m.vim.key && l.marks != nil
}

// syncRange marks the files on the rows between the anchor and the cursor (a folder row stands for its files), and un-marks the ones the range marked that it no longer covers.
// Marks made with space or a stay.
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
	if a < 0 || c < 0 { // the anchor row is folded away or gone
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

// vimIndicator is what the right end of the key-hint line shows while Vim keys is on: the keys of a sequence in progress, the V range, or VIM.
func (m *Model) vimIndicator() string {
	switch {
	case !m.vimOn():
		return ""
	case m.mod != nil: // keys typed before the dialog opened are dropped on its first key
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

// vimHints rewrites a pane's key hints for Vim keys: hjkl for the arrows, dd and yy, and V in Files on uncommitted changes.
var vimArrowText = strings.NewReplacer("↑↓→", "jkl", "↑↓", "jk", "↓", "j", "←", "h", "→", "l")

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

// vimHelp is the help rows that exist only for Vim keys (the first replaces 1–5); choosing one just closes help.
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

// vimHelpKeys is helpKeys rewritten for Vim keys, built once.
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

// helpRows is every key for the help dialog, rewritten for Vim keys when it is on.
func (m *Model) helpRows() [][2]string {
	if m.vimOn() {
		return vimHelpKeys
	}
	return helpKeys
}
