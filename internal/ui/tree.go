package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// TreeRow 는 브랜치 창의 한 행이다. 생성 예정 자리와 원격 전용 그룹 제목은 B가 nil이고, 태그 보기에서는 각 행에 T를 사용한다.
type TreeRow struct {
	B       *git.Branch
	T       *git.Tag
	Pending string // Git에서 브랜치를 만들기 전에는 선택할 수 없다.
	Ghost   bool
	Group   bool
}

// originGroup 은 원격 전용 그룹 제목의 선택 값이다. 공백이 있어 브랜치명과 겹치지 않는다.
const originGroup = "origin only"

// id 는 선택 시 m.sel에 저장할 값이다. 생성 예정 자리는 빈 문자열이다.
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

// treeRows 는 로컬과 원격 전용 그룹을 각각 git.Ordered 순으로 나열한다. 생성 창을 열면 기준 바로 아래에 새 자리를 넣는다.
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

// branchRows 는 브랜치 보기의 행을 반환한다. 태그 보기에서도 이 목록을 기준으로 크기를 정한다.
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
	if !m.hasOrigin() && (m.activity.row != originGroup || !m.activity.running) {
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

// treeMove 는 생성 예정 자리를 건너뛰며 선택을 d만큼 옮긴다. 이동하면 true를 반환한다.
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

// choose 는 브랜치나 태그를 선택하고 해당 보기와 행으로 이동한다. 선택한 브랜치의 미커밋 변경도 반영한다.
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
	case "up": // 첫 행에서 위로 가면 폴더 창으로 이동한다.
		if !m.treeMove(-1) && m.p.WD.H > 0 {
			m.focus = FocusWD
		}
	case "down":
		m.treeMove(1)
	case "left":
	case "right":
		return m.toGraph(), true
	case "enter": // 변경이 있으면 현재 브랜치는 파일 창, 다른 작업 트리는 변경 내용 창의 트리로 이동한다. 없으면 그래프로 가며 원격 그룹 제목에서는 접힘을 전환한다.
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

// abText 는 오른쪽 열에 기준과 앞섬·뒤처짐을 각각 8칸으로 표시한다. 병합된 경우 PR이나 커밋을 표시하고 루트는 비운다. bare이면 기준명을 생략한다.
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

// tag 는 이름 뒤의 꼬리표다. must이면 이름을 줄여서라도 표시한다. 원격의 짧은 표기를 먼저 확보하고 이름이 다 들어가면 긴 표기로 확장한다.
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
	if m.fetching { // 가져오는 중에는 원격 위치가 바뀌므로 비교를 숨긴다.
		return t
	}
	// 원격과 같으면 비우고 다르면 ↑로 푸시할 수를, ↓로 받을 수를 표시한다.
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

// noRemote 는 원격 없음(∅)과 원격 삭제(✗)의 긴 표기와 짧은 표기를 반환한다. 그 외에는 빈 문자열이다.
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

// nameText 는 이름을 칠하고 검색 중에는 일치 부분에 밑줄을 긋는다.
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

// treeFit 은 테두리까지 포함해 모든 브랜치가 잘리지 않는 너비로 왼쪽 열의 기본값을 정한다.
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

// dirtyW 는 앞 공백을 포함한 변경 파일 수 열의 너비다. 변경 파일이 전혀 없으면 0으로 열을 생략한다.
func (m *Model) dirtyW() int {
	w := 0
	for _, b := range m.d.Snap.Branches {
		if n := dirty(b); n > 0 {
			w = max(w, len(fmt.Sprint(n))+2)
		}
	}
	return w
}

// treeLine 은 브랜치 한 행을 w칸에 그린다. 좁으면 이름 앞쪽을 줄이고 오른쪽 열과 그 앞의 변경 파일 수 정렬을 유지한다.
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
	use, used := fitBranchTags(m.tags(b), nw, avail)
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

// renderTree 는 테두리를 포함해 브랜치 창 전체를 그린다.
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
	m.followTree(rows, listH)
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
		m.anchorAt(FocusTree, id == m.sel, r.X+min(4+ansi.StringWidth(name), w), y) // 표시, 점 또는 ◆, 공백, 이름 순서
		m.hit(Rect{r.X + 1, y, w, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.choose(id); return nil })
	}
	foot := m.treeFooter(w, rows, body, sline)
	title, ox, ow := m.viewTitle()
	head := 4 // 왼쪽 위 테두리와 창 번호
	if m.focus == FocusTree {
		head += 2 // "● "
	}
	m.hit(Rect{r.X + head + ox, r.Y, ow, 1}, func(m *Model) tea.Cmd { m.focus = FocusTree; m.switchView(); return nil })
	return boxp(r, 2, title, fg(cKey).bold().r("/")+fg(cMut).r(" search"), foot, m.focus == FocusTree, body)
}

// count 는 수에 따라 영문 명사의 단수와 복수를 구분한다.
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

// oriArrows 는 그래프 해시 앞과 같은 기호와 색으로 푸시할 수와 받을 수를 표시한다.
func oriArrows(o git.OriRel) (up, dn string) {
	return fg(cAhead).bold().r(fmt.Sprintf("↑%d", o.Ahead)), fg(cBehind).bold().r(fmt.Sprintf("↓%d", o.Behind))
}

func fitBranchTags(tags []tag, nw, avail int) ([]string, int) {
	used := 0
	use := make([]string, len(tags)) // 꼬리표별 표기로 빈 문자열이면 숨긴다.
	fits := func(n, keep int) bool { return used+n <= avail-keep }
	minimum := min(nw, 10)
	take := func(i int, s string) { use[i], used = s, used+ansi.StringWidth(s)+1 }
	// 짧은 원격 표시, 상태 표시, 이름이 다 들어갈 때 긴 원격 표시, 나머지 순으로 공간을 배정한다.
	for i, t := range tags {
		if t.short != "" && fits(ansi.StringWidth(t.short)+1, minimum) {
			take(i, t.short)
		}
	}
	for i, t := range tags {
		if t.short == "" && t.must && fits(ansi.StringWidth(t.s)+1, minimum) {
			take(i, t.s)
		}
	}
	for i, t := range tags {
		if d := ansi.StringWidth(t.s) - ansi.StringWidth(t.short); use[i] != "" && use[i] != t.s && fits(d, nw) {
			use[i], used = t.s, used+d
		}
	}
	for i, t := range tags {
		if !t.must && fits(ansi.StringWidth(t.s)+1, nw) {
			take(i, t.s)
		}
	}

	return use, used
}

func (m *Model) followTree(rows []TreeRow, listH int) {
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
}

func (m *Model) treeFooter(w int, rows []TreeRow, body, sline []string) string {
	foot := fg(cAhead).r("↑") + fg(cMut).r(" to push  ") + fg(cBehind).r("↓") + fg(cMut).r(" to pull · same as in Commits")
	if m.tagView {
		foot = fg(cKey).r("◆") + fg(cMut).r(" tag · newest first · ") + fg(cKey).bold().r("[ ]") + fg(cMut).r(" branches")
		if len(rows) == 0 && len(body) > len(sline) {
			body[len(sline)] = fg(cMut).r(" No tags yet")
		}
	}
	if _, symbol, text := m.branchStatus(); text != "" {
		// 좁은 창에서도 긴 참조의 끝을 보이게 한다.
		verb, detail, _ := strings.Cut(text, " ")
		room := max(1, w-3-ansi.StringWidth(verb)-3)
		if n := ansi.StringWidth(detail); n > room {
			detail = ansi.TruncateLeft(detail, n-room+1, "…")
		}
		foot = symbol + " " + fg(cFg).r(verb+" "+detail)
	}

	return foot
}
