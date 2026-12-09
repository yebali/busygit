package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// TreeRow is one row of the Branches pane. If Ghost is set, it is the create dialog's new-branch slot (B is nil).
// Group is the "origin only" title row (B is nil); below it come the branches that exist only on origin (B.OriginOnly).
// In the tags view every row is a tag (T).
type TreeRow struct {
	B       *git.Branch
	T       *git.Tag
	Pending string // not selectable until git creates the branch
	Ghost   bool
	Group   bool
}

// originGroup is m.sel while the "origin only" title row is selected. It has a space, so no branch can have this name.
const originGroup = "origin only"

// id is what m.sel holds while the row is selected ("" for the new-branch slot).
func (r TreeRow) id() string {
	switch {
	case r.Group:
		return originGroup
	case r.T != nil:
		return tagID(r.T.Name)
	case r.B != nil:
		return r.B.Name
	}
	return ""
}

// treeRows is the list of local branches ordered by a single rule (git.Ordered), then the "origin only" group ordered the same way.
// While the create dialog is open, the new-branch slot is placed right below base.
func (m *Model) treeRows() []TreeRow {
	if !m.tagView {
		return m.branchRows()
	}
	out := make([]TreeRow, 0, len(m.d.Snap.Tags))
	for _, t := range m.d.Snap.Tags {
		out = append(out, TreeRow{T: t})
	}
	return out
}

// branchRows is the branches view of the pane. The pane is sized by it in both views, so switching to tags keeps the layout.
func (m *Model) branchRows() []TreeRow {
	var out []TreeRow
	_, gb := m.ghostOf()
	for _, b := range git.Ordered(m.d.Snap.Branches, m.d.Rels) {
		out = append(out, TreeRow{B: b})
		if gb == b.Name {
			out = append(out, TreeRow{Ghost: true})
		}
	}
	if a := m.activity; a.running && a.row != originGroup && m.d.Snap.Get(a.row) == nil && m.d.Snap.GetOriginOnly(a.row) == nil {
		out = append(out, TreeRow{Pending: a.row})
	}
	if !m.hasOrigin() && !(m.activity.row == originGroup && m.activity.running) {
		return out
	}
	out = append(out, TreeRow{Group: true})
	if m.originOpen() {
		for _, b := range git.Ordered(m.d.Snap.OriginOnly, m.d.Rels) {
			out = append(out, TreeRow{B: b})
		}
	}
	return out
}

func (m *Model) treeIndex(rows []TreeRow) int {
	for i, r := range rows {
		if id := r.id(); id != "" && id == m.sel {
			return i
		}
	}
	return -1
}

// treeMove moves the selected row by d (skipping the new-branch slot row). It returns true if it moved.
func (m *Model) treeMove(d int) bool {
	rows := m.treeRows()
	i := m.treeIndex(rows)
	for j := i + d; j >= 0 && j < len(rows); j += d {
		if id := rows[j].id(); id != "" {
			m.choose(id)
			return true
		}
	}
	return false
}

// choose selects a branch (or a tag) and makes the list follow its row, switching the pane to the view that lists it. The Uncommitted pane shows that branch's uncommitted changes.
func (m *Model) choose(name string) {
	if name != "" && strings.HasPrefix(name, tagPrefix) != m.tagView {
		m.tagView, m.otherSel = !m.tagView, m.sel
	}
	if name != m.sel {
		m.sel = name
		m.selChanged = true
	}
	m.tFollow, m.srcBranch = true, true
}

func (m *Model) treeKey(k string) (tea.Cmd, bool) {
	switch k {
	case "up": // going up from the top row leads to the Folder pane
		if !m.treeMove(-1) && m.p.WD.H > 0 {
			m.focus = FocusWD
		}
	case "down":
		m.treeMove(1)
	case "left":
	case "right":
		return m.toGraph(), true
	case "enter": // to the branch's uncommitted changes if it has any (the Files pane for the ✓ branch, the Diff pane's tree for another worktree's), otherwise to the commit graph. On the "origin only" title row, fold or open the group.
		if m.sel == originGroup {
			m.foldOrigin()
			return nil, true
		}
		if b := m.selected(); b != nil && dirty(b) > 0 {
			if m.isHere(b) {
				return m.toList(FocusFiles), true
			}
			return m.toList(FocusDTree), true
		}
		return m.toGraph(), true
	default:
		return nil, false
	}
	return nil, true
}

// abText is the right-hand column of a row: the compared branch (base) in 8 cells + ahead/behind in 8 cells. For a merged branch, where it was merged (PR/commit).
// The root has no base to compare with, so it is left empty (the difference from origin is shown as ↑N ↓N after the name). If bare, the base name is omitted.
func (m *Model) abText(b *git.Branch, bare bool) string {
	r := m.d.Rels[b.Name]
	pad := strings.Repeat(" ", 8)
	if bare {
		pad = ""
	}
	num := func(a, bh int, ac string) string {
		as, bs := "", ""
		if a > 0 || ac == cMut {
			as = fmt.Sprintf("+%d", a)
		}
		if bh > 0 {
			bs = fmt.Sprintf("↓%d", bh)
		}
		return fg(ac).r(fmt.Sprintf("%3s", as)) + " " + fg(cBehind).r(fmt.Sprintf("%4s", bs))
	}
	if b.Root {
		return pad + strings.Repeat(" ", 8)
	}
	base := m.d.Snap.Get(b.Base)
	if base == nil {
		return ""
	}
	left := ""
	if !bare {
		left = fg(mix(m.color(base.Name), cBg, .6)).r(fit(base.Name, 8))
	}
	if r.Kind == git.KindMerged {
		return left + fg(cMut).r(fmt.Sprintf("%8s", r.PR))
	}
	ac := cMut
	if r.Ahead > 0 {
		ac = cAhead
	}
	return left + num(r.Ahead, r.Behind, ac)
}

// tag is a tag after the name. If must, it is shown even if the name has to be shortened; otherwise only when the whole name fits.
// If short is set (origin marker), its short form claims space before any other tag, and is expanded to the long form if the whole name fits and room remains.
type tag struct {
	s     string
	must  bool
	short string
}

func (m *Model) tags(b *git.Branch) []tag {
	if b.OriginOnly {
		return m.originTags(b)
	}
	r, o := m.d.Rels[b.Name], m.d.Ori[b.Name]
	opt := fg(cMut)
	var t []tag
	if busy(b) {
		t = append(t, tag{s: fg(cErr).r("rebasing"), must: true})
	}
	if b.WT != nil && !m.isHere(b) {
		t = append(t, tag{s: wtMark, must: true})
	}
	switch r.Kind {
	case git.KindMerged:
		t = append(t, tag{s: fg(cMut).r("merged"), must: true})
	case git.KindBehind:
		t = append(t, tag{s: fg(cBehind).r("no commits"), must: true})
	}
	if !b.Root && !b.Recorded {
		t = append(t, tag{s: opt.r("guessed"), must: false})
	}
	if m.fetching { // while fetching, origin is moving, so the comparison is hidden
		return t
	}
	// Difference from origin: nothing if equal, otherwise ↑ commits to push ↓ commits to pull
	up, dn := oriArrows(o)
	var s string
	switch o.Kind {
	case git.OriIn:
		s = dn
	case git.OriOut:
		s = up
	case git.OriDiv:
		s = up + " " + dn
	}
	if s != "" {
		t = append(t, tag{s, true, s})
	}
	if l, s := m.noRemote(b); s != "" {
		t = append(t, tag{l, true, s})
	}
	return t
}

// noRemote returns the long and short forms of the no-remote (∅) / deleted-on-remote (✗) tag, shared by the Branches pane and the Commits pane chips. "" otherwise.
func (m *Model) noRemote(b *git.Branch) (long, short string) {
	opt := fg(cMut)
	switch m.d.Ori[b.Name].Kind {
	case git.OriNone:
		if m.d.Rels[b.Name].Kind != git.KindMerged {
			return opt.r("no remote"), opt.r("∅")
		}
	case git.OriGone:
		return opt.r("remote gone"), opt.r("✗")
	}
	return "", ""
}

// nameText paints the name (underlining the matched part while searching).
func (m *Model) nameText(b *git.Branch, bold bool) string {
	c := m.color(b.Name)
	if b.OriginOnly && !bold {
		c = mix(c, cBg, .72)
	}
	s := fg(c)
	if bold {
		s = s.bold()
	}
	return m.highlight(b.Name, s)
}

func (m *Model) color(name string) string {
	if c, ok := m.d.Colors[name]; ok {
		return c
	}
	return cUnnamed
}

// treeFit is the pane width at which no branch row is truncated (border included). It sets the default width of the left column.
func (m *Model) treeFit() int {
	w, cw := 0, m.dirtyW()
	for _, b := range m.d.Snap.Branches {
		n := 3 + ansi.StringWidth(b.Name) + 17 + cw
		for _, t := range m.tags(b) {
			n += ansi.StringWidth(t.s) + 1
		}
		w = max(w, n)
	}
	return w + 2
}

// dirtyW is the width of the changed-file-count column (" ±16"), including the leading space. It is 0 when no branch has changed files, so the column is omitted.
func (m *Model) dirtyW() int {
	w := 0
	for _, b := range m.d.Snap.Branches {
		if n := dirty(b); n > 0 {
			w = max(w, len(fmt.Sprint(n))+2)
		}
	}
	return w
}

// treeLine draws one branch row in w cells. When narrow, it shortens the start of the name (what tells branches apart is the end of the name) and keeps the right-hand column.
// Before the right-hand column, the changed-file-count column (±16) sits at the same position on every row.
func (m *Model) treeLine(b *git.Branch, w int) string {
	sel := b.Name == m.sel
	mark := " "
	if sel {
		mark = fg(cKey).r("▌")
	}
	dot := "  "
	if b.OriginOnly {
		dot = fg(cDim).r("○") + " "
	} else if m.isHere(b) {
		dot = fg(cWt).bold().r("✓") + " "
	}
	if row, symbol := m.rowMark(); row == b.Name {
		dot = symbol + dot
	}
	ab := ""
	if w >= 30 {
		ab = m.abText(b, w < 46)
	}
	cw := m.dirtyW()
	avail := w - 1 - ansi.StringWidth(dot) - cw
	if ab != "" {
		avail -= ansi.StringWidth(ab) + 1
	}
	name := m.nameText(b, sel)
	nw := ansi.StringWidth(name)
	tags, used := m.tags(b), 0
	use := make([]string, len(tags)) // form used for each tag ("" = not shown)
	fits := func(n int, must bool) bool {
		keep := nw // name cells that cannot be given up to tags
		if must {
			keep = min(nw, 10)
		}
		return used+n <= avail-keep
	}
	take := func(i int, s string) { use[i], used = s, used+ansi.StringWidth(s)+1 }
	// Space priority: origin marker (short form) → status tag (even if the name shrinks to 10 cells) → origin long form only if the whole name fits → the rest
	for i, t := range tags {
		if t.short != "" && fits(ansi.StringWidth(t.short)+1, true) {
			take(i, t.short)
		}
	}
	for i, t := range tags {
		if t.short == "" && t.must && fits(ansi.StringWidth(t.s)+1, true) {
			take(i, t.s)
		}
	}
	for i, t := range tags {
		if d := ansi.StringWidth(t.s) - ansi.StringWidth(t.short); use[i] != "" && use[i] != t.s && fits(d, false) {
			use[i], used = t.s, used+d
		}
	}
	for i, t := range tags {
		if !t.must && fits(ansi.StringWidth(t.s)+1, false) {
			take(i, t.s)
		}
	}
	if room := max(avail-used, 1); nw > room {
		name = ansi.TruncateLeft(name, nw-room+1, fg(cMut).r("…"))
	}
	mid := name
	for _, s := range use {
		if s != "" {
			mid += " " + s
		}
	}
	line := mark + dot + fit(mid, max(avail, 1))
	n := ""
	if d := dirty(b); d > 0 {
		n = fmt.Sprintf("±%d", d)
	}
	line += fg(cKey).bold().r(fmt.Sprintf("%*s", cw, n))
	if ab != "" {
		line += " " + ab
	}
	line = fit(line, w)
	switch {
	case sel:
		line = paint(line, cSel)
	case m.isHere(b):
		line = paint(line, "#1B2822")
	}
	return line
}

// renderTree draws the whole Branches pane (border included).
func (m *Model) renderTree(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	w, ih := r.W-2, r.H-2
	m.ghost = nil
	listH := ih
	var sline []string
	if m.search != nil && listH > 1 {
		sline = []string{m.searchLine(w)}
		listH--
	}
	rows := m.treeRows()
	if m.tFollow {
		if i := m.treeIndex(rows); i >= 0 {
			if i < m.tTop {
				m.tTop = i
			} else if i >= m.tTop+listH {
				m.tTop = i - listH + 1
			}
		}
		m.tFollow = false
	}
	m.tTop = max(min(m.tTop, len(rows)-listH), 0)
	body := append(make([]string, 0, ih), sline...)
	for i := 0; i < listH; i++ {
		j := m.tTop + i
		if j >= len(rows) {
			body = append(body, "")
			continue
		}
		y := r.Y + 1 + len(sline) + i
		if name := rows[j].Pending; name != "" {
			_, symbol, _ := m.branchStatus()
			body = append(body, " "+symbol+" "+name)
			continue
		}
		if rows[j].Ghost {
			body = append(body, m.ghostLine(w))
			m.ghost = &ghostRow{r.X + 1, y, body[len(body)-1]}
			continue
		}
		if rows[j].Group {
			body = append(body, m.groupLine(w))
			if m.sel == originGroup && m.focus == FocusTree {
				m.anchor = &spot{r.X + 1 + ansi.StringWidth(strings.TrimRight(ansi.Strip(body[len(body)-1]), " ")), y}
			}
			m.hit(Rect{r.X + 1, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.choose(originGroup); m.foldOrigin(); return nil })
			continue
		}
		id, name := rows[j].id(), ""
		if t := rows[j].T; t != nil {
			body, name = append(body, m.tagLine(t, w)), t.Name
		} else {
			body, name = append(body, m.treeLine(rows[j].B, w)), rows[j].B.Name
		}
		m.anchorAt(FocusTree, id == m.sel, r.X+min(4+ansi.StringWidth(name), w), y) // mark, dot or ◆, space, name
		m.hit(Rect{r.X + 1, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.choose(id); return nil })
	}
	foot := fg(cAhead).r("↑") + fg(cMut).r(" to push  ") + fg(cBehind).r("↓") + fg(cMut).r(" to pull · same as in Commits")
	if m.tagView {
		foot = fg(cKey).r("◆") + fg(cMut).r(" tag · newest first · ") + fg(cKey).bold().r("[ ]") + fg(cMut).r(" branches")
		if len(rows) == 0 && len(body) > len(sline) {
			body[len(sline)] = fg(cMut).r(" No tags yet")
		}
	}
	if _, symbol, text := m.branchStatus(); text != "" {
		// Keep the end of a long ref visible even in a narrow Branches pane.
		verb, detail, _ := strings.Cut(text, " ")
		room := max(1, w-3-ansi.StringWidth(verb)-3)
		if n := ansi.StringWidth(detail); n > room {
			detail = ansi.TruncateLeft(detail, n-room+1, "…")
		}
		foot = symbol + " " + fg(cFg).r(verb+" "+detail)
	}
	title, ox, ow := m.viewTitle()
	head := 4 // "╭─ " and the pane number ("2 ")
	if m.focus == FocusTree {
		head += 2 // "● "
	}
	m.hit(Rect{r.X + head + ox, r.Y, ow, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.switchView(); return nil })
	return boxp(r, 2, title, fg(cKey).bold().r("/")+fg(cMut).r(" search"), foot, m.focus == FocusTree, body)
}

// count is a number with its English noun: 1 tab, 2 tabs, 3 branches.
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	if strings.HasSuffix(noun, "ch") || strings.HasSuffix(noun, "s") {
		return fmt.Sprint(n) + " " + noun + "es"
	}
	return fmt.Sprint(n) + " " + noun + "s"
}

func short(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// oriArrows are o's ↑ commits to push and ↓ commits to pull, in the symbols and colors of the arrows before hashes in the commit graph.
func oriArrows(o git.OriRel) (up, dn string) {
	return fg(cAhead).bold().r(fmt.Sprintf("↑%d", o.Ahead)), fg(cBehind).bold().r(fmt.Sprintf("↓%d", o.Behind))
}
