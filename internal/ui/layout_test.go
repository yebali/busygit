package ui

import (
	"testing"

	"github.com/yebali/busygit/internal/state"
)

var someFiles = Hint{TreeRows: 9, TreeFit: 50, HasFiles: true}

func TestComputeDefault(t *testing.T) {
	t.Parallel()
	p := Compute(160, 50, state.Sizes{}, someFiles)
	if p.Rows != 48 || p.LRows != 45 || p.LW != 50 || p.TH != 11 || p.DH != 22 || p.Keys.Y != 49 {
		t.Fatalf("%+v", p)
	}
	// the top 3 rows of the left column are the Folder pane, while the right column starts at the top
	if p.WD != (Rect{0, 1, 50, 3}) || p.Tree != (Rect{0, 4, 50, 11}) || p.Files != (Rect{0, 15, 50, 34}) || p.Graph != (Rect{50, 1, 110, 26}) || p.DiffB != (Rect{50, 27, 110, 22}) {
		t.Fatalf("%+v", p)
	}
	// with no file to view there is no diff pane, and the commit graph uses the full height
	if q := Compute(160, 50, state.Sizes{}, Hint{TreeRows: 9, TreeFit: 50}); q.DH != 0 || q.DiffB != (Rect{}) || q.Graph.H != 48 {
		t.Fatalf("%+v", q)
	}
	// even with many branches, the Branches pane takes up to half below the Folder pane, and the left column up to 40%
	if q := Compute(160, 50, state.Sizes{}, Hint{TreeRows: 90, TreeFit: 120}); q.TH != 23 || q.LW != 64 {
		t.Fatalf("%+v", q)
	}
	// in a short window, drop the Folder pane to leave rows in the list panes
	if q := Compute(160, 15, state.Sizes{}, someFiles); q.WD.H != 0 || q.Tree.Y != 1 || q.LRows != q.Rows {
		t.Fatalf("%+v", q)
	}
	if q := Compute(70, 40, state.Sizes{}, someFiles); q.WD != (Rect{0, 1, 70, 3}) || q.Tree.Y != 4 {
		t.Fatalf("narrow %+v", q)
	}
}

func TestResizeClampsWithReason(t *testing.T) {
	t.Parallel()
	p := Compute(160, 50, state.Sizes{}, someFiles)
	s, why := Resize(p, state.Sizes{}, SizeLeft, 5)
	if s.Left != 20.0/160 || why != "The left column can't be narrower than 20" {
		t.Fatalf("s=%+v why=%q", s, why)
	}
	s, why = Resize(p, state.Sizes{}, SizeDiff, 100)
	if s.Diff != 43.0/48 || why != "Commits can't be shorter than 3 lines" {
		t.Fatalf("s=%+v why=%q", s, why)
	}
	s, why = Resize(p, state.Sizes{}, SizeTree, 20)
	if s.Tree != 20.0/45 || why != "" {
		t.Fatalf("s=%+v why=%q", s, why)
	}
	if _, why := Resize(p, state.Sizes{}, SizeTree, 42); why != "Changed files can't be shorter than 3 lines" {
		t.Fatalf("why=%q", why)
	}
	if q := Compute(160, 50, s, someFiles); q.TH != 20 || q.Files.H != 25 {
		t.Fatalf("%+v", q)
	}
	if _, why = Resize(Compute(160, 50, state.Sizes{}, Hint{}), state.Sizes{}, SizeDiff, 10); why != whyNoDiff {
		t.Fatalf("why=%q", why)
	}
}

func TestComputeAnySizeNoPanic(t *testing.T) {
	t.Parallel()
	for w := 0; w <= 200; w++ {
		for h := 0; h <= 60; h++ {
			for _, has := range []bool{false, true} {
				p := Compute(w, h, state.Sizes{Left: 0.9, Tree: 0.9, Diff: 0.9}, Hint{TreeRows: 30, TreeFit: 70, HasFiles: has})
				for _, r := range []Rect{p.Status, p.Keys, p.WD, p.Tree, p.Graph, p.Files, p.DiffB} {
					if r.W < 0 || r.H < 0 || r.X+r.W > w || r.Y+r.H > h {
						t.Fatalf("w=%d h=%d out of screen %+v", w, h, p)
					}
				}
				if p.TooSmall != (w < TooSmallW || h < TooSmallH) {
					t.Fatalf("w=%d h=%d TooSmall=%v", w, h, p.TooSmall)
				}
				if !p.TooSmall && !p.Narrow && (p.WD.H+p.Tree.H+p.Files.H != p.Rows || p.Graph.H+p.DiffB.H != p.Rows || p.Graph.H < MinRows-2) {
					t.Fatalf("w=%d h=%d columns do not fill %+v", w, h, p)
				}
			}
		}
	}
}

func TestNarrowStacks(t *testing.T) {
	t.Parallel()
	p := Compute(70, 40, state.Sizes{}, someFiles)
	if !p.Narrow || p.Tree.W != 70 || p.Graph.Y <= p.Tree.Y || p.Files.Y <= p.Graph.Y || p.DiffB.X != p.Files.W || p.Files.W+p.DiffB.W != 70 {
		t.Fatalf("%+v", p)
	}
	if _, why := Resize(p, state.Sizes{}, SizeTree, 30); why != "Panes are stacked on a narrow screen, so they don't resize" {
		t.Fatalf("why=%q", why)
	}
}

func TestSplitAt(t *testing.T) {
	t.Parallel()
	p := Compute(160, 50, state.Sizes{}, someFiles)
	cases := []struct {
		x, y int
		k    SizeKind
		ok   bool
	}{
		{p.LW, 10, SizeLeft, true},
		{p.LW - 1, 30, SizeLeft, true},
		{10, p.Tree.Y + p.TH - 1, SizeTree, true},
		{10, p.Tree.Y + p.TH, SizeTree, true},
		{10, p.WD.Y + 2, 0, false}, // the bottom border of the Folder pane is not draggable
		{100, p.DiffB.Y, SizeDiff, true},
		{100, p.DiffB.Y - 1, SizeDiff, true},
		{20, 5, 0, false},
		{100, 10, 0, false},
	}
	for _, c := range cases {
		k, ok := p.SplitAt(c.x, c.y)
		if ok != c.ok || (ok && k != c.k) {
			t.Errorf("(%d,%d) got %v %v want %v %v", c.x, c.y, k, ok, c.k, c.ok)
		}
	}
}
