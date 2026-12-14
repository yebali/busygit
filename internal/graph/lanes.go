// Package graph 는 커밋 줄기의 위치를 계산하고 선 문자와 이미지로 그린다.
package graph

import "slices"

// Row 는 그래프에 표시할 커밋과 부모 목록, 미커밋 변경 여부를 담는다.
type Row struct {
	Hash    string
	Parents []string
	WIP     bool
}

// Head 는 줄기를 차지할 끝 커밋이다. Lay에 전달한 순서대로 배정한다.
type Head struct{ Hash, Color, Branch string }

// LW 는 줄기 하나의 너비를 칸 단위로 나타낸다.
const LW = 2

// Cell 은 선 문자로 그리는 줄기 한 칸이다.
type Cell struct{ Ch, Color string }

// Glyph 는 셀의 문자를 반환하며 빈 셀이면 공백 한 칸을 반환한다.
func (c Cell) Glyph() string {
	if c.Ch == "" {
		return " "
	}
	return c.Ch
}

// Seg 는 줄기의 칸과 행 범위를 나타낸다. Born이면 S행의 점에서 나오고 Fork면 E행의 점으로 들어간다.
type Seg struct {
	Slot, S, E        int
	Color             string
	Born, Fork, Open  bool
	top               int
	forkEnd, straight bool
	open              bool
}

// Join 은 I행의 병합점과 이미 지나가는 줄기의 칸을 잇는다.
type Join struct {
	I, Slot int
	Color   string
}

// Layout 은 줄기의 칸을 고정하고 끝난 칸을 비워 둔다. 분기나 병합 행에서만 꺾고 점은 위아래로만 연결한다.
type Layout struct {
	Cells   [][]Cell // 이미지를 지원하지 않는 터미널용 행별 선 문자
	RowW    []int    // 줄기가 차지하는 행별 칸 수
	Width   int      // 가장 넓은 행의 너비
	DotSlot []int    // 행별 커밋 점 위치
	Dots    []byte   // 행별 종류는 커밋 o, 병합 m, 미커밋 변경 w
	DotC    []string // 행별 점 색상
	Segs    []Seg
	Joins   []Join
}

type line struct {
	color     string
	rows      []int
	top, last int
	fork      int // 첫 부모의 행으로 없으면 -1
	open      bool
	merges    []int // 이 줄기로 들어오는 병합 행
	seg       int
}

// arm 은 칸에서 뻗은 선이다. 종류는 줄기 3, 접하는 가로선 2, 통과하는 가로선 1이다.
type arm struct {
	color string
	kind  int8
}

const (
	up = iota
	down
	left
	right
)

var boxCh = map[[4]bool]string{
	{true, true, false, false}: "│", {false, false, true, true}: "─",
	{true, false, false, false}: "╵", {false, true, false, false}: "╷", {false, false, true, false}: "╴", {false, false, false, true}: "╶",
	{true, false, true, false}: "╯", {true, false, false, true}: "╰", {false, true, true, false}: "╮", {false, true, false, true}: "╭",
	{true, true, true, false}: "┤", {true, true, false, true}: "├", {false, true, true, true}: "┬", {true, false, true, true}: "┴",
	{true, true, true, true}: "┼",
}

var dotCh = map[byte]string{'o': "●", 'm': "◉", 'w': "◌"}

// Lay 는 최신순으로 받은 행에 heads 순서로 줄기를 배정한다. 나머지 커밋은 unnamed 색을 쓴다.
func Lay(rows []Row, heads []Head, unnamed string) *Layout {
	n := len(rows)
	lines, rowLine, at := claimLines(rows, heads, unnamed)
	joins := connectLines(rows, lines, rowLine, at)
	l := &Layout{Cells: make([][]Cell, n), RowW: make([]int, n), DotSlot: make([]int, n), Dots: make([]byte, n), DotC: make([]string, n)}
	segs, startsAt, endsAt := makeSegments(lines, n)
	l.assignSlots(segs, rowLine, startsAt, endsAt)
	arms := make(armGrid, n)
	maxSlot := l.traceSegments(arms, segs)
	// 기존 줄기에 닿는 병합선(├ ┤)
	for _, j := range joins {
		s := segs[lines[j.ln].seg]
		if s.S >= j.i || s.E < j.i {
			continue
		}
		arms.side(j.i, s.Slot*LW, l.DotSlot[j.i]*LW, s.Color)
		l.Joins = append(l.Joins, Join{j.i, s.Slot, s.Color})
	}
	for i, r := range rows {
		k := byte('o')
		if r.WIP {
			k = 'w'
		} else if len(r.Parents) > 1 {
			k = 'm'
		}
		l.Dots[i], l.DotC[i] = k, lines[rowLine[i]].color
		l.RowW[i] = maxSlot[i]*LW + 1
		l.Width = max(l.Width, l.RowW[i])
		row := make([]Cell, l.RowW[i])
		for x, c := range arms[i] {
			if x >= len(row) {
				continue
			}
			row[x] = armCell(c)
		}
		row[l.DotSlot[i]*LW] = Cell{dotCh[k], l.DotC[i]}
		l.Cells[i] = row
	}
	l.Segs = slices.DeleteFunc(segs, func(s Seg) bool { return s.Slot < 0 })
	return l
}

func claimLines(rows []Row, heads []Head, unnamed string) ([]*line, []int, map[string]int) {
	n := len(rows)
	at := make(map[string]int, n)
	rowLine := make([]int, n)
	for i, r := range rows {
		at[r.Hash] = i
		rowLine[i] = -1
	}
	var lines []*line
	claim := func(h, color string) {
		i, ok := at[h]
		if !ok || rowLine[i] >= 0 {
			return
		}
		ln := &line{color: color, fork: -1}
		for ok && rowLine[i] < 0 {
			ln.rows = append(ln.rows, i)
			rowLine[i] = len(lines)
			if len(rows[i].Parents) == 0 {
				break
			}
			i, ok = at[rows[i].Parents[0]]
		}
		lines = append(lines, ln)
	}
	for _, h := range heads {
		claim(h.Hash, h.Color)
	}
	for _, r := range rows {
		claim(r.Hash, unnamed)
	}

	return lines, rowLine, at
}

type laneJoin struct{ i, ln int }

func connectLines(rows []Row, lines []*line, rowLine []int, at map[string]int) []laneJoin {
	for _, ln := range lines {
		ln.top, ln.last = ln.rows[0], ln.rows[len(ln.rows)-1]
		if ps := rows[ln.last].Parents; len(ps) > 0 {
			if f, ok := at[ps[0]]; ok {
				ln.fork = f
			} else {
				ln.open = true
			}
		}
	}
	// 병합의 두 번째 부모가 속한 줄기에 연결한다.

	var joins []laneJoin
	for i, r := range rows {
		for _, p := range r.Parents[min(1, len(r.Parents)):] {
			if pi, ok := at[p]; ok && rowLine[pi] != rowLine[i] {
				joins = append(joins, laneJoin{i, rowLine[pi]})
				lines[rowLine[pi]].merges = append(lines[rowLine[pi]].merges, i)
			}
		}
	}

	return joins
}

func makeSegments(lines []*line, n int) ([]Seg, [][]int, [][]int) {
	segs := make([]Seg, len(lines))
	startsAt, endsAt := make([][]int, n), make([][]int, n)
	for id, ln := range lines {
		s := Seg{Slot: -1, S: ln.top, E: ln.last, Color: ln.color, top: ln.top, forkEnd: ln.fork >= 0, open: ln.open}
		for _, i := range ln.merges {
			s.S = min(s.S, i)
		}
		switch {
		case ln.fork >= 0:
			s.E = ln.fork
		case ln.open:
			s.E = n - 1
		}
		segs[id], ln.seg = s, id
		startsAt[s.S] = append(startsAt[s.S], id)
		if s.forkEnd {
			endsAt[s.E] = append(endsAt[s.E], id)
		}
	}

	return segs, startsAt, endsAt
}

// near 는 from에서 가장 가까운 허용 칸을 찾는다. 왼쪽만 비어 폭을 줄일 수 있으면 왼쪽, 그 외에는 오른쪽이 우선이다.
func near(from, width int, ok func(int) bool) int {
	for d := 1; d < 64; d++ {
		a, b := from+d, from-d
		if b >= 0 && ok(b) && (a >= width || !ok(a)) {
			return b
		}
		if ok(a) {
			return a
		}
	}
	return max(from+1, width)
}

func firstSlot(segs []Seg, ends []int, free func(int) bool) int {
	inh := -1
	for _, id := range ends {
		if s := segs[id].Slot; s >= 0 && (inh < 0 || s < segs[inh].Slot) {
			inh = id
		}
	}
	if inh >= 0 {
		segs[inh].straight = true
		return segs[inh].Slot
	}
	x := 0
	for !free(x) {
		x++
	}
	return x
}

func (l *Layout) assignSlots(segs []Seg, rowLine []int, startsAt, endsAt [][]int) {
	var owner []int // 칸별 소유 줄기이며 비어 있으면 -1
	free := func(x int) bool { return x >= len(owner) || owner[x] < 0 }
	take := func(x, id int) {
		for len(owner) <= x {
			owner = append(owner, -1)
		}
		owner[x], segs[id].Slot = id, x
	}
	for i := range rowLine {
		for x, id := range owner {
			if id >= 0 && segs[id].E < i {
				owner[x] = -1
			}
		}
		me := rowLine[i]
		if segs[me].S == i { // 끝 커밋에서 시작하는 줄기는 같은 점에서 끝나는 칸을 물려받거나 가장 왼쪽 빈 칸을 쓴다.
			take(firstSlot(segs, endsAt[i], free), me)
		}
		ds := segs[me].Slot
		l.DotSlot[i] = ds
		// 병합에서 나온 줄기는 점에 가장 가까운 빈 칸을 쓴다. 이 행에서 끝나는 줄기의 칸도 공유한다.
		for _, id := range startsAt[i] {
			if id == me {
				continue
			}
			take(near(ds, len(owner), func(x int) bool {
				if x == ds {
					return false
				}
				if free(x) {
					return true
				}
				o := segs[owner[x]]
				return o.E == i && o.forkEnd && !o.straight
			}), id)
		}
	}
}

func armCell(c *[4]arm) Cell {
	u, d, lf, rt := c[up], c[down], c[left], c[right]
	// 가로선이 세로 줄기 뒤를 지나도록 그린다.
	if u.kind > 0 && d.kind > 0 && lf.kind <= 1 && rt.kind <= 1 {
		lf, rt = arm{}, arm{}
	}
	color := ""
	for _, a := range []arm{u, d, lf, rt} { // 줄기의 색상을 우선한다.
		if a.kind > 0 && (color == "" || a.kind == 3) {
			color = a.color
			if a.kind == 3 {
				break
			}
		}
	}
	return Cell{boxCh[[4]bool{u.kind > 0, d.kind > 0, lf.kind > 0, rt.kind > 0}], color}
}

type armGrid []map[int]*[4]arm

func (arms armGrid) cell(i, x int) *[4]arm {
	if arms[i] == nil {
		arms[i] = map[int]*[4]arm{}
	}
	if arms[i][x] == nil {
		arms[i][x] = &[4]arm{}
	}
	return arms[i][x]
}
func (arms armGrid) put(i, x, dir int, a arm) {
	if c := arms.cell(i, x); c[dir].kind < a.kind {
		c[dir] = a
	}
}
func (arms armGrid) hrun(i, a, b int, color string) {
	for x := min(a, b) + 1; x < max(a, b); x++ {
		arms.put(i, x, left, arm{color, 1})
		arms.put(i, x, right, arm{color, 1})
	}
}
func (arms armGrid) side(i, x, dx int, color string) { // 줄기 칸 x와 점 칸 dx를 가로로 잇는다.
	toDot, toLane := left, right
	if dx > x {
		toDot, toLane = right, left
	}
	arms.put(i, x, toDot, arm{color, 2})
	arms.put(i, dx, toLane, arm{color, 2})
	arms.hrun(i, dx, x, color)
}

func (l *Layout) traceSegments(arms armGrid, segs []Seg) []int {
	n := len(arms)
	maxSlot := make([]int, n)
	for id := range segs {
		s := &segs[id]
		x := s.Slot * LW
		s.Born, s.Fork, s.Open = s.S < s.top, s.forkEnd && !s.straight, s.open && s.E == n-1
		for i := s.S; i <= s.E; i++ {
			maxSlot[i] = max(maxSlot[i], s.Slot)
			if i > s.S {
				arms.put(i, x, up, arm{s.Color, 3})
			}
			if i < s.E || s.Open {
				arms.put(i, x, down, arm{s.Color, 3})
			}
		}
		if s.Born {
			arms.side(s.S, x, l.DotSlot[s.S]*LW, s.Color)
		}
		if s.Fork {
			arms.side(s.E, x, l.DotSlot[s.E]*LW, s.Color)
		}
	}

	return maxSlot
}
