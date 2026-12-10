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

// sent is the stem images Update emitted to be written straight to the terminal.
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
	// turns on when the terminal answers that it accepts images, and sends the first image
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
	// does not resend if nothing changed
	if got := sent(m, tea.WindowSizeMsg{Width: 160, Height: 20}); len(got) != 0 {
		t.Fatalf("resent an unchanged image")
	}
	// scrolling resends the stems at that position
	g := m.p.Graph
	if got := sent(m, tea.MouseWheelMsg{X: g.X + 5, Y: g.Y + 3, Button: tea.MouseWheelDown}); len(got) != 1 {
		t.Fatalf("scroll: %d images", len(got))
	}
	// scrolling back shows the image the terminal still holds, under its own ID, without resending
	if got := sent(m, tea.MouseWheelMsg{X: g.X + 5, Y: g.Y + 3, Button: tea.MouseWheelUp}); len(got) != 0 {
		t.Fatalf("scroll back: %d images resent", len(got))
	}
	if !strings.Contains(m.View().Content, "\x1b[38;5;77m") || len(m.stems) != 2 {
		t.Fatalf("scroll back: placeholders don't point at image 77 (%d cached)", len(m.stems))
	}
	// a window resize resends at the new height
	got := sent(m, tea.WindowSizeMsg{Width: 120, Height: 16})
	if want := fmt.Sprintf("c=%d,r=%d", m.stemW(), m.graphH()); len(got) != 1 || !strings.Contains(got[0], want) || m.graphH() != 12 {
		t.Fatalf("resize: %d sent, want %s (graph %d rows)", len(got), want, m.graphH())
	}
	// a font size change also resends
	if got := sent(m, uv.CellSizeEvent{Width: 10, Height: 22}); len(got) != 1 {
		t.Fatalf("cell size: %d images", len(got))
	}
	// while a dialog is open the screen is dimmed, so draw with box characters
	sent(m, key("?"))
	if strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("placeholders under a dimmed screen")
	}
	sent(m, key("esc"))
	if !strings.ContainsRune(m.View().Content, kitty.Placeholder) {
		t.Fatal("placeholders not back after closing the dialog")
	}
}

// Past stemCache positions the least recently shown image gives up its ID, so the terminal never holds more than stemCache stem images.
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
			fmt.Sscanf(s[strings.Index(s, "i=")+2:], "%d", &id)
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

// Over the graph the pet's cells hold no stem placeholders, so no terminal can draw the stems over the pet; its own image draws the stems behind it.
func TestPetDrawsStemsUnderIt(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 24) // short enough for commits down to the graph's last row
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
	if mix == tile || mix.img.Bounds() != tile.img.Bounds() || bytes.Equal(mix.img.Pix, tile.img.Pix) { // the pet is drawn over the stems, so any change is a stem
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
