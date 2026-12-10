package ui

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/draw"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

//go:embed petart/cat/pet.json petart/cat/*.png
var petArt embed.FS

const petSubsteps = 4

type petFrameKey struct {
	kind, row, frame, height int
	dx, dy                   int
	graphics                 bool
}

type petSpan struct {
	x, y, width int
	text        string
	opaque      bool // the entire cell footprint is covered, including both halves
}

const petSlots = 128

type petRenderer struct {
	packs                          petCatalog
	issues                         []string
	rejected                       map[int]string
	sheetKind, sheetRow, sheetPart int
	source                         image.Image
	mirror                         bool
	frames                         map[petFrameKey]*petTile
	slots                          [petSlots]*petTile // reuse terminal image IDs as old poses leave the cache
	next                           int
	uploaded                       [petSlots + 2]bool // and the two IDs after them, which mixStems takes turns on
	mix                            *petTile           // the last tile mixStems made, and what it was made from
	mixKey                         petMix
	stems                          *image.NRGBA // the stems mixStems crops from
	stemsKey                       stemsAt
	cell                           image.Point
	placed                         petPlacement
	writing                        bool // only one graphics packet may be waiting in Bubble Tea
}

// iTerm fits the entire image into the virtual placement while preserving its aspect
// ratio. Give every tile the aspect of its terminal cells so the first and last
// animation frames line up with the same grid that we use for transparency and hits.
func (a *petRenderer) fitCells(w, h int) {
	cell := image.Pt(w, h)
	if w <= 0 || h <= 0 || a.cell == cell {
		return
	}
	a.cell = cell
	a.clearFrames()
}

func (a *petRenderer) clearFrames() {
	a.source = nil
	clear(a.frames)
	clear(a.slots[:])
	a.mix, a.stems = nil, nil
}

// Fit just the requested frame. Cached tiles own their pixels, so they never
// pin the decoded strips of a long animation after it advances to the next PNG.
func (a *petRenderer) fitFrame(src image.Image, frame int, flip bool) *image.NRGBA {
	size := src.Bounds().Dy()
	tw, th := size, size
	if c := a.cell; c.X > 0 && c.Y > 0 {
		aspect := 2 * float64(c.X) / float64(c.Y)
		tw = max(size, round(float64(size)*min(aspect, 4)))
		th = max(size, round(float64(size)*min(1/aspect, 4)))
	}
	img := image.NewNRGBA(image.Rect(0, 0, tw, th))
	x := (tw - size) / 2
	at := image.Pt(x, th-size)
	draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))}, src, src.Bounds().Min.Add(image.Pt(frame*size, 0)), draw.Src)
	if flip {
		for y := th - size; y < th; y++ {
			for i := 0; i < size/2; i++ {
				l, r := x+i, x+size-1-i
				lc, rc := img.NRGBAAt(l, y), img.NRGBAAt(r, y)
				img.SetNRGBA(l, y, rc)
				img.SetNRGBA(r, y, lc)
			}
		}
	}
	return img
}

func (a *petRenderer) frameImage(k petFrameKey) (*image.NRGBA, error) {
	pack := a.packs[k.kind]
	clip := pack.clips[k.row/2]
	part := clip.partAt(k.frame)
	if a.source == nil || a.sheetKind != k.kind || a.sheetRow != k.row || a.sheetPart != part {
		src, flip, err := pack.strip(k.row, part)
		if err != nil {
			return nil, err
		}
		a.source, a.mirror = src, flip
		a.sheetKind, a.sheetRow, a.sheetPart = k.kind, k.row, part
	}
	return a.fitFrame(a.source, k.frame-clip.parts[part].start, a.mirror), nil
}

// Tile offsets are fractions of a cell. A transparent extra row or column lets
// the picture travel within the terminal grid without covering an adjacent pane.
type petTile struct {
	key           petFrameKey
	slot          int
	img           *image.NRGBA
	columns, rows int
	spans         []petSpan
	sent          bool
}

func petKey(kind, pose, frame int, left bool, r petPosition, graphics bool) petFrameKey {
	row := pose * 2
	if left {
		row++
	}
	return petFrameKey{kind: kind, row: row, frame: frame, height: r.H, dx: r.dx, dy: r.dy, graphics: graphics}
}

func (a *petRenderer) tile(k petFrameKey) *petTile {
	if _, invalid := a.rejected[k.kind]; invalid {
		k.kind, k.row = 0, k.row%2
		k.frame %= a.packs[0].clips[0].frames
	}
	if t := a.frames[k]; t != nil {
		return t
	}
	im, err := a.frameImage(k)
	if err != nil {
		if k.kind == 0 {
			panic("invalid built-in cat: " + err.Error())
		}
		if a.rejected == nil {
			a.rejected = make(map[int]string)
		}
		a.rejected[k.kind] = err.Error()
		return a.tile(k)
	}
	tw, th := im.Bounds().Dx(), im.Bounds().Dy()
	w, h := k.height*2, k.height
	t := &petTile{key: k, slot: a.next, columns: w, rows: h, img: im}
	if k.dx != 0 || k.dy != 0 {
		if k.dx != 0 {
			t.columns++
		}
		if k.dy != 0 {
			t.rows++
		}
		canvas := image.NewNRGBA(image.Rect(0, 0, round(float64(tw*t.columns)/float64(w)), round(float64(th*t.rows)/float64(h))))
		at := image.Pt(round(float64(k.dx*tw)/float64(w*petSubsteps)), round(float64(k.dy*th)/float64(h*petSubsteps)))
		draw.Draw(canvas, image.Rect(0, 0, tw, th).Add(at), im, im.Bounds().Min, draw.Src)
		t.img = canvas
	}
	t.spans = t.cells()
	if a.frames == nil {
		a.frames = make(map[petFrameKey]*petTile)
	}
	if old := a.slots[t.slot]; old != nil {
		delete(a.frames, old.key)
	}
	a.slots[t.slot], a.frames[k] = t, t
	a.next = (a.next + 1) % len(a.slots)
	return t
}

const firstPetImageID = 100

// The preview uses placeholders inside its dedicated empty area. A roaming pet
// gets a real RGBA placement over the text plane, so alpha never replaces glyphs.
type petPlacement struct {
	tile *petTile
	at   spot
}

type petGraphicsPacket string

func (a *petRenderer) syncImage(tile *petTile, at *spot) tea.Cmd {
	if a.writing {
		return nil
	}
	var next petPlacement
	if at != nil {
		next = petPlacement{tile, *at}
	}
	var b bytes.Buffer
	if tile != nil && !tile.sent {
		if err := kitty.EncodeGraphics(&b, tile.img, &kitty.Options{
			Action: kitty.TransmitAndPut, Transmission: kitty.Direct, Format: kitty.PNG, ID: firstPetImageID + tile.slot,
			VirtualPlacement: true, Columns: tile.columns, Rows: tile.rows, Quiet: 2, Chunk: true,
		}); err != nil {
			return nil
		}
		tile.sent, a.uploaded[tile.slot] = true, true
	}
	if a.placed != next {
		if old := a.placed.tile; old != nil {
			// Lowercase i removes only this placement and keeps the cached PNG.
			fmt.Fprintf(&b, "\x1b_Ga=d,d=i,i=%d,p=1,q=2\x1b\\", firstPetImageID+old.slot)
		}
		if at != nil {
			// Restore Bubble Tea's cursor after positioning the picture. C=1
			// prevents the placement from moving it or scrolling the last row.
			fmt.Fprintf(&b, "\x1b7\x1b[%d;%dH\x1b_Ga=p,i=%d,p=1,c=%d,r=%d,z=1,C=1,q=2\x1b\\\x1b8",
				at.y+1, at.x+1, firstPetImageID+tile.slot, tile.columns, tile.rows)
		}
		a.placed = next
	}
	if b.Len() == 0 {
		return nil
	}
	a.writing = true
	return tea.Raw(petGraphicsPacket(b.String()))
}

func (a *petRenderer) drop() string {
	var b strings.Builder
	for slot, sent := range a.uploaded {
		if sent {
			fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", firstPetImageID+slot)
		}
	}
	return b.String()
}

func (t *petTile) cells() []petSpan {
	im := t.img
	bounds := im.Bounds()
	var spans []petSpan
	for y := 0; y < t.rows; y++ {
		var text strings.Builder
		start := 0
		var opaque bool
		flush := func(x int) {
			if text.Len() > 0 {
				spans = append(spans, petSpan{x: start, y: y, width: x - start, text: text.String(), opaque: opaque})
				text.Reset()
			}
		}
		for x := 0; x < t.columns; x++ {
			x0 := bounds.Min.X + x*bounds.Dx()/t.columns
			x1 := bounds.Min.X + (x+1)*bounds.Dx()/t.columns
			y0 := bounds.Min.Y + y*bounds.Dy()/t.rows
			ym := bounds.Min.Y + (2*y+1)*bounds.Dy()/(2*t.rows)
			y1 := bounds.Min.Y + (y+1)*bounds.Dy()/t.rows
			top, solidTop := petPixel(im, x0, y0, x1, ym, t.key.graphics)
			bottom, solidBottom := petPixel(im, x0, ym, x1, y1, t.key.graphics)
			if top == "" && bottom == "" {
				flush(x)
				continue
			}
			solid := solidTop && solidBottom
			if !t.key.graphics && opaque != solid {
				flush(x)
			}
			if text.Len() == 0 {
				start, opaque = x, solid
			}
			switch {
			case t.key.graphics:
				fmt.Fprintf(&text, "\x1b[38;5;%dm%c%c%c", firstPetImageID+t.slot, kitty.Placeholder, kitty.Diacritic(y), kitty.Diacritic(x))
			case top == "":
				text.WriteString(fg(bottom).r("▄"))
			case bottom == "":
				text.WriteString(fg(top).r("▀"))
			default:
				text.WriteString(fg(top).on(bottom).r("▀"))
			}
		}
		flush(t.columns)
	}
	return spans
}

// Average the visible pixels of a half-cell, leaving transparent areas of the pane clickable.
func petPixel(im *image.NRGBA, x0, y0, x1, y1 int, graphics bool) (string, bool) {
	var r, g, b, alpha int
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := im.NRGBAAt(x, y)
			a := int(c.A)
			r += int(c.R) * a
			g += int(c.G) * a
			b += int(c.B) * a
			alpha += a
		}
	}
	// The image renderer supplies the actual pixels, including thin outlines.
	// Only the text fallback needs a coverage threshold for its solid half-blocks.
	if alpha == 0 || (!graphics && alpha < 25*(x1-x0)*(y1-y0)) {
		return "", false
	}
	return fmt.Sprintf("#%02x%02x%02x", r/alpha, g/alpha, b/alpha), alpha == 255*(x1-x0)*(y1-y0)
}

func drawPetSpans(screen []string, r Rect, spans []petSpan) []string {
	for _, s := range spans {
		y := r.Y + s.y
		if y >= 0 && y < len(screen) {
			screen[y] = overlay(screen[y:y+1], []string{s.text}, r.X+s.x, 0)[0]
		}
	}
	return screen
}

// Text-only terminals cannot composite two glyphs in one cell. Paint over a
// non-space grapheme only if all of its columns are fully opaque pet pixels.
func drawPetOverText(screen []string, r Rect, spans []petSpan) []string {
	for _, s := range spans {
		y := r.Y + s.y
		if y < 0 || y >= len(screen) {
			continue
		}
		line := screen[y]
		start, end := r.X+s.x, r.X+s.x+s.width
		plain := ansi.Strip(line)
		from := -1
		flush := func(to int) {
			if from >= 0 {
				ink := ansi.Cut(s.text, from-start, to-start)
				line = overlay([]string{line}, []string{ink}, from, 0)[0]
				from = -1
			}
		}
		x := 0
		for len(plain) > 0 && x < end {
			glyph, w := ansi.FirstGraphemeCluster(plain, ansi.GraphemeWidth)
			plain = plain[len(glyph):]
			if x >= start && x+w <= end && (glyph == " " || s.opaque) {
				if from < 0 {
					from = x
				}
			} else {
				flush(x)
			}
			x += w
		}
		flush(min(end, x))
		screen[y] = line
	}
	return screen
}
