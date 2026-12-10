package ui

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/yebali/busygit/internal/graph"
)

// Stem image: the stem cells hold the kitty placeholder character (U+10EEEE), and the image to show there is sent separately.
// The placeholder is an ordinary character, so it does not interfere with Bubble Tea's cell drawing, and resending an image with the same ID replaces it in place.
const (
	stemID    = 77 // image ID, written as the placeholder's foreground color (256-color)
	stemProbe = 31 // ID for asking whether the terminal accepts images
	// ask it to try receiving a 1×1 image (a=q), and also ask for the cell size (in pixels)
	stemAsk = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\" + askCell
	askCell = "\x1b[16t"
	// stemCache is how many stem images the terminal keeps (IDs stemID… below the pet's), so going back to a recent scroll position, as moving between branches does, resends nothing
	stemCache = 16
)

// stemImg is a stem image the terminal holds under id.
type stemImg struct {
	key stemKey
	id  int
}

// stemDrop deletes every stem image the terminal may hold.
func stemDrop() string {
	var b strings.Builder
	for id := stemID; id < stemID+stemCache; id++ {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	return b.String()
}

// stemOn is the stem image on screen: the last one shown.
func (m *Model) stemOn() stemImg {
	if n := len(m.stems); n > 0 {
		return m.stems[n-1]
	}
	return stemImg{id: stemID}
}

// stemEnv guesses from environment variables whether the terminal should try drawing stems as images (only terminals that also support placeholders).
// If sure, it turns on without asking. BUSYGIT_STEMS=image|box can force the choice.
func stemEnv() (try, sure bool) {
	switch os.Getenv("BUSYGIT_STEMS") {
	case "image":
		return true, true
	case "box":
		return false, false
	}
	if os.Getenv("TMUX") != "" {
		return false, false
	}
	tp, term := os.Getenv("TERM_PROGRAM"), os.Getenv("TERM")
	return tp == "iTerm.app" || tp == "ghostty" || term == "xterm-kitty" || term == "xterm-ghostty" || os.Getenv("KITTY_WINDOW_ID") != "", false
}

// petLagEnv is how far left of its cells the terminal draws a picture placed in cells, where its placeholder pictures sit in theirs.
// iTerm2 up to 3.7.9 leaves out the window's side margin there: 5 points unless changed in Settings > Appearance > Panes.
func petLagEnv(program, version string) float64 {
	var v [3]int
	fmt.Sscanf(version, "%d.%d.%d", &v[0], &v[1], &v[2])
	if program != "iTerm.app" || v[0] == 0 || slices.Compare(v[:], []int{3, 7, 9}) > 0 {
		return 0
	}
	return 5 // shortcut: assumes the default side margin; read com.googlecode.iterm2 TerminalMargin if someone changes it
}

// stemKey identifies the image that was sent. If any part changes, it is redrawn and resent.
type stemKey struct {
	lay                     *graph.Layout
	top, rows, cols, cw, ch int
}

// stemsOn reports whether stems are currently drawn as images. While a dialog is open the screen is dimmed by stripping colors, so stems are drawn with box characters.
func (m *Model) stemsOn() bool { return m.img && m.mod == nil && !m.p.TooSmall }

// stemW is the stem cell width: fitted to the widest of the visible rows.
func (m *Model) stemW() int {
	w := 1
	for i := m.gTop; i < min(m.gTop+m.graphH(), len(m.lay.RowW)); i++ {
		w = max(w, m.lay.RowW[i])
	}
	return min(w, max(m.p.Graph.W-4, 0)) // two borders, the cursor mark, and one cell of gap before the text
}

// stemRect is the cells the stems are drawn in: after the Commits pane's border and cursor mark, on the rows that hold commits.
func (m *Model) stemRect() Rect {
	g := m.p.Graph
	return Rect{g.X + 2, g.Y + 1, m.stemW(), min(m.graphH(), len(m.d.Log)-m.gTop)}
}

// stemCells is the placeholder text that points at line row of the image, cols cells wide.
func stemCells(id, row, cols int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[38;5;%dm", id)
	for c := 0; c < cols; c++ {
		b.WriteString(string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(c)}))
	}
	b.WriteString(reset)
	return b.String()
}

// syncStems shows the visible stems when they changed (scroll, window/pane size, history): with the image the terminal already holds for them, else drawn and sent.
func (m *Model) syncStems() tea.Cmd {
	if !m.stemsOn() {
		return nil
	}
	m.prepGraph()
	k := stemKey{m.lay, m.gTop, m.graphH(), m.stemW(), m.cellW, m.cellH}
	if k == m.stemOn().key || k.rows <= 0 || k.cols <= 0 {
		return nil
	}
	if len(m.stems) > 0 && m.stems[0].key.lay != k.lay {
		m.stems = nil // a new history: its images replace the old ones under the same IDs
	}
	if i := slices.IndexFunc(m.stems, func(s stemImg) bool { return s.key == k }); i >= 0 {
		s := m.stems[i]
		m.stems = append(slices.Delete(m.stems, i, i+1), s) // last is the one on screen
		return nil
	}
	id := stemID + len(m.stems)
	if len(m.stems) == stemCache {
		id = m.stems[0].id // the least recently shown makes way
		m.stems = slices.Delete(m.stems, 0, 1)
	}
	var b bytes.Buffer
	sc := 2 // keeps lines crisp on high-resolution screens even in terminals that report cell size in points (iTerm2). The terminal scales it down to fit the cell
	if k.cw >= 14 {
		sc = 1 // already reported in pixels
	}
	im := m.lay.Draw(k.top, k.rows, k.cols, float64(sc*k.cw), float64(sc*k.ch))
	if err := kitty.EncodeGraphics(&b, im, &kitty.Options{Action: kitty.TransmitAndPut, Transmission: kitty.Direct, Format: kitty.PNG, ID: id, VirtualPlacement: true, Columns: k.cols, Rows: k.rows, Quiet: 2, Chunk: true}); err != nil {
		return nil
	}
	m.stems = append(m.stems, stemImg{k, id})
	return tea.Raw(b.String())
}
