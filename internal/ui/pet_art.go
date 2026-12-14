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
	opaque      bool // 위아래 절반을 포함해 칸 전체를 덮음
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
	slots                          [petSlots]*petTile // 오래된 자세가 캐시에서 빠지면 터미널 이미지 ID를 재사용한다.
	next                           int
	uploaded                       [petSlots + 2]bool // mixStems가 교대로 사용하는 두 ID도 포함한다.
	mix                            *petTile           // 마지막으로 합성한 타일과 그 입력
	mixKey                         petMix
	stems                          *image.NRGBA // 합성할 때 잘라 쓰는 줄기 이미지
	stemsKey                       stemsAt
	cell                           image.Point
	placed                         petPlacement
	writing                        bool // Bubble Tea에 전송 대기 중인 그래픽 패킷은 하나만 허용한다.
}

// fitCells 는 비율을 유지하는 iTerm에서도 프레임과 클릭 좌표가 맞도록 타일의 비율을 칸에 맞춘다.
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

// fitFrame 은 요청한 프레임만 복사해 캐시가 다음 PNG로 넘어간 뒤에도 이전 이미지 전체를 붙들지 않게 한다.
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

// petTile 은 한 칸보다 작은 변위로 움직인다. 인접한 창을 덮지 않도록 투명한 행이나 열을 더 둔다.
type petTile struct {
	key           petFrameKey
	slot          int
	img           *image.NRGBA
	columns, rows int
	spans         []petSpan
	sent          bool
}

type petFrameConfig struct {
	kind     int
	left     bool
	position petPosition
	graphics bool
}

func (c petFrameConfig) key(pose, frame int) petFrameKey {
	row := pose * 2
	if c.left {
		row++
	}
	r := c.position
	return petFrameKey{kind: c.kind, row: row, frame: frame, height: r.H, dx: r.dx, dy: r.dy, graphics: c.graphics}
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

// petPlacement 는 배회 중인 펫의 이미지를 글자 위에 놓는다. 미리보기는 별도 영역에 자리 문자를 쓴다.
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
			// 소문자 i는 배치만 지우고 캐시의 PNG는 유지한다.
			fmt.Fprintf(&b, "\x1b_Ga=d,d=i,i=%d,p=1,q=2\x1b\\", firstPetImageID+old.slot)
		}
		if at != nil {
			// 이미지를 놓은 뒤 커서를 복원한다. C=1은 커서 이동과 마지막 행 스크롤을 막는다.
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

// petPixel 은 반 칸의 보이는 픽셀만 평균을 내어 투명 영역은 클릭할 수 있게 한다.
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
	// 이미지에는 가는 윤곽선까지 실제 픽셀을 쓴다. 텍스트의 반 칸 블록에만 덮임 기준이 필요하다.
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

// drawPetOverText 는 텍스트 터미널에서 글자를 차지하는 모든 열이 완전히 불투명할 때만 기존 글자를 덮는다.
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
