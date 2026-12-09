// Package ui implements the Bubble Tea screens.
package ui

import (
	"math"

	"github.com/yebali/busygit/internal/state"
)

const (
	MinLeft     = 20
	MinRight    = 40
	MinRows     = 3 + 2 // 3 content rows + border
	NarrowBelow = 80
	TooSmallW   = 40
	TooSmallH   = 12
	WDRows      = 3  // Folder pane (border included)
	WDFrom      = 14 // if the pane area is shorter than this many rows, drop the Folder pane so at least one row of the list pane content stays visible
)

type Rect struct{ X, Y, W, H int }

// Hint is the input for choosing default sizes: the number of branch rows, the width at which branch rows are fully visible, and whether there are changed files to show.
type Hint struct {
	TreeRows, TreeFit int
	HasFiles          bool
}

// Panes is the pane layout. The lists (working folder, branches, changed files) go in the left column and the contents (commit graph, diff) in the right column.
// With no files to show there is no diff pane (DH 0) and the commit graph uses the full height. Narrower than 80 cells, the panes are stacked vertically.
type Panes struct {
	TooSmall, Narrow                            bool
	Status, Keys, WD, Tree, Files, Graph, DiffB Rect // panes include their border
	Cols, Rows, LRows, LW, TH, DH               int  // left column width, height below the Folder pane, Branches pane height, diff pane height
}

// clamp fits v into [lo,hi]. If hi<lo it uses lo, reduced to avail if lo exceeds avail.
func clamp(lo, hi, v, avail int) int {
	if hi < lo {
		return max(0, min(lo, avail))
	}
	return min(max(v, lo), hi)
}

func round(f float64) int { return int(math.Round(f)) }

func Compute(w, h int, s state.Sizes, hint Hint) Panes {
	w, h = max(w, 0), max(h, 0)
	p := Panes{TooSmall: w < TooSmallW || h < TooSmallH, Narrow: w < NarrowBelow, Cols: w, Rows: max(h-2, 0)}
	p.Status = Rect{0, 0, w, min(h, 1)}
	p.Keys = Rect{0, max(h-1, 0), w, min(max(h-1, 0), 1)}
	y := min(h, 1)
	wd := 0
	if p.Rows >= WDFrom {
		wd = WDRows
	}
	p.LRows = p.Rows - wd
	if p.Narrow {
		p.WD = Rect{0, y, w, wd}
		y += wd
		third := p.LRows / 3
		p.LW, p.TH = w, third
		p.Tree = Rect{0, y, w, third}
		p.Graph = Rect{0, y + third, w, third}
		p.Files = Rect{0, y + 2*third, w, p.LRows - 2*third}
		if hint.HasFiles {
			fw := clamp(16, w-22, max(26, round(0.4*float64(w))), w)
			p.Files.W, p.DH = fw, p.Files.H
			p.DiffB = Rect{fw, p.Files.Y, w - fw, p.Files.H}
		}
		return p
	}
	cols, rows := float64(p.Cols), float64(p.Rows)
	if s.Left > 0 {
		p.LW = clamp(MinLeft, p.Cols-MinRight, round(s.Left*cols), p.Cols)
	} else {
		p.LW = clamp(24, round(0.4*cols), hint.TreeFit, p.Cols)
	}
	if lrows := float64(p.LRows); s.Tree > 0 {
		p.TH = clamp(MinRows, p.LRows-MinRows, round(s.Tree*lrows), p.LRows)
	} else {
		p.TH = clamp(MinRows, round(0.5*lrows), hint.TreeRows+2, p.LRows)
	}
	if hint.HasFiles {
		if s.Diff > 0 {
			p.DH = clamp(MinRows, p.Rows-MinRows, round(s.Diff*rows), p.Rows)
		} else {
			p.DH = clamp(4, p.Rows-MinRows, round(0.45*rows), p.Rows)
		}
		if p.DH = min(p.DH, max(p.Rows-3, 0)); p.DH < 4 {
			p.DH = 0
		}
	}
	rw := p.Cols - p.LW
	p.WD = Rect{0, y, p.LW, wd}
	p.Tree = Rect{0, y + wd, p.LW, p.TH}
	p.Files = Rect{0, y + wd + p.TH, p.LW, p.LRows - p.TH}
	p.Graph = Rect{p.LW, y, rw, p.Rows - p.DH}
	if p.DH > 0 {
		p.DiffB = Rect{p.LW, y + p.Rows - p.DH, rw, p.DH}
	}
	return p
}

// splitDiff splits the inside of the Diff pane r into its file tree and, past a one-cell rule, the diff. The tree takes about a third, 16 to 44 cells, never more than half.
func splitDiff(r Rect) (tree, diff Rect) {
	w, h := max(r.W-2, 0), max(r.H-2, 0)
	tw := min(max(w*3/10, 16), 44, w/2)
	return Rect{r.X + 1, r.Y + 1, tw, h}, Rect{r.X + 2 + tw, r.Y + 1, max(w-tw-1, 0), h}
}

type SizeKind int

const (
	SizeLeft SizeKind = iota // left column width
	SizeTree                 // Branches pane height (the files pane is below)
	SizeDiff                 // diff pane height (the commit graph is above)
)

var limits = [...]struct{ small, big string }{
	SizeLeft: {"The left column can't be narrower than 20", "The right column can't be narrower than 40"},
	SizeTree: {"Branches can't be shorter than 3 lines", "Changed files can't be shorter than 3 lines"},
	SizeDiff: {"Diff can't be shorter than 3 lines", "Commits can't be shorter than 3 lines"},
}

const (
	whyNarrow = "Panes are stacked on a narrow screen, so they don't resize"
	whyNoDiff = "No diff pane right now · pick a branch or commit with changed files"
)

// Resize returns the sizes after moving boundary k to v (cells/rows). If a limit is hit, it also returns the reason.
func Resize(p Panes, s state.Sizes, k SizeKind, v int) (state.Sizes, string) {
	if p.Narrow {
		return s, whyNarrow
	}
	if k == SizeDiff && p.DH == 0 {
		return s, whyNoDiff
	}
	lo, hi, total := MinRows, p.Rows-MinRows, p.Rows
	switch k {
	case SizeLeft:
		lo, hi, total = MinLeft, p.Cols-MinRight, p.Cols
	case SizeTree:
		hi, total = p.LRows-MinRows, p.LRows
	}
	why := ""
	switch {
	case hi < lo:
		return s, limits[k].big
	case v < lo:
		v, why = lo, limits[k].small
	case v > hi:
		v, why = hi, limits[k].big
	}
	r := float64(v) / float64(total)
	switch k {
	case SizeLeft:
		s.Left = r
	case SizeTree:
		s.Tree = r
	default:
		s.Diff = r
	}
	return s, why
}

// SplitAt reports whether (x,y) is on a draggable boundary.
func (p Panes) SplitAt(x, y int) (SizeKind, bool) {
	if p.Narrow || p.TooSmall {
		return 0, false
	}
	top, tb := p.Graph.Y, p.Tree.Y+p.TH
	switch {
	case y >= top && y < top+p.Rows && (x == p.LW-1 || x == p.LW):
		return SizeLeft, true
	case x >= 0 && x < p.LW-1 && (y == tb-1 || y == tb):
		return SizeTree, true
	case p.DH > 0 && x > p.LW && x < p.Cols && (y == p.DiffB.Y-1 || y == p.DiffB.Y):
		return SizeDiff, true
	}
	return 0, false
}
