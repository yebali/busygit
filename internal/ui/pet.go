package ui

import (
	"image"
	"image/draw"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/state"
)

var petStops = [...]Focus{FocusTree, FocusFiles, FocusDiff, FocusGraph}

const (
	petInterval  = time.Second / 30
	petStayMin   = 20 * time.Second // walking time in a pane before flying to the next, drawn anew for each pane
	petStayMax   = 45 * time.Second
	petRunTime   = 2000 * time.Millisecond
	petWalkSpeed = 0.5 / 0.085 // terminal columns per second
	petGravity   = 72.0        // terminal rows per second squared
)

type petTick struct{}

// A timer tick changes only the pet. Every other model update invalidates these pane rows and click targets.
type petBackground struct {
	rows []string
	hits []hitArea
}

type petState struct {
	background *petBackground
	prefs      state.Pet
	pane       Focus
	offset     float64 // fraction of the horizontal space the pet can walk through
	left       bool
	phase      time.Duration
	stay       time.Duration // walking time left in this pane before flying on; 0 draws a new one
	last       time.Time
	run        *petCrossing
	fall       *petFall
	landing    *petPlayback
	held       *spot // pointer position during a drag
	action     *petAction
	wait       time.Duration // until the next roaming action; 0 before it is drawn
	pending    bool
	art        petRenderer
}

type petCrossing struct {
	from    petPosition
	to      Focus
	offset  float64
	elapsed time.Duration
}

type petFall struct {
	fromTop int // release row relative to the inside of the pane
	elapsed time.Duration
}

func (p *petState) moving() bool {
	return !p.prefs.Paused || p.held != nil || p.run != nil || p.fall != nil || p.landing != nil
}

func (f *petFall) height(pane Rect) float64 {
	return float64(max(0, pane.H-2-petHeight(pane)-f.fromTop))
}

func (f *petFall) fallen() float64 {
	t := f.elapsed.Seconds()
	return petGravity * t * t / 2
}

func (m *Model) petPane(f Focus) Rect {
	switch f {
	case FocusTree:
		return m.p.Tree
	case FocusGraph:
		return m.p.Graph
	case FocusFiles:
		return m.p.Files
	case FocusDiff:
		return m.p.DiffB
	}
	return Rect{}
}

func petHeight(r Rect) int {
	return max(0, min(6, r.H-2, (r.W-2)/2))
}

type petPosition struct {
	Rect
	dx, dy int // quarters of a terminal cell beyond the top-left corner
}

func placePet(x, y float64, h int) petPosition {
	qx, qy := round(x*petSubsteps), round(y*petSubsteps)
	return petPosition{Rect: Rect{qx / petSubsteps, qy / petSubsteps, 2 * h, h}, dx: qx % petSubsteps, dy: qy % petSubsteps}
}

func (m *Model) petGround(f Focus, offset float64) petPosition {
	r := m.petPane(f)
	h := petHeight(r)
	return placePet(float64(r.X+1)+offset*float64(r.W-2-2*h), float64(r.Y+r.H-1-h), h)
}

func (m *Model) petDropTarget(at spot) (Focus, float64, bool) {
	for _, f := range petStops {
		pane := m.petPane(f)
		h := petHeight(pane)
		if h > 0 && in(pane, at.x, at.y) {
			space := max(1, pane.W-2-2*h)
			offset := float64(at.x-pane.X-1-h) / float64(space)
			return f, max(0, min(1, offset)), true
		}
	}
	return 0, 0, false
}

func (m *Model) petBounds() petPosition {
	p := &m.pet
	r := m.petGround(p.pane, p.offset)
	if p.held != nil {
		if f, offset, ok := m.petDropTarget(*p.held); ok {
			r = m.petGround(f, offset)
			r.Y = min(r.Y, max(m.petPane(f).Y+1, p.held.y))
			return r
		}
		x := max(0, min(m.w-r.W, p.held.x-r.W/2))
		y := max(1, min(m.h-1-r.H, p.held.y))
		return placePet(float64(x), float64(y), r.H)
	}
	if fall := p.fall; fall != nil {
		above := max(0, fall.height(m.petPane(p.pane))-fall.fallen())
		return placePet(float64(r.X)+float64(r.dx)/petSubsteps, float64(r.Y)-above, r.H)
	}
	if run := p.run; run != nil {
		t := float64(run.elapsed) / float64(petRunTime)
		ease := t * t * (3 - 2*t)
		end := m.petGround(run.to, run.offset)
		lerp := func(a, b float64) float64 { return a + (b-a)*ease }
		center := func(r petPosition) float64 { return float64(r.X+r.W/2) + float64(r.dx)/petSubsteps }
		h := round(lerp(float64(run.from.H), float64(end.H)))
		x := lerp(center(run.from), center(end)) - float64(h)
		floor := lerp(float64(run.from.Y+run.from.H), float64(end.Y+end.H))
		y := floor - float64(h) - 3*math.Sin(math.Pi*t)
		return placePet(max(0, min(float64(m.w-2*h), x)), max(1, min(float64(m.h-1-h), y)), h)
	}
	return r
}

func (m *Model) roamingFrame(r petPosition) petFrameKey {
	p := &m.pet
	kind := p.art.packs.index(p.prefs.Kind)
	pack := p.art.packs[kind]
	pose, phase := 0, p.phase
	switch {
	case p.held != nil || p.run != nil:
		pose = pack.clipIndex("fly")
	case p.fall != nil:
		pose = pack.clipIndex("run")
	case p.landing != nil:
		return petKey(kind, pack.clipIndex("land"), p.landing.frame, p.left, r, m.img)
	case p.action != nil:
		return petKey(kind, p.action.rule.clip, p.action.frame, p.left, r, m.img)
	}
	clip := pack.clips[pose]
	frame := clip.frame(phase)
	if fall := p.fall; fall != nil {
		progress := min(1, fall.fallen()/max(1, fall.height(m.petPane(p.pane))))
		frame = min(clip.frames-1, round((.6-.4*progress)*float64(clip.frames)))
	}
	return petKey(kind, pose, frame, p.left, r, m.img)
}

func (m *Model) petVisible() bool {
	return m.pet.prefs.Enabled && !m.p.TooSmall && m.mod == nil && petHeight(m.petPane(m.pet.pane)) > 0
}

// syncPet reconciles the pet after pane resizing or a diff disappearing, and keeps at most one timer alive.
func (m *Model) syncPet() tea.Cmd {
	if m.ctx.Err() != nil {
		return nil
	}
	p := &m.pet
	if !p.prefs.Enabled || m.mod != nil || m.p.TooSmall || !m.focused {
		p.held = nil
	}
	if petHeight(m.petPane(p.pane)) == 0 {
		p.run, p.held, p.fall, p.landing, p.stay = nil, nil, nil, nil, 0
		for _, f := range petStops {
			if petHeight(m.petPane(f)) > 0 {
				p.pane = f
				break
			}
		}
	}
	if p.run != nil && petHeight(m.petPane(p.run.to)) == 0 {
		p.run, p.stay = nil, 0
	}
	var upload tea.Cmd
	preview, settings := m.mod.(*petSettings)
	active := m.petVisible()
	if m.img {
		var tile *petTile
		var at *spot
		if !m.p.TooSmall && (active || settings) {
			p.art.fitCells(m.cellW, m.cellH)
			if settings {
				tile = p.art.tile(preview.previewFrame(true))
			} else {
				r := m.petBounds()
				tile = m.mixStems(p.art.tile(m.roamingFrame(r)), spot{r.X, r.Y})
				at = &spot{r.X, r.Y}
			}
		}
		upload = p.art.syncImage(tile, at)
	}
	animate := !m.p.TooSmall && (settings || active && p.moving())
	if !animate {
		p.last = time.Time{}
		return upload
	}
	now := m.now()
	if p.last.IsZero() {
		p.last = now
	}
	if p.pending {
		return upload
	}
	p.pending = true
	return tea.Batch(upload, m.after(max(0, petInterval-now.Sub(p.last)), petTick{}))
}

func (m *Model) stepPet() {
	p := &m.pet
	p.pending = false
	if p.last.IsZero() || m.p.TooSmall {
		return
	}
	now := m.now()
	elapsed := max(0, min(now.Sub(p.last), 200*time.Millisecond))
	p.last = now
	if s, ok := m.mod.(*petSettings); ok {
		s.playback.advance(p.art.packs[s.kind].clips[s.pose], elapsed, true)
		return
	}
	if !m.petVisible() || !p.moving() {
		return
	}
	if fall := p.fall; fall != nil {
		duration := time.Duration(math.Sqrt(2*fall.height(m.petPane(p.pane))/petGravity) * float64(time.Second))
		dt := min(elapsed, max(0, duration-fall.elapsed))
		fall.elapsed += dt
		if fall.elapsed < duration {
			return
		}
		p.fall, p.landing, p.phase = nil, &petPlayback{}, 0
		elapsed -= dt
	}
	if p.landing != nil {
		pack := p.pack()
		left, done := p.landing.advance(pack.clips[pack.clipIndex("land")], elapsed, false)
		if !done {
			return
		}
		p.landing = nil
		p.onPetEvent("land")
		if p.prefs.Paused {
			return
		}
		elapsed = left
	}
	p.phase += elapsed
	if p.held != nil {
		return
	}
	pack := p.pack()
	rules := pack.behaviors
	if p.art.rejected[p.art.packs.index(p.prefs.Kind)] != "" {
		p.action = nil
		rules = nil
	}
	// Carry leftover time through takeoff and landing if a redraw arrives late.
	for elapsed > 0 {
		if p.action != nil {
			elapsed -= m.advancePetAction(pack, elapsed)
		} else if run := p.run; run != nil {
			dt := min(elapsed, petRunTime-run.elapsed)
			run.elapsed += dt
			elapsed -= dt
			if run.elapsed >= petRunTime {
				p.pane, p.offset, p.run, p.stay = run.to, run.offset, nil, 0
				p.onPetEvent("pane-enter")
			}
		} else {
			if p.stay <= 0 {
				p.stay = petStayMin + rand.N(petStayMax-petStayMin+1)
			}
			dt, due := p.nextRoaming(rules, min(elapsed, p.stay))
			m.walkPet(dt)
			elapsed -= dt
			p.stay -= dt
			if due {
				p.action = p.randomAction("roaming")
			} else if p.stay <= 0 {
				m.startPetRun()
			}
		}
	}
}

func (m *Model) walkPet(dt time.Duration) {
	p := &m.pet
	r := m.petGround(p.pane, p.offset)
	space := m.petPane(p.pane).W - 2 - r.W
	if space <= 0 {
		return
	}
	// Unfold the return trip onto [1,2) to preserve partial steps at a wall.
	distance := p.offset
	if p.left {
		distance = 2 - distance
	}
	distance = math.Mod(distance+petWalkSpeed*dt.Seconds()/float64(space), 2)
	p.left = distance >= 1
	p.offset = min(distance, 2-distance)
}

func (m *Model) startPetRun() {
	p := &m.pet
	i := slices.Index(petStops[:], p.pane)
	for n := 1; n < len(petStops); n++ {
		to := petStops[(i+n)%len(petStops)]
		if petHeight(m.petPane(to)) == 0 {
			continue
		}
		from := m.petGround(p.pane, p.offset)
		offset := .30
		if p.left {
			offset = .70
		}
		end := m.petGround(to, offset)
		dx := (end.X + end.W/2) - (from.X + from.W/2)
		if dx != 0 {
			p.left = dx < 0
		}
		p.run = &petCrossing{from: from, to: to, offset: offset}
		break
	}
}

func (m *Model) renderPet(screen []string) []string {
	if !m.petVisible() {
		return screen
	}
	p := &m.pet
	r := m.petBounds()
	t := p.art.tile(m.roamingFrame(r))
	for _, s := range t.spans {
		m.hit(Rect{r.X + s.x, r.Y + s.y, s.width, 1}, func(m *Model) tea.Cmd {
			p.run, p.fall, p.landing, p.action = nil, nil, nil, nil
			p.held = &spot{m.clickAt.x, m.clickAt.y}
			return nil
		})
	}
	if m.img {
		u := m.stemsUnder(spot{r.X, r.Y}, t)
		if m.petLag > 0 { // the picture falls short of the tile's last column, so the stems there stay
			u.W = min(u.W, r.X+t.columns-1-u.X)
		}
		return clearStems(screen, u)
	}
	return drawPetOverText(screen, r.Rect, t.spans)
}

// Some terminals (cmux) draw the stem image's placeholder cells over the pet's image whatever its z-index. So under the pet the stems leave
// their cells (clearStems) and are drawn into the pet's own image (mixStems): the pet is always on top, and the stems show through it.

// stemsUnder is the cells of the graph's stems that tile t, placed at at, covers.
func (m *Model) stemsUnder(at spot, t *petTile) Rect {
	if !m.stemsOn() || m.lay == nil { // no graph laid out, so no stems drawn
		return Rect{}
	}
	s := m.stemRect()
	i := image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H).Intersect(image.Rect(at.x, at.y, at.x+t.columns, at.y+t.rows))
	return Rect{i.Min.X, i.Min.Y, i.Dx(), i.Dy()}
}

var stemCell = regexp.MustCompile(`\x{10EEEE}\p{Mn}*`)

// clearStems turns the stem placeholders in u into spaces, keeping the row's colors (the cursor row's band).
func clearStems(screen []string, u Rect) []string {
	for y := u.Y; y < u.Y+u.H; y++ {
		line := screen[y]
		mid := stemCell.ReplaceAllLiteralString(ansi.Cut(line, u.X, u.X+u.W), " ")
		screen[y] = ansi.Truncate(line, u.X, "") + mid + ansi.TruncateLeft(line, u.X+u.W, "")
	}
	return screen
}

type petMix struct {
	frame petFrameKey
	at    spot
	stems stemKey
}

// stemsAt is the stems image mixStems crops: the visible stems at a tile's pixels per cell.
type stemsAt struct {
	stems  stemKey
	cw, ch float64
}

// mixStems is tile t, placed at at, with the stems it covers drawn behind the pet, or t itself if it covers none.
func (m *Model) mixStems(t *petTile, at spot) *petTile {
	u := m.stemsUnder(at, t)
	if u.W == 0 {
		return t
	}
	a := &m.pet.art
	k := petMix{t.key, at, m.stemOn().key}
	if a.mix != nil && a.mixKey == k {
		return a.mix
	}
	b := t.img.Bounds()
	cw, ch := float64(b.Dx())/float64(t.columns), float64(b.Dy())/float64(t.rows) // the tile's pixels per cell
	s := m.stemRect()
	if sk := (stemsAt{m.stemOn().key, cw, ch}); a.stems == nil || a.stemsKey != sk { // drawn once per scroll, not per step: Draw walks the whole history
		a.stems, a.stemsKey = m.lay.Draw(m.gTop, s.H, s.W, cw, ch), sk
	}
	px := func(x, y int) image.Point { return image.Pt(round(float64(x)*cw), round(float64(y)*ch)) }
	img := image.NewNRGBA(b)
	to := px(u.X-at.x, u.Y-at.y)
	if m.cellW > 0 { // drawn that much right, so that they land on their cells where the terminal draws the picture left of its own
		to.X += round(m.petLag * cw / float64(m.cellW))
	}
	draw.Draw(img, image.Rectangle{to, to.Add(px(u.W, u.H))}, a.stems, px(u.X-s.X, u.Y-s.Y), draw.Src)
	draw.Draw(img, b, t.img, b.Min, draw.Over)
	slot := petSlots // the two IDs after the cache's take turns, so the new image never replaces the one on screen
	if a.mix != nil && a.mix.slot == slot {
		slot++
	}
	a.mix = &petTile{slot: slot, img: img, columns: t.columns, rows: t.rows}
	a.mixKey = k
	return a.mix
}

func (m *Model) releasePet(at spot) {
	p := &m.pet
	p.held, p.stay = nil, 0
	if f, offset, ok := m.petDropTarget(at); ok {
		p.pane, p.offset = f, offset
		pane := m.petPane(f)
		fall := &petFall{fromTop: max(0, at.y-pane.Y-1)}
		p.last = m.now()
		if fall.height(pane) > 0 {
			p.fall = fall
		} else {
			p.landing, p.phase = &petPlayback{}, 0
		}
	}
}

// During a drag the pet owns mouse motion and release, including over splitters or another tab.
func (m *Model) dragPet(msg tea.Msg) bool {
	p := &m.pet
	if p.held == nil {
		return false
	}
	switch v := msg.(type) {
	case tea.MouseMotionMsg:
		mm := v.Mouse()
		if mm.Button != tea.MouseLeft {
			m.releasePet(*p.held)
			return false
		}
		if mm.X != p.held.x {
			p.left = mm.X < p.held.x
		}
		p.held = &spot{mm.X, mm.Y}
	case tea.MouseReleaseMsg:
		mm := v.Mouse()
		m.releasePet(spot{mm.X, mm.Y})
	default:
		return false
	}
	return true
}
