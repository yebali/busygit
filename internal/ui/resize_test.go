package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/state"
)

// TestResizeKeysDoNothing 에서는 창 크기는 경계 드래그로만 바뀐다. 중괄호는 탭 이동, 대괄호는 태그 전환에 쓴다.
func TestResizeKeysDoNothing(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m)
	p := m.p
	for _, f := range []string{"", "right"} { // 브랜치 창과 커밋 창에서 확인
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
	ty := m.p.Tree.Y + m.p.TH // 브랜치 창과 미커밋 창 사이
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
	th, ty := m.p.TH, m.p.Tree.Y+m.p.TH // 브랜치 창과 미커밋 창 사이 경계도 드래그할 수 있다.
	drive(t, m,
		tea.MouseClickMsg{X: 10, Y: ty, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: 10, Y: ty + 4, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 10, Y: ty + 4, Button: tea.MouseLeft})
	if m.p.TH != th+4 {
		t.Fatalf("TH %d→%d", th, m.p.TH)
	}
}

// TestBorderShowsNoSizeLabel 에서는 경계에 포인터를 올리거나 끌면 크기 표시 없이 색만 바뀐다.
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
