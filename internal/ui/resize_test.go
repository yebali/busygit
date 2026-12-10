package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/state"
)

// Pane sizes change only by dragging a border. [ ] { } do not change pane size ({ } move tabs, [ ] switch to tags).
func TestResizeKeysDoNothing(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m)
	p := m.p
	for _, f := range []string{"", "right"} { // in the Branches pane and the Commits pane
		if f != "" {
			drive(t, m, key(f))
		}
		drive(t, m, key("["), key("]"), key("{"), key("}"))
		if m.p.LW != p.LW || m.p.TH != p.TH || m.p.DH != p.DH {
			t.Fatalf("keys resized: %+v → %+v", p, m.p)
		}
	}
}

func TestResizeLimitShowsReason(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m)
	lw := m.p.LW
	out := drive(t, m,
		tea.MouseClickMsg{X: lw, Y: 10, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 3, Y: 10, Button: tea.MouseLeft})
	if !strings.Contains(out, "The left column can't be narrower than 20") || m.p.LW != MinLeft {
		t.Fatalf("LW=%d", m.p.LW)
	}
	drive(t, m, tea.MouseReleaseMsg{X: 3, Y: 10, Button: tea.MouseLeft})
	ty := m.p.Tree.Y + m.p.TH // between the Branches pane and the Uncommitted pane
	out = drive(t, m,
		tea.MouseClickMsg{X: 10, Y: ty, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 10, Y: 0, Button: tea.MouseLeft})
	if !strings.Contains(out, "Branches can't be shorter than 3 lines") || m.p.TH != MinRows {
		t.Fatalf("TH=%d", m.p.TH)
	}
}

func stateModel(t *testing.T) (*Model, string) {
	m := fakeWith(fakeData(), 160, 50)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	return m, m.statePath
}

func TestResetSizes(t *testing.T) {
	t.Parallel()
	m, sp := stateModel(t)
	lw := m.p.LW
	drive(t, m,
		tea.MouseClickMsg{X: lw, Y: 10, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: lw + 4, Y: 10, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: lw + 4, Y: 10, Button: tea.MouseLeft})
	if state.Load(sp).Left == 0 {
		t.Fatal("not saved after drag")
	}
	out := drive(t, m, key("="))
	if state.Load(sp) != (state.Sizes{}) || !strings.Contains(out, "Pane sizes reset") {
		t.Fatalf("state %+v", state.Load(sp))
	}
	if m.p.LW != lw {
		t.Fatalf("LW %d", m.p.LW)
	}
}

func TestDragSplitter(t *testing.T) {
	t.Parallel()
	m, sp := stateModel(t)
	lw := m.p.LW
	drive(t, m,
		tea.MouseClickMsg{X: lw, Y: 10, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: lw + 5, Y: 10, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: lw + 10, Y: 10, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: lw + 10, Y: 10, Button: tea.MouseLeft})
	if m.p.LW != lw+10 {
		t.Fatalf("LW %d→%d", lw, m.p.LW)
	}
	if got := state.Load(sp).Left; got != float64(lw+10)/160 {
		t.Fatalf("saved %v", got)
	}
	th, ty := m.p.TH, m.p.Tree.Y+m.p.TH // the border between the Branches pane and the Uncommitted pane can also be dragged
	drive(t, m,
		tea.MouseClickMsg{X: 10, Y: ty, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 10, Y: ty + 4, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 10, Y: ty + 4, Button: tea.MouseLeft})
	if m.p.TH != th+4 {
		t.Fatalf("TH %d→%d", th, m.p.TH)
	}
}

// Hovering or dragging a border shows no size-number hint. Only the border color changes.
func TestBorderShowsNoSizeLabel(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m)
	ty, th := m.p.Tree.Y+m.p.TH, m.p.TH
	for _, msg := range []tea.Msg{
		tea.MouseMotionMsg{X: 100, Y: m.p.DiffB.Y},
		tea.MouseMotionMsg{X: m.p.LW, Y: 10},
		tea.MouseMotionMsg{X: 10, Y: ty},
		tea.MouseClickMsg{X: 10, Y: ty, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 10, Y: ty + 2, Button: tea.MouseLeft},
	} {
		if out := drive(t, m, msg); strings.Contains(out, " lines · ") || strings.Contains(out, " cols · ") || strings.Contains(out, "= reset") {
			t.Fatalf("%T showed a size label:\n%s", msg, out)
		}
	}
	if m.p.TH != th+2 {
		t.Fatalf("drag should still resize: TH %d→%d", th, m.p.TH)
	}
}
