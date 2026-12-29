package ui

import (
	"fmt"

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

// fadeTick 은 선택한 끝 커밋의 강조가 사라지는 동안 화면을 갱신한다. at은 해당 선택 시각이다.
type fadeTick struct{ at time.Time }

const (
	tipFade   = 700 * time.Millisecond
	fadeFrame = 33 * time.Millisecond // 짧은 배경 전환은 초당 30회로도 부드럽고 그리기 횟수를 절반으로 줄인다.
)

const logBatch = 5000

// readMore 는 남은 이력을 한 묶음 더 읽는다.
func readMore(lr *git.LogReader) tea.Cmd {
	return func() tea.Msg {
		cs, done, err := lr.Next(logBatch)
		return logMsg{lr: lr, cs: cs, done: done, err: err}
	}
}

func (m *Model) applyLog(msg logMsg) tea.Cmd {
	if msg.lr != m.logr {
		return nil // 갱신 전에 시작한 읽기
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

// reachOf 는 읽은 이력에서 h로부터 도달 가능한 커밋을 반환한다. 자식부터 읽으므로 읽은 범위 안에서는 정확하다.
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

// refHash 는 origin/<name> 또는 <name>의 해시를 반환한다.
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

// ownFrom 은 브랜치 고유 커밋의 경계 해시를 반환한다. 없으면 빈 문자열이다.
func (m *Model) ownFrom(b *git.Branch) string {
	if r := m.d.Rels[b.Name]; r.Kind == git.KindAhead {
		return m.refHash(r.Against)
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

// graphHeads 는 main, develop, release 다음에 쌓인 깊이순으로 줄기를 배정한다.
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

// ensureLayout 은 이력이 바뀔 때만 배치를 다시 계산한다.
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

// prepGraph 는 이미지 전송과 화면 그리기에 같은 값을 쓰도록 배치와 스크롤을 확정한다.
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

// chips 는 현재 브랜치와 루트를 우선해 로컬 이름표를 나열한 뒤 원격 이름표를 붙인다.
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
		chip := m.branchChip(b, h)
		add(chip, b.Name)
	}
	for _, b := range m.d.Snap.All() {
		if b.Origin == h && (b.Tip != h || b.OriginOnly) { // 같은 커밋의 로컬 이름표에 이미 origin이 표시됐다.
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

// tipBg 는 선택 직후 밝다가 tipFade 동안 옅어지는 끝 커밋 행의 배경색이다.
func (m *Model) tipBg() string {
	p := min(max(float64(m.now().Sub(m.flashAt))/float64(tipFade), 0), 1)
	q := 1 - p
	return mix(cKey, cBg, .72-.5*(1-q*q*q))
}

func (m *Model) graphH() int { return max(m.p.Graph.H-2, 0) }

// follow 는 커서가 창을 벗어나면 한 줄 여백을 두고 따라간다. 세 줄 미만이면 여백을 생략한다.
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

// centerOnTip 은 선택한 끝 커밋을 가운데 놓는다. 원격이 위로 벗어나면 로컬이 보이는 범위에서 스크롤을 되돌린다.
func (m *Model) centerOnTip() {
	tip, _ := m.selRef()
	var orig string // 로컬 브랜치만 별도 원격 끝 커밋이 있다.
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

// gMove 는 커서를 옮기고 이름표나 미커밋 행의 브랜치를 선택한다.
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
	if m.tagView { // 태그 보기에서는 이 커밋의 태그만 선택한다.
		if ts := m.tagsAt(h); len(ts) > 0 {
			m.choose(tagID(ts[0].Name))
		}
	} else if c != nil && c.WIP != "" {
		m.choose(c.WIP)
	} else if pick := m.branchAtTip(h); pick != nil {
		m.choose(pick.Name)
	}
	m.srcBranch = false // 변경 내용 창은 이 커밋의 변경을 표시한다.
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
	case "right", "enter": // 커서가 가리키는 커밋의 파일 트리로 들어간다.
		return m.toList(FocusDTree), true
	case "c", "super+c", "meta+c", "ctrl+c", "ctrl+shift+c":
		return m.copyCommitID(), true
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
	tip, oc, isOwn := m.graphSelection()
	marks := m.oriMarks()
	body := make([]string, 0, h)
	for i := m.gTop; i < m.gTop+h && i < len(m.d.Log); i++ {
		c := &m.d.Log[i]
		y := r.Y + 1 + (i - m.gTop)
		stem, gw := m.graphStem(i, sw, img)
		own := isOwn(c)
		mark, bg := " ", ""
		on := c.Hash == m.gCursor && m.focus != FocusTree
		switch {
		case on && m.focus == FocusGraph:
			mark, bg = fg(cKey).r("▌"), "#2B3550"
		case on:
			mark, bg = fg(cMut).r("▌"), "#232A3B"
		case c.Hash == tip:
			bg = m.tipBg()
		case own:
			mark, bg = fg(oc).r("▎"), mix(oc, cBg, .13)
		}
		right := m.commitDetails(c, w, marks[c.Hash], tip, on)
		hash := c.Hash
		m.hit(Rect{r.X + 1, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusGraph; m.gTo(hash); return nil })
		lead := 1 + gw + 1                    // 커서 표시와 줄기, 여백 한 칸
		mid := m.chips(c.Hash, y, r.X+1+lead) // 행보다 나중에 등록한 이름표가 먼저 클릭된다.
		mid = commitSubject(c, tip, mid, own)
		avail := w - lead - ansi.StringWidth(right)
		if on && m.focus == FocusGraph {
			m.anchor = &spot{r.X + 1 + lead + min(ansi.StringWidth(mid), max(avail, 0)), y}
		}
		line := mark + stem + " " + fit(mid, max(avail, 0)) + right
		line = fit(line, w)
		if bg != "" {
			line = paint(line, bg)
		}
		body = append(body, line)
	}
	return m.graphBox(r, h, body)
}

const (
	markOut byte = 1 << iota // 로컬에만 있어 푸시할 커밋
	markIn                   // 원격에만 있어 받을 커밋
)

// oriMarks 는 커밋별로 푸시하거나 받을 브랜치를 기록한다. 원격이 없으면 표시하지 않고 이력이나 상태가 바뀔 때만 다시 계산한다.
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

// diverge 는 a와 z 중 한쪽에서만 도달할 수 있는 커밋을 각각 반환한다. 두 끝 중 하나라도 읽지 않았으면 결과가 없다.
// 자식부터 부모로 도달 정보를 넘겨 한 번만 순회하고 한쪽에서만 도달할 커밋이 없으면 멈춘다.
func (m *Model) diverge(a, z string) (onlyA, onlyZ []string) {
	ia, iz := m.rowOf(a), m.rowOf(z)
	if ia < 0 || iz < 0 || ia == iz {
		return nil, nil
	}
	return m.divergeRows(ia, iz)
}

func (m *Model) divergeRows(ia, iz int) (onlyA, onlyZ []string) {
	from := map[int]byte{ia: 1, iz: 2} // a에서만 도달하면 1, z에서만 도달하면 2, 양쪽이면 3
	pend := 2                          // 한쪽에서만 도달 가능한 미방문 커밋 수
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

func (m *Model) branchChip(b *git.Branch, h string) string {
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
	if at {
		s = s.bold().under()
	}
	chip := s.r(text)
	if b.Origin == h { // 원격이 같은 커밋이면 이름 뒤에 origin을 붙인다.
		chip += fg(mix(c, cMut, .55)).r(" origin")
	} else if s := m.noRemote(b); s != "" {
		chip += " " + s
	}

	return chip
}

func (m *Model) branchAtTip(h string) *git.Branch {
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

	return pick
}

func (m *Model) graphStem(i, sw int, img bool) (string, int) {
	var g strings.Builder
	gw := sw
	if img {
		// 새 이미지를 그리는 동안에는 이전 이미지를 그 이미지의 행 번호로 표시해 겹치는 행을 맞춘다.
		on, n := m.stemOn(), 0
		if row := i - on.key.top; row >= 0 && row < on.key.rows {
			n = min(sw, on.key.cols)
			g.WriteString(stemCells(on.id, row, n))
		}
		g.WriteString(strings.Repeat(" ", sw-n))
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

	return g.String(), gw
}

func (m *Model) commitDetails(c *git.Commit, w int, k byte, tip string, on bool) string {
	right := ""
	if c.WIP == "" {
		// 해시 앞 한 칸에 푸시할 커밋은 ↑, 받을 커밋은 ↓를 표시한다. 해시도 같은 색을 쓴다.
		mk, hs := " ", fg(cMut)
		switch {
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

	return right
}

func commitSubject(c *git.Commit, tip, mid string, own bool) string {
	ms := fg(cFg)
	switch {
	case c.WIP != "":
		ms = fg(cKey)
	case c.Hash == tip:
		ms = fg("#FFFFFF").bold()
	case len(c.Parents) > 1:
		ms = fg(cMut)
	case own:
		ms = fg("#F5F6FA").bold()
	}
	if mid != "" {
		mid += " "
	}
	mid += ms.r(c.Subject)

	return mid
}

func (m *Model) graphSelection() (string, string, func(*git.Commit) bool) {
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

	isOwn := func(c *git.Commit) bool {
		if c.WIP != "" {
			return b != nil && c.WIP == b.Name
		}
		return own != nil && own[c.Hash] && !base[c.Hash]
	}

	return tip, oc, isOwn
}

func (m *Model) graphBox(r Rect, h int, body []string) []string {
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
