// Package graph computes lane positions for the commit flow and draws them as box-drawing cells and a lane image.
package graph

import "slices"

type Row struct {
	Hash    string
	Parents []string
	WIP     bool
}

// Head is a head commit that claims a line. The order passed to Lay is the order in which lines are claimed.
type Head struct{ Hash, Color, Branch string }

// LW is the width of one lane (in cells).
const LW = 2

// Cell is one lane cell drawn with box-drawing characters.
type Cell struct{ Ch, Color string }

func (c Cell) Glyph() string {
	if c.Ch == "" {
		return " "
	}
	return c.Ch
}

// Seg is the cell (Slot) and row range a lane occupies. If Born, it curves out of the dot at row S; if Fork, it curves into the dot at row E.
type Seg struct {
	Slot, S, E        int
	Color             string
	Born, Fork, Open  bool
	top               int
	forkEnd, straight bool
	open              bool
}

// Join is a link from the merge dot at row I down to a lane (Slot) that is already passing through.
type Join struct {
	I, Slot int
	Color   string
}

// Layout is the lane arrangement. A lane keeps its own cell (leaving it empty once it ends), bends occur only on the diverging or merging commit's own row, and dots are touched only from above and below.
type Layout struct {
	Cells   [][]Cell // box-drawing cells per row (for terminals that cannot use the image)
	RowW    []int    // number of cells the lanes occupy per row
	Width   int      // the widest row
	DotSlot []int    // cell of the commit dot per row
	Dots    []byte   // dot kind per row: 'o' commit, 'm' merge, 'w' uncommitted changes
	DotC    []string // dot color per row
	Segs    []Seg
	Joins   []Join
}

type line struct {
	color     string
	rows      []int
	top, last int
	fork      int // first-parent commit row (-1 if none)
	open      bool
	merges    []int // merge rows coming in on this line
	seg       int
}

// arm is one arm of a cell. kind: 3 lane, 2 horizontal touching the lane, 1 horizontal passing through.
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

// Lay decides the lane positions for rows (most recent on top). It claims lines in the order of heads; the remaining commits become lines of the unnamed color.
func Lay(rows []Row, heads []Head, unnamed string) *Layout {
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
	// the merge's second parent: touches the line that commit sits on
	type join struct{ i, ln int }
	var joins []join
	for i, r := range rows {
		for _, p := range r.Parents[min(1, len(r.Parents)):] {
			if pi, ok := at[p]; ok && rowLine[pi] != rowLine[i] {
				joins = append(joins, join{i, rowLine[pi]})
				lines[rowLine[pi]].merges = append(lines[rowLine[pi]].merges, i)
			}
		}
	}
	l := &Layout{Cells: make([][]Cell, n), RowW: make([]int, n), DotSlot: make([]int, n), Dots: make([]byte, n), DotC: make([]string, n)}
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
	var owner []int // cell → lane occupying it (-1 if empty)
	free := func(x int) bool { return x >= len(owner) || owner[x] < 0 }
	take := func(x, id int) {
		for len(owner) <= x {
			owner = append(owner, -1)
		}
		owner[x], segs[id].Slot = id, x
	}
	// near is the closest cell to from for which ok holds. If only the left is free, the left (the side that narrows the width); otherwise the right first.
	near := func(from int, ok func(int) bool) int {
		for d := 1; d < 64; d++ {
			a, b := from+d, from-d
			if b >= 0 && ok(b) && !(a < len(owner) && ok(a)) {
				return b
			}
			if ok(a) {
				return a
			}
		}
		return max(from+1, len(owner))
	}
	for i := 0; i < n; i++ {
		for x, id := range owner {
			if id >= 0 && segs[id].E < i {
				owner[x] = -1
			}
		}
		me := rowLine[i]
		if segs[me].S == i { // a line starts on this row (its tip commit): inherit the cell of a line ending at this dot, or take the leftmost free cell
			inh := -1
			for _, id := range endsAt[i] {
				if s := segs[id].Slot; s >= 0 && (inh < 0 || s < segs[inh].Slot) {
					inh = id
				}
			}
			if inh >= 0 {
				segs[inh].straight = true
				take(segs[inh].Slot, me)
			} else {
				x := 0
				for !free(x) {
					x++
				}
				take(x, me)
			}
		}
		ds := segs[me].Slot
		l.DotSlot[i] = ds
		// line born from a merge: the free cell closest to the dot. The cell of a line ending on this row is shared
		for _, id := range startsAt[i] {
			if id == me {
				continue
			}
			take(near(ds, func(x int) bool {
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
	// collecting arms
	arms := make([]map[int]*[4]arm, n)
	cell := func(i, x int) *[4]arm {
		if arms[i] == nil {
			arms[i] = map[int]*[4]arm{}
		}
		if arms[i][x] == nil {
			arms[i][x] = &[4]arm{}
		}
		return arms[i][x]
	}
	put := func(i, x, dir int, a arm) {
		if c := cell(i, x); c[dir].kind < a.kind {
			c[dir] = a
		}
	}
	hrun := func(i, a, b int, color string) {
		for x := min(a, b) + 1; x < max(a, b); x++ {
			put(i, x, left, arm{color, 1})
			put(i, x, right, arm{color, 1})
		}
	}
	side := func(i, x, dx int, color string) { // horizontally connect lane cell x and dot cell dx
		toDot, toLane := left, right
		if dx > x {
			toDot, toLane = right, left
		}
		put(i, x, toDot, arm{color, 2})
		put(i, dx, toLane, arm{color, 2})
		hrun(i, dx, x, color)
	}
	maxSlot := make([]int, n)
	for id := range segs {
		s := &segs[id]
		x := s.Slot * LW
		s.Born, s.Fork, s.Open = s.S < s.top, s.forkEnd && !s.straight, s.open && s.E == n-1
		for i := s.S; i <= s.E; i++ {
			maxSlot[i] = max(maxSlot[i], s.Slot)
			if i > s.S {
				put(i, x, up, arm{s.Color, 3})
			}
			if i < s.E || s.Open {
				put(i, x, down, arm{s.Color, 3})
			}
		}
		if s.Born {
			side(s.S, x, l.DotSlot[s.S]*LW, s.Color)
		}
		if s.Fork {
			side(s.E, x, l.DotSlot[s.E]*LW, s.Color)
		}
	}
	// merges that touch an already-passing line (├ ┤)
	for _, j := range joins {
		s := segs[lines[j.ln].seg]
		if s.S >= j.i || s.E < j.i {
			continue
		}
		side(j.i, s.Slot*LW, l.DotSlot[j.i]*LW, s.Color)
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
			u, d, lf, rt := c[up], c[down], c[left], c[right]
			// a passing horizontal line hides behind a lane going straight down (vertical in front)
			if u.kind > 0 && d.kind > 0 && lf.kind <= 1 && rt.kind <= 1 {
				lf, rt = arm{}, arm{}
			}
			color := ""
			for _, a := range []arm{u, d, lf, rt} { // color comes first from the lane's arm
				if a.kind > 0 && (color == "" || a.kind == 3) {
					color = a.color
					if a.kind == 3 {
						break
					}
				}
			}
			row[x] = Cell{boxCh[[4]bool{u.kind > 0, d.kind > 0, lf.kind > 0, rt.kind > 0}], color}
		}
		row[l.DotSlot[i]*LW] = Cell{dotCh[k], l.DotC[i]}
		l.Cells[i] = row
	}
	l.Segs = slices.DeleteFunc(segs, func(s Seg) bool { return s.Slot < 0 })
	return l
}
