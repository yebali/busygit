// Package ui 는 Bubble Tea 화면을 구현한다.
package ui

import (
	"math"

	"github.com/yebali/busygit/internal/state"
)

// MinLeft 는 왼쪽 열의 최소 너비를 터미널 칸 수로 나타낸다.
const (
	MinLeft     = 20
	MinRight    = 40
	MinRows     = 3 + 2 // 내용 세 줄과 테두리
	NarrowBelow = 80
	TooSmallW   = 40
	TooSmallH   = 12
	WDRows      = 3  // 테두리를 포함한 폴더 창
	WDFrom      = 14 // 이보다 낮으면 폴더 창을 빼서 목록 내용이 한 줄 이상 보이게 한다.
)

// Rect 는 터미널에서 사각 영역의 위치와 크기를 칸 단위로 나타낸다.
type Rect struct{ X, Y, W, H int }

// Hint 는 기본 크기 계산에 필요한 브랜치 행 수와 전체 표시 너비, 변경 파일 유무를 담는다.
type Hint struct {
	TreeRows, TreeFit int
	HasFiles          bool
}

// Panes 는 왼쪽에 목록, 오른쪽에 그래프와 변경 내용을 놓는다. 파일이 없으면 그래프가 전체 높이를 쓰고 너비가 80칸 미만이면 창을 세로로 쌓는다.
type Panes struct {
	TooSmall, Narrow                            bool
	Status, Keys, WD, Tree, Files, Graph, DiffB Rect // 창 크기에 테두리 포함
	Cols, Rows, LRows, LW, TH, DH               int  // 왼쪽 열 너비, 폴더 창 아래 높이, 브랜치 창 높이, 변경 내용 창 높이
}

// clamp 는 v를 [lo,hi]에 맞춘다. hi가 lo보다 작으면 lo와 avail 중 작은 값을 0 이상으로 제한한다.
func clamp(lo, hi, v, avail int) int {
	if hi < lo {
		return max(0, min(lo, avail))
	}
	return min(max(v, lo), hi)
}

func round(f float64) int { return int(math.Round(f)) }

// Compute 는 화면 크기와 저장 비율, 표시할 내용에 맞춰 각 창의 위치와 크기를 계산한다.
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

// splitDiff 는 한 칸 구분선으로 파일 트리와 내용을 나눈다. 트리는 약 3분의 1로 16~44칸을 쓰되 절반을 넘지 않는다.
func splitDiff(r Rect) (tree, diff Rect) {
	w, h := max(r.W-2, 0), max(r.H-2, 0)
	tw := min(max(w*3/10, 16), 44, w/2)
	return Rect{r.X + 1, r.Y + 1, tw, h}, Rect{r.X + 2 + tw, r.Y + 1, max(w-tw-1, 0), h}
}

// SizeKind 는 사용자가 조절할 창의 경계를 구분한다.
type SizeKind int

// SizeLeft 는 왼쪽 열의 너비를 조절하는 경계다.
const (
	SizeLeft SizeKind = iota // 왼쪽 열 너비
	SizeTree                 // 하단 파일 창 위의 브랜치 창 높이
	SizeDiff                 // 커밋 그래프 아래의 변경 내용 창 높이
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

// Resize 는 경계 k를 v로 옮긴 크기를 반환하고 제한에 걸리면 사유도 반환한다.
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

// SplitAt 은 (x,y)가 드래그 가능한 경계인지 확인한다.
func (p Panes) SplitAt(x, y int) (SizeKind, bool) {
	if p.Narrow || p.TooSmall {
		return 0, false
	}
	atEdge := func(pos, edge int) bool { return pos == edge-1 || pos == edge }
	top, tb := p.Graph.Y, p.Tree.Y+p.TH
	switch {
	case y >= top && y < top+p.Rows && atEdge(x, p.LW):
		return SizeLeft, true
	case x >= 0 && x < p.LW-1 && atEdge(y, tb):
		return SizeTree, true
	case p.DH > 0 && x > p.LW && x < p.Cols && atEdge(y, p.DiffB.Y):
		return SizeDiff, true
	}
	return 0, false
}
