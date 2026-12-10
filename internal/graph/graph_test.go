package graph

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func glyphs(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		b.WriteString(c.Glyph())
	}
	return strings.TrimRight(b.String(), " ")
}

func render(rows []Row, heads []Head) (*Layout, []string) {
	l := Lay(rows, heads, "#6E7480")
	var out []string
	for _, r := range l.Cells {
		out = append(out, glyphs(r))
	}
	return l, out
}

func r(h string, ps ...string) Row { return Row{Hash: h, Parents: ps} }

// A diverging line bends at its own row of the parent commit and enters the dot.
func TestLayForkBendsOnParentRow(t *testing.T) {
	rows := []Row{r("F", "D1"), r("D2", "D1"), r("D1")}
	_, got := render(rows, []Head{{"D2", "#6CA8FF", "develop"}, {"F", "#FFA552", "feature"}})
	if want := []string{"●", "│ ●", "╰─●"}; !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

// A line coming in by a merge is born at the merge commit's own row and ends at the diverging commit's own row.
func TestLayMerge(t *testing.T) {
	rows := []Row{r("M", "D1", "F1"), r("F1", "D0"), r("D1", "D0"), r("D0")}
	l, got := render(rows, []Head{{"M", "#6CA8FF", "develop"}, {"F1", "#FFA552", "feature"}})
	if want := []string{"◉─╮", "│ ●", "● │", "●─╯"}; !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	if s := l.Segs[1]; !s.Born || !s.Fork || s.Slot != 1 || s.S != 0 || s.E != 3 {
		t.Fatalf("seg=%+v", s)
	}
}

func TestLayOpenParentRunsToBottom(t *testing.T) {
	rows := []Row{r("A", "B"), r("B", "X")}
	l := Lay(rows, []Head{{"A", "#6CA8FF", "develop"}}, "#6E7480")
	if s := l.Segs[0]; !s.Open || s.E != 1 {
		t.Fatalf("seg=%+v", s)
	}
}

// A line keeps its own cell: when the line to its left ends, nothing is pulled over, and a line starting at that dot inherits the cell of the line that ended.
func TestLayKeepsSlot(t *testing.T) {
	rows := []Row{r("A", "D2"), r("B", "D1"), r("D2", "D1"), r("D1")}
	l, got := render(rows, []Head{{"D2", "#6CA8FF", "develop"}, {"A", "#FFA552", "a"}, {"B", "#45D2E6", "b"}})
	if want := []int{0, 1, 0, 0}; !slices.Equal(l.DotSlot, want) {
		t.Fatalf("dot slots %v want %v", l.DotSlot, want)
	}
	if want := []string{"●", "│ ●", "● │", "●─╯"}; !slices.Equal(got, want) || l.Width != 3 {
		t.Fatalf("got %q width %d", got, l.Width)
	}
}

func TestLayWIPDot(t *testing.T) {
	rows := []Row{{Hash: "~a", Parents: []string{"A"}, WIP: true}, r("A")}
	l := Lay(rows, []Head{{"~a", "#FFA552", "a"}}, "#6E7480")
	if g := l.Cells[0][0].Glyph(); g != "◌" {
		t.Fatalf("wip glyph=%q", g)
	}
}

// The image puts a dot at the center of a cell and leaves the background empty. Rows outside the window are not drawn.
func TestDraw(t *testing.T) {
	rows := []Row{r("M", "D1", "F1"), r("F1", "D0"), r("D1", "D0"), r("D0")}
	l := Lay(rows, []Head{{"M", "#6CA8FF", "develop"}, {"F1", "#FFA552", "feature"}}, "#6E7480")
	im := l.Draw(1, 2, 3, 16, 36)
	if b := im.Bounds(); b.Dx() != 48 || b.Dy() != 72 {
		t.Fatalf("size %v", b)
	}
	if c := im.NRGBAAt(40, 18); c != hexColor("#FFA552") { // dot of the second row (F1): center of cell 1
		t.Fatalf("dot %v", c)
	}
	if c := im.NRGBAAt(8, 18); c != hexColor("#6CA8FF") { // the develop lane passes through cell 0
		t.Fatalf("lane %v", c)
	}
	if c := im.NRGBAAt(24, 18); c.A != 0 { // between lanes is transparent
		t.Fatalf("gap %v", c)
	}
}

func TestScrolledImageMatchesFullGraph(t *testing.T) {
	rows := []Row{{Hash: "~w", Parents: []string{"M"}, WIP: true}, r("M", "A", "B"), r("B", "C"), r("A", "C"), r("C")}
	l, _ := render(rows, []Head{{"~w", "#FFA552", "feature"}, {"B", "#6CA8FF", "other"}})
	const cw, ch = 8, 16
	full := l.Draw(0, len(rows), l.Width, cw, ch)
	if full.NRGBAAt(cw/2, ch/2).A != 0 || full.NRGBAAt(cw/2, ch+ch/2).A == 0 {
		t.Fatal("expected a hollow worktree dot and a filled center in the merge dot")
	}
	for top := range len(rows) {
		im := l.Draw(top, 1, l.Width, cw, ch)
		for y := range ch {
			for x := range im.Bounds().Dx() {
				if im.NRGBAAt(x, y) != full.NRGBAAt(x, y+top*ch) {
					t.Fatalf("scrolling to row %d changed pixel (%d,%d)", top, x, y)
				}
			}
		}
	}
}

// synth builds a history, in date order (most recent first), of n commits on the main lane where, every 100 commits, a 20-commit branch splits off and is merged back after 25 commits.
func synth(n int) ([]Row, []Head) {
	var chrono []Row
	var heads []Head
	main := ""
	type br struct {
		tip   string
		left  int
		merge int
	}
	var open []*br
	for t := 0; t < n; t++ {
		h := fmt.Sprintf("m%d", t)
		ps := []string{}
		if main != "" {
			ps = append(ps, main)
		}
		for _, b := range open {
			if b.merge == t {
				ps = append(ps, b.tip)
			}
		}
		chrono = append(chrono, Row{Hash: h, Parents: ps})
		main = h
		for _, b := range open {
			if b.left > 0 {
				bh := fmt.Sprintf("%s.%d", b.tip, b.left)
				chrono = append(chrono, Row{Hash: bh, Parents: []string{b.tip}})
				b.tip = bh
				b.left--
			}
		}
		if t%100 == 0 {
			open = append(open, &br{tip: h, left: 20, merge: t + 25})
		}
	}
	rows := make([]Row, len(chrono))
	for i, c := range chrono {
		rows[len(chrono)-1-i] = c
	}
	heads = append(heads, Head{main, "#6CA8FF", "develop"})
	for i, b := range open {
		heads = append(heads, Head{b.tip, "#FFA552", fmt.Sprintf("b%d", i)})
	}
	return rows, heads
}

func TestLayLargeIsFast(t *testing.T) {
	if raceOn {
		t.Skip("the race detector makes wall-clock limits measure itself; Windows CI runs this without -race")
	}
	rows, heads := synth(30000)
	start := time.Now()
	l := Lay(rows, heads, "#6E7480")
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("Lay %d rows took %v", len(rows), d)
	}
	start = time.Now()
	l.Draw(15000, 60, min(l.Width, 40), 16, 36)
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("Draw took %v", d)
	}
	if len(heads) < 300 {
		t.Fatalf("heads=%d", len(heads))
	}
}
