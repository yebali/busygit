package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/graph"
)

type logMsg struct {
	lr   *git.LogReader
	cs   []git.Commit
	done bool
	err  error
}

// fadeTick redraws while the selected tip row's highlight fades; at is the selection it belongs to.
type fadeTick struct{ at time.Time }

const (
	tipFade   = 700 * time.Millisecond
	fadeFrame = 33 * time.Millisecond // 30 fps is smooth for a short background fade and halves the redraws
)

const logBatch = 5000

// readMore reads one more batch of the remaining history.
func readMore(lr *git.LogReader) tea.Cmd {
	return func() tea.Msg {
		cs, done, err := lr.Next(logBatch)
		return logMsg{lr: lr, cs: cs, done: done, err: err}
	}
}

func (m *Model) applyLog(msg logMsg) tea.Cmd {
	if msg.lr != m.logr {
		return nil // a read started before the re-read
	}
	if len(msg.cs) > 0 {
		m.d.Log = git.WithWIP(append(m.d.Log, msg.cs...), m.d.Snap)
		m.logChanged()
	}
	if msg.err != nil || msg.done {
		m.d.LogDone, m.logr = true, nil
		if msg.err != nil {
			return m.toast(ToastErr, strings.Split(msg.err.Error(), "\n")...)
		}
		return nil
	}
	return readMore(m.logr)
}

// reachOf returns the commits reachable from h within the loaded history. History is read in date order, so every descendant of a loaded commit is loaded too, which makes the result exact within the loaded range.
func (m *Model) reachOf(h string) map[string]bool {
	if h == "" {
		return nil
	}
	if m.reach == nil || len(m.reach) > 32 {
		m.reach = map[string]map[string]bool{}
	}
	if set, ok := m.reach[h]; ok {
		return set
	}
	set := map[string]bool{}
	stack := []string{h}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if set[x] {
			continue
		}
		set[x] = true
		if c := m.commit(x); c != nil {
			stack = append(stack, c.Parents...)
		}
	}
	m.reach[h] = set
	return set
}

// refHash is the hash of "origin/<name>" or "<name>".
func (m *Model) refHash(ref string) string {
	if n, ok := strings.CutPrefix(ref, "origin/"); ok {
		if b := m.d.Snap.Get(n); b != nil {
			return b.Origin
		}
	}
	if b := m.d.Snap.Get(ref); b != nil {
		return b.Tip
	}
	return ""
}

// ownFrom is the boundary commit that separates the branch's own commits ("" if none).
func (m *Model) ownFrom(b *git.Branch) string {
	r := m.d.Rels[b.Name]
	switch r.Kind {
	case git.KindAhead:
		return m.refHash(r.Against)
	case git.KindMerged:
		if c := m.commit(r.MergeHash); c != nil && len(c.Parents) > 0 {
			return c.Parents[0]
		}
	}
	return ""
}

func (m *Model) depth(b *git.Branch) int {
	d := 0
	for x := b; x != nil && !x.Root && d < 64; x = m.d.Snap.Get(x.Base) {
		d++
	}
	return d
}

func (m *Model) wipOf(b *git.Branch) string {
	if dirty(b) > 0 && m.commit("~"+b.Name) != nil {
		return "~" + b.Name
	}
	return b.Tip
}

// graphHeads is the order in which lines are claimed: root main → develop → release, then by stacking depth.
func (m *Model) graphHeads() []graph.Head {
	var out []graph.Head
	add := func(b *git.Branch) {
		c, t, o := m.color(b.Name), m.wipOf(b), b.Origin
		switch {
		case o == "" || o == b.Tip || m.reachOf(b.Tip)[o]:
			out = append(out, graph.Head{Hash: t, Color: c, Branch: b.Name})
		case m.reachOf(o)[b.Tip]:
			out = append(out, graph.Head{Hash: o, Color: c, Branch: b.Name})
		default:
			out = append(out, graph.Head{Hash: t, Color: c, Branch: b.Name}, graph.Head{Hash: o, Color: c, Branch: b.Name})
		}
	}
	for _, n := range []string{"main", "develop", "release"} {
		if b := m.d.Snap.Get(n); b != nil {
			add(b)
		}
	}
	var rest []*git.Branch
	for _, b := range m.d.Snap.Branches {
		if !b.Root {
			rest = append(rest, b)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return m.depth(rest[i]) < m.depth(rest[j]) })
	for _, b := range append(rest, m.d.Snap.OriginOnly...) {
		add(b)
	}
	return out
}

// ensureLayout recomputes the layout only when the history has changed.
func (m *Model) ensureLayout() {
	if m.lay != nil {
		return
	}
	rows := make([]graph.Row, len(m.d.Log))
	for i, c := range m.d.Log {
		rows[i] = graph.Row{Hash: c.Hash, Parents: c.Parents, WIP: c.WIP != ""}
	}
	m.lay = graph.Lay(rows, m.graphHeads(), cUnnamed)
}

// prepGraph settles the layout and scroll before drawing (so sending the stem image and drawing the screen use the same values).
func (m *Model) prepGraph() {
	m.ensureLayout()
	if m.centerTip {
		m.centerOnTip()
		m.centerTip = false
	}
	m.clampG()
}

func (m *Model) rowOf(h string) int {
	m.commit(h)
	if i, ok := m.idx[h]; ok {
		return i
	}
	return -1
}

func day(now, t time.Time) string {
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.Date()
	yd := now.AddDate(0, 0, -1)
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return "today " + t.Format("15:04")
	case yd.Year() == y2 && yd.Month() == m2 && yd.Day() == d2:
		return "yesterday " + t.Format("15:04")
	case y1 == y2:
		return t.Format("01-02 15:04")
	}
	return t.Format("2006-01-02")
}

// chips returns the commit's chips: local first (current branch first, then root), then origin.
func (m *Model) chips(h string, y, x0 int) string {
	var loc []*git.Branch
	for _, b := range m.d.Snap.Branches {
		if b.Tip == h {
			loc = append(loc, b)
		}
	}
	sort.SliceStable(loc, func(i, j int) bool {
		if m.isHere(loc[i]) != m.isHere(loc[j]) {
			return m.isHere(loc[i])
		}
		return loc[i].Root && !loc[j].Root
	})
	var parts []string
	x := x0
	add := func(s, name string) {
		w := ansi.StringWidth(s)
		m.hit(Rect{x, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.choose(name); return nil })
		parts = append(parts, s)
		x += w + 1
	}
	for _, b := range loc {
		c, at := m.color(b.Name), b.Name == m.sel
		pre := ""
		if m.isHere(b) {
			pre = "✓"
		}
		text := " " + pre + b.Name
		r := m.d.Rels[b.Name]
		if r.Kind == git.KindBehind {
			text += fmt.Sprintf(" ↓%d", r.Behind)
		}
		text += " "
		s := fg(cInk).on(c)
		if r.Kind == git.KindMerged && !at {
			s = fg(c).on(cChip)
		}
		if at {
			s = s.bold().under()
		}
		chip := s.r(text)
		if b.Origin == h { // if origin is on the same commit, append origin after the name
			chip += fg(mix(c, cMut, .55)).r(" origin")
		} else if _, s := m.noRemote(b); s != "" {
			chip += " " + s
		}
		add(chip, b.Name)
	}
	for _, b := range m.d.Snap.All() {
		if b.Origin == h && (b.Tip != h || b.OriginOnly) { // a local branch on the same commit already says "origin" in its chip
			add(fg(mix(m.color(b.Name), cDim, .6)).r("origin/"+b.Name), b.Name)
		}
	}
	for _, t := range m.tagsAt(h) {
		s := fg(cKey)
		if tagID(t.Name) == m.sel {
			s = s.bold().under()
		}
		add(s.r("◆ "+t.Name), tagID(t.Name))
	}
	return strings.Join(parts, " ")
}

// tipBg is the selected tip row's background: bright when selected, easing out to a faint tint over tipFade.
func (m *Model) tipBg() string {
	p := min(max(float64(m.now().Sub(m.flashAt))/float64(tipFade), 0), 1)
	return mix(cKey, cBg, .72-.5*(1-math.Pow(1-p, 3)))
}

func (m *Model) graphH() int { return max(m.p.Graph.H-2, 0) }

// follow scrolls after the cursor with one line of margin when it leaves the pane (no margin if the pane is shorter than three lines).
func (m *Model) follow() {
	i, h := m.rowOf(m.gCursor), m.graphH()
	if i < 0 || h <= 0 {
		return
	}
	mg := min(1, h/3)
	if i < m.gTop+mg {
		m.gTop = i - mg
	} else if i > m.gTop+h-1-mg {
		m.gTop = i - h + 1 + mg
	}
	m.clampG()
}

func (m *Model) clampG() { m.gTop = max(min(m.gTop, len(m.d.Log)-m.graphH()), 0) }

// centerTip centers the selected branch's (or tag's) tip in the pane; if the origin tip would scroll off the top, it scrolls back down as far as the local tip stays visible.
func (m *Model) centerOnTip() {
	tip, _ := m.selRef()
	var orig string // only a local branch has a separate origin tip
	if b := m.selected(); b != nil {
		tip, orig = b.Tip, b.Origin
	}
	h := m.graphH()
	ti := m.rowOf(tip)
	if ti < 0 {
		return
	}
	m.gTop = ti - h/2
	m.clampG()
	if oi := m.rowOf(orig); oi >= 0 && oi < m.gTop {
		up := m.gTop - oi
		if ti+up+1 < m.gTop+h {
			m.gTop -= up + 1
		}
	}
	m.clampG()
}

// gMove moves the cursor and, on a row with a chip, selects that branch (on a ◌ row, that branch).
func (m *Model) gMove(d int) {
	i := m.rowOf(m.gCursor) + d
	if i < 0 || i >= len(m.d.Log) {
		return
	}
	m.gTo(m.d.Log[i].Hash)
}

func (m *Model) gTo(h string) {
	m.gCursor = h
	c := m.commit(h)
	if m.tagView { // the tags view stays: only a tag on this commit gets selected
		if ts := m.tagsAt(h); len(ts) > 0 {
			m.choose(tagID(ts[0].Name))
		}
	} else if c != nil && c.WIP != "" {
		m.choose(c.WIP)
	} else {
		var pick *git.Branch
		for _, b := range m.d.Snap.Branches {
			if b.Tip == h && (pick == nil || m.isHere(b) && !m.isHere(pick) || b.Root && !pick.Root && !m.isHere(pick)) {
				pick = b
			}
		}
		for _, b := range m.d.Snap.OriginOnly {
			if pick == nil && b.Tip == h {
				pick = b
			}
		}
		if pick != nil {
			m.choose(pick.Name)
		}
	}
	m.srcBranch = false // the Diff pane shows this commit's changes
	m.follow()
}

func (m *Model) graphKey(k string) (tea.Cmd, bool) {
	switch k {
	case "up":
		m.gMove(-1)
	case "down":
		m.gMove(1)
	case "left":
		m.focus, m.srcBranch = FocusTree, true
	case "right", "enter": // into the files of the cursor's commit, in the Diff pane's tree
		return m.toList(FocusDTree), true
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) renderGraph(r Rect) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	m.prepGraph()
	w, h := r.W-2, r.H-2
	img, sw := m.stemsOn(), m.stemW()
	b := m.selected()
	var own, base map[string]bool
	tip, oc := "", cKey
	if b != nil {
		tip, oc = b.Tip, m.color(b.Name)
		if from := m.ownFrom(b); from != "" && !b.Root {
			own, base = m.reachOf(b.Tip), m.reachOf(from)
		}
	} else if o := m.originSel(); o != nil {
		tip = o.Tip
	}
	marks := m.oriMarks()
	isOwn := func(c *git.Commit) bool {
		if c.WIP != "" {
			return b != nil && c.WIP == b.Name
		}
		return own != nil && own[c.Hash] && !base[c.Hash]
	}
	body := make([]string, 0, h)
	for i := m.gTop; i < m.gTop+h && i < len(m.d.Log); i++ {
		c := &m.d.Log[i]
		y := r.Y + 1 + (i - m.gTop)
		var g strings.Builder
		gw := sw
		if img {
			g.WriteString(stemCells(m.stemOn().id, i-m.gTop, sw))
		} else {
			gw = len(m.lay.Cells[i])
			for _, cell := range m.lay.Cells[i] {
				if gl := cell.Glyph(); gl == " " {
					g.WriteString(" ")
				} else {
					g.WriteString(fg(cell.Color).r(gl))
				}
			}
		}
		mark, bg := " ", ""
		on := c.Hash == m.gCursor && m.focus != FocusTree
		switch {
		case on && m.focus == FocusGraph:
			mark, bg = fg(cKey).r("▌"), "#2B3550"
		case on:
			mark, bg = fg(cMut).r("▌"), "#232A3B"
		case c.Hash == tip:
			bg = m.tipBg()
		case isOwn(c):
			mark, bg = fg(oc).r("▎"), mix(oc, cBg, .13)
		}
		right := ""
		if c.WIP == "" {
			// One cell before the hash: ↑ for a commit not yet pushed, ↓ for one not yet pulled (on any branch). The hash takes the same color.
			mk, hs := " ", fg(cMut)
			switch k := marks[c.Hash]; {
			case k&markOut != 0:
				mk, hs = fg(cAhead).bold().r("↑"), fg(cAhead)
			case k&markIn != 0:
				mk, hs = fg(cBehind).bold().r("↓"), fg(cBehind)
			}
			if c.Hash == tip {
				hs = fg("#FFFFFF").bold()
			} else if on {
				hs = fg(cKey)
			}
			right = " " + mk + " " + hs.r(short(c.Hash))
			if w >= 96 {
				right = "  " + fg(cMut).r(fit(c.Author, 8)) + right
			}
			if w >= 64 {
				right += " " + fg(cMut).r(fmt.Sprintf("%11s", day(m.now(), c.When)))
			}
		}
		hash := c.Hash
		m.hit(Rect{r.X + 1, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusGraph; m.gTo(hash); return nil })
		lead := 1 + gw + 1                    // cursor mark + stem + one cell
		mid := m.chips(c.Hash, y, r.X+1+lead) // the chip hit is registered after the row hit, so it is found first
		ms := fg(cFg)
		switch {
		case c.WIP != "":
			ms = fg(cKey)
		case c.Hash == tip:
			ms = fg("#FFFFFF").bold()
		case len(c.Parents) > 1:
			ms = fg(cMut)
		case isOwn(c):
			ms = fg("#F5F6FA").bold()
		}
		if mid != "" {
			mid += " "
		}
		mid += ms.r(c.Subject)
		avail := w - lead - ansi.StringWidth(right)
		if on && m.focus == FocusGraph {
			m.anchor = &spot{r.X + 1 + lead + min(ansi.StringWidth(mid), max(avail, 0)), y}
		}
		line := mark + g.String() + " " + fit(mid, max(avail, 0)) + right
		line = fit(line, w)
		if bg != "" {
			line = paint(line, bg)
		}
		body = append(body, line)
	}
	total := fmt.Sprint(len(m.d.Log))
	if !m.d.LogDone {
		total = "…"
	}
	n := len(m.d.Log)
	pos := fmt.Sprintf("%d–%d/%s", min(m.gTop+1, n), min(m.gTop+h, n), total)
	foot := ""
	if m.focus == FocusGraph {
		foot = "↑↓ commits  enter files  ? legend"
	}
	return box(r, 4, "Commits · all branches"+m.titleSpin(), fg(cMut).r(pos), fg(cMut).r(foot), m.focus == FocusGraph, body)
}

const (
	markOut byte = 1 << iota // commit only in local (to push)
	markIn                   // commit only on origin (to pull)
)

// oriMarks records, per commit, on which branch it is a commit to push (markOut) or pull (markIn). Branches without a remote are not marked (consistent with ∅ in the Branches pane).
// It is recomputed only when the history or state changes.
func (m *Model) oriMarks() map[string]byte {
	if m.marks != nil {
		return m.marks
	}
	m.marks = map[string]byte{}
	set := func(hs []string, k byte) {
		for _, h := range hs {
			m.marks[h] |= k
		}
	}
	for _, b := range m.d.Snap.Branches {
		switch m.d.Ori[b.Name].Kind {
		case git.OriIn, git.OriOut, git.OriDiv:
			out, in := m.diverge(b.Tip, b.Origin)
			set(out, markOut)
			set(in, markIn)
		}
	}
	return m.marks
}

// diverge returns the commits reachable only from a and those reachable only from z. History is in date order (children before parents), so it scans once from the top,
// passing where each commit is reachable from down to its parents, and stops once no commit reachable from only one side remains (nothing below where the two tips meet is visited).
// If either is outside the loaded history, it returns nothing.
func (m *Model) diverge(a, z string) (onlyA, onlyZ []string) {
	ia, iz := m.rowOf(a), m.rowOf(z)
	if ia < 0 || iz < 0 || ia == iz {
		return nil, nil
	}
	from := map[int]byte{ia: 1, iz: 2} // 1 reachable from a, 2 reachable from z, 3 both
	pend := 2                          // number of not-yet-visited commits reachable from only one side
	for i := min(ia, iz); i < len(m.d.Log) && pend > 0; i++ {
		f := from[i]
		switch f {
		case 0:
			continue
		case 1:
			onlyA = append(onlyA, m.d.Log[i].Hash)
		case 2:
			onlyZ = append(onlyZ, m.d.Log[i].Hash)
		}
		if f != 3 {
			pend--
		}
		for _, p := range m.d.Log[i].Parents {
			j := m.rowOf(p)
			old := from[j]
			if j < 0 || old|f == old {
				continue
			}
			if old == 1 || old == 2 {
				pend--
			}
			if old|f != 3 {
				pend++
			}
			from[j] = old | f
		}
	}
	return onlyA, onlyZ
}
