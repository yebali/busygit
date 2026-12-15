package ui

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// TestPetBesideScrollingGraph 는 최종 화면이 같아도 중간에 펫이 지워지는 경우를 검출한다.
func TestPetBesideScrollingGraph(t *testing.T) {
	t.Parallel()
	d := fakeData()
	for i := range d.Log {
		d.Log[i].Subject = "한글 커밋"
	}
	m := fakeWith(d, 160, 20)
	m.pet.prefs.Enabled, m.pet.prefs.Paused = true, true
	drive(t, m)
	var buf bytes.Buffer
	renderer := uv.NewTerminalRenderer(&buf, nil)
	renderer.SetFullscreen(true)
	renderer.SetScrollOptim(false) // Windows에서 Bubble Tea가 사용하는 설정
	screen := uv.NewScreenBuffer(m.w, m.h)
	paint := func() string {
		buf.Reset()
		screen.Clear()
		uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
		renderer.Render(screen.RenderBuffer)
		if err := renderer.Flush(); err != nil {
			t.Fatal(err)
		}
		return string(overprintPetRows(buf.Bytes(), m.w))
	}
	if !strings.ContainsAny(paint(), "▀▄") {
		t.Fatal("missing pet in initial frame")
	}
	r, top := m.petBounds(), m.gTop
	for _, button := range []tea.MouseButton{tea.MouseWheelDown, tea.MouseWheelUp} {
		drive(t, m, tea.MouseWheelMsg{X: m.p.Graph.X + 5, Y: r.Y + r.H/2, Button: button})
		if m.gTop == top || m.petBounds() != r || m.pet.held != nil {
			t.Fatalf("wheel %v: graph top %d → %d, pet %v → %v", button, top, m.gTop, r, m.petBounds())
		}
		top = m.gTop
		update := paint()
		if !strings.Contains(update, "한글 커밋") {
			t.Fatalf("wheel %v did not render the scrolled commits", button)
		}
		for _, row := range strings.Split(update, ansi.SetModeAutoWrap) {
			if strings.ContainsAny(row, "▀▄") && strings.Contains(row, ansi.EraseLineRight) {
				t.Errorf("wheel %v cleared the pet before repainting %q", button, ansi.Strip(row))
			}
		}
	}
}

const (
	eraseRow = ansi.EraseLineRight
	firstCol = "\x1b[G"
)

var petRowCases = []struct {
	name, input, want string
}{
	{"pet left", eraseRow + "▀ 한글", firstCol + "▀ 한글"},
	{"pet right", eraseRow + "한글 \x1b[31m▄\x1b[m", firstCol + "한글 \x1b[31m▄\x1b[m"},
	{"no pet", eraseRow + "한글  ", eraseRow + "한글  "},
	{"short", eraseRow + "한글▀", eraseRow + "한글▀"},
	{"long", eraseRow + "한글  ▀", eraseRow + "한글  ▀"},
	{"cursor move", eraseRow + "한\x1b[C글 ▀", eraseRow + "한\x1b[C글 ▀"},
	{"partial update", "한글 ▀" + eraseRow, "한글 ▀" + eraseRow},
	{"separate rows", eraseRow + "한글\r\n" + eraseRow + "한글 ▄", eraseRow + "한글\r\n" + firstCol + "한글 ▄"},
}

func TestOverprintPetRows(t *testing.T) {
	t.Parallel()
	for _, tc := range petRowCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			frame := []byte(tc.input)
			if got := string(overprintPetRows(frame, 6)); got != tc.want || string(frame) != tc.input {
				t.Errorf("overprintPetRows(%q, 6) = %q, want %q, original buffer now %q", tc.input, got, tc.want, frame)
			}
		})
	}
}

func FuzzOverprintPetRows(f *testing.F) {
	for _, tc := range petRowCases {
		f.Add(tc.input, 6)
	}
	f.Fuzz(func(t *testing.T, input string, cols int) {
		frame := []byte(input)
		got := overprintPetRows(frame, cols)
		if len(got) != len(input) || string(frame) != input {
			t.Fatal("changed input buffer or byte count")
		}
		for i, b := range got {
			if b != input[i] && (i < 2 || input[i-2:i+1] != eraseRow || string(got[i-2:i+1]) != firstCol) {
				t.Fatalf("unexpected change at %d: %q → %q", i, input, got)
			}
		}
	})
}
