package ui

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// sent 는 Update가 터미널로 직접 보낸 줄기 이미지를 반환한다.
func sent(m *Model, msg tea.Msg) []string {
	var out []string
	_, cmd := m.Update(msg)
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch v := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, v...)
		case tea.RawMsg:
			if s := fmt.Sprint(v.Msg); strings.HasPrefix(s, "\x1b_G") {
				out = append(out, s)
			}
		case stemDone: // 백그라운드에서 그린 이미지를 받아 보낸다.
			_, next := m.Update(v)
			queue = append(queue, next)
		}
	}
	return out
}

func TestImageStemsFollowScrollAndResize(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 20)
	m.imgAsk = true
	if got := sent(m, tea.WindowSizeMsg{Width: 160, Height: 20}); len(got) != 0 || strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("image stems used before the terminal answered")
	}
	// 이미지를 지원한다는 응답을 받으면 활성화하고 첫 이미지를 보낸다.
	first := sent(m, uv.KittyGraphicsEvent{Options: kitty.Options{ID: stemProbe}, Payload: []byte("OK")})
	want := fmt.Sprintf("c=%d,r=%d", m.stemW(), m.graphH())
	if len(first) != 1 || !strings.Contains(first[0], "i=77") || !strings.Contains(first[0], "U=1") || !strings.Contains(first[0], want) {
		t.Fatalf("first image: %d sent, want %s in %.80q", len(first), want, strings.Join(first, ""))
	}
	view := m.View().Content
	if n := strings.Count(view, string(kitty.Placeholder)); n != m.stemW()*m.graphH() {
		t.Fatalf("placeholder cells %d, want %d×%d", n, m.stemW(), m.graphH())
	}
	for i, l := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(l); w != 160 {
			t.Fatalf("line %d width %d", i, w)
		}
	}
	// 변경이 없으면 다시 보내지 않는다.
	if got := sent(m, tea.WindowSizeMsg{Width: 160, Height: 20}); len(got) != 0 {
		t.Fatalf("resent an unchanged image")
	}
	// 스크롤하면 새 위치의 줄기를 보낸다.
	g := m.p.Graph
	if got := sent(m, tea.MouseWheelMsg{X: g.X + 5, Y: g.Y + 3, Button: tea.MouseWheelDown}); len(got) != 1 {
		t.Fatalf("scroll: %d images", len(got))
	}
	// 이전 위치로 돌아가면 남아 있는 이미지의 ID를 재사용한다.
	if got := sent(m, tea.MouseWheelMsg{X: g.X + 5, Y: g.Y + 3, Button: tea.MouseWheelUp}); len(got) != 0 {
		t.Fatalf("scroll back: %d images resent", len(got))
	}
	if !strings.Contains(m.View().Content, "\x1b[38;5;77m") || len(m.stems) != 2 {
		t.Fatalf("scroll back: placeholders don't point at image 77 (%d cached)", len(m.stems))
	}
	checkResizedStems(t, m)
}

// TestStemsDrawInBackground 에서는 Update가 새 줄기 이미지를 그리지 않고 백그라운드에 맡기며, 그동안 이전 이미지를 행을 맞춰 표시한다.
func TestStemsDrawInBackground(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 14)
	m.img = true
	sent(m, tea.WindowSizeMsg{Width: 160, Height: 14})
	old := m.stemOn()
	m.gTop = 1
	_, cmd := m.Update(tea.WindowSizeMsg{Width: 160, Height: 14})
	if m.stemOn() != old || !m.stemDrawing {
		t.Fatal("drew the new image inside Update")
	}
	view := m.View().Content
	if !strings.Contains(view, string([]rune{kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(0)})) ||
		strings.Contains(view, string([]rune{kitty.Placeholder, kitty.Diacritic(0)})) {
		t.Fatal("the old image isn't shifted to line up with the scrolled rows")
	}
	pump(m, cmd())
	if m.stemDrawing || m.stemOn().key.top != 1 {
		t.Fatalf("new image not shown: drawing %v, top %d", m.stemDrawing, m.stemOn().key.top)
	}
}

// TestStemsStayImagesUnderDialog 에서는 대화상자가 열려도 줄기를 흐린 이미지로 유지하고 닫으면 원래 이미지를 다시 쓴다.
func TestStemsStayImagesUnderDialog(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 20)
	m.img = true
	sent(m, tea.WindowSizeMsg{Width: 160, Height: 20})
	bright := m.stemOn().id
	m.confirm("Delete", []string{"body"}, "Delete", func(*Model) tea.Cmd { return nil })
	if got := sent(m, tea.WindowSizeMsg{Width: 160, Height: 20}); len(got) != 1 || !m.stemOn().key.dim {
		t.Fatalf("dialog: %d images sent, dim %v", len(got), m.stemOn().key.dim)
	}
	view := m.View().Content
	if !strings.Contains(view, fmt.Sprintf("\x1b[38;5;%dm%c", m.stemOn().id, kitty.Placeholder)) {
		t.Fatal("placeholders behind the dialog lost the dimmed image ID")
	}
	for i, l := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(l); w != 160 {
			t.Fatalf("line %d width %d", i, w)
		}
	}
	if got := sent(m, key("esc")); len(got) != 0 || m.mod != nil || m.stemOn().id != bright {
		t.Fatalf("closed: %d images resent, image %d, want %d", len(got), m.stemOn().id, bright)
	}
}

// TestStemCacheReusesIDs 에서는 stemCache를 넘으면 가장 오래전에 표시한 ID를 재사용해 이미지 수를 제한한다.
func TestStemCacheReusesIDs(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 14)
	m.img = true
	sent(m, tea.WindowSizeMsg{Width: 160, Height: 14})
	ids := map[int]bool{}
	for top := 0; top <= stemCache && top+m.graphH() <= len(m.d.Log); top++ {
		m.gTop = top
		for _, s := range sent(m, tea.WindowSizeMsg{Width: 160, Height: 14}) {
			var id int
			_, value, ok := strings.Cut(s, "i=")
			if !ok {
				t.Fatalf("missing image ID in %q", s)
			}
			if _, err := fmt.Sscanf(value, "%d", &id); err != nil {
				t.Fatalf("invalid image ID in %q: %v", s, err)
			}
			ids[id] = true
		}
	}
	for id := range ids {
		if id < stemID || id >= stemID+stemCache {
			t.Fatalf("stem image ID %d outside %d…%d", id, stemID, stemID+stemCache-1)
		}
	}
	if len(m.stems) > stemCache {
		t.Fatalf("%d images cached", len(m.stems))
	}
}

//nolint:paralleltest // t.Setenv로 터미널 환경 변수를 바꾼다.
func TestStemEnv(t *testing.T) {
	for _, c := range []struct {
		env       map[string]string
		try, sure bool
	}{
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, true, false},
		{map[string]string{"TERM_PROGRAM": "iTerm.app", "TMUX": "/tmp/tmux"}, false, false},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, false, false},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal", "BUSYGIT_STEMS": "image"}, true, true},
		{map[string]string{"TERM": "xterm-kitty", "BUSYGIT_STEMS": "box"}, false, false},
	} {
		for _, k := range []string{"TERM_PROGRAM", "TERM", "TMUX", "KITTY_WINDOW_ID", "BUSYGIT_STEMS"} {
			t.Setenv(k, c.env[k])
		}
		if try, sure := stemEnv(); try != c.try || sure != c.sure {
			t.Errorf("%v: got %v %v", c.env, try, sure)
		}
	}
}

// TestPetDrawsStemsUnderIt 에서는 펫이 가린 칸의 줄기 자리 문자를 비우고 펫 이미지 안에서 줄기를 배경으로 그린다.
func TestPetDrawsStemsUnderIt(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 24) // 그래프 마지막 행까지 커밋이 보이도록 낮게 설정한다.
	m.imgAsk = true
	sent(m, tea.WindowSizeMsg{Width: 160, Height: 24})
	sent(m, uv.KittyGraphicsEvent{Options: kitty.Options{ID: stemProbe}, Payload: []byte("OK")})
	m.pet.prefs.Enabled, m.pet.prefs.Paused, m.pet.prefs.Kind = true, true, "cat"
	m.pet.pane, m.pet.offset = FocusGraph, 0
	lines := strings.Split(m.View().Content, "\n")
	r := m.petBounds()
	tile := m.pet.art.tile(m.roamingFrame(r))
	u := m.stemsUnder(spot{r.X, r.Y}, tile)
	if u.W == 0 {
		t.Fatalf("pet at %+v is not over the stems", r)
	}
	for y := u.Y; y < u.Y+u.H; y++ {
		if w := ansi.StringWidth(lines[y]); w != 160 {
			t.Fatalf("row %d width %d", y, w)
		}
		if cells := ansi.Cut(lines[y], u.X, u.X+u.W); strings.ContainsRune(cells, kitty.Placeholder) {
			t.Fatalf("stem under the pet on row %d: %q", y, cells)
		}
	}
	if strings.Count(strings.Join(lines, "\n"), string(kitty.Placeholder)) != m.stemW()*m.graphH()-u.W*u.H {
		t.Fatal("cleared stems outside the pet")
	}
	mix := m.mixStems(tile, spot{r.X, r.Y})
	if mix == tile || mix.img.Bounds() != tile.img.Bounds() || bytes.Equal(mix.img.Pix, tile.img.Pix) { // 펫은 줄기 위에 그려지므로 차이는 줄기에서만 생긴다.
		t.Fatal("no image with the stems behind the pet")
	}
	if m.mixStems(tile, spot{r.X, r.Y}) != mix {
		t.Fatal("remade the same image")
	}
	m.petLag, m.pet.art.mix = 5, nil
	if bytes.Equal(m.mixStems(tile, spot{r.X, r.Y}).img.Pix, mix.img.Pix) {
		t.Fatal("stems not moved right for a terminal that draws the pet left of its cells")
	}
}

func TestPetLagForOldITerm(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		program, version string
		lag              float64
	}{
		{"iTerm.app", "3.7.9", 5}, {"iTerm.app", "3.5.14", 5}, {"iTerm.app", "3.7.10", 0}, {"iTerm.app", "3.8.0", 0},
		{"iTerm.app", "3.7.20261209-nightly", 0}, {"iTerm.app", "", 0}, {"ghostty", "1.3.2", 0},
	} {
		if got := petLagEnv(c.program, c.version); got != c.lag {
			t.Errorf("%s %s: lag %v, want %v", c.program, c.version, got, c.lag)
		}
	}
}

func checkResizedStems(t *testing.T, m *Model) {
	t.Helper()
	// 창 크기가 바뀌면 새 높이로 다시 보낸다.
	got := sent(m, tea.WindowSizeMsg{Width: 120, Height: 16})
	if want := fmt.Sprintf("c=%d,r=%d", m.stemW(), m.graphH()); len(got) != 1 || !strings.Contains(got[0], want) || m.graphH() != 12 {
		t.Fatalf("resize: %d sent, want %s (graph %d rows)", len(got), want, m.graphH())
	}
	// 글꼴 크기가 바뀌어도 다시 보낸다.
	if got := sent(m, uv.CellSizeEvent{Width: 10, Height: 22}); len(got) != 1 {
		t.Fatalf("cell size: %d images", len(got))
	}
}
