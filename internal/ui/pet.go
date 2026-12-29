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
	petStayMin   = 20 * time.Second // 다음 창으로 날기 전 걷는 시간으로 창마다 다시 뽑는다.
	petStayMax   = 45 * time.Second
	petRunTime   = 2000 * time.Millisecond
	petWalkSpeed = 0.5 / 0.085 // 초당 이동하는 터미널 열 수
	petGravity   = 72.0        // 초의 제곱당 이동하는 터미널 행 수
)

type petTick struct{}

// petBackground 는 펫 타이머 외의 갱신에서 무효화되는 창 행과 클릭 영역을 담는다.
type petBackground struct {
	rows []string
	hits []hitArea
}

type petState struct {
	background *petBackground
	prefs      state.Pet
	pane       Focus
	manualPane bool    // 직접 놓은 창은 작아도 다음 자동 이동까지 유지한다.
	offset     float64 // 걸을 수 있는 가로 공간에서의 상대 위치
	left       bool
	phase      time.Duration
	stay       time.Duration // 현재 창에서 남은 보행 시간으로 0이면 다시 뽑는다.
	last       time.Time
	run        *petCrossing
	fall       *petFall
	landing    *petPlayback
	held       *spot // 드래그 중 포인터 위치
	action     *petAction
	wait       time.Duration // 다음 배회 동작까지 남은 시간으로 뽑기 전에는 0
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
	fromTop int // 창 내부 기준으로 놓은 행
	elapsed time.Duration
}

func (p *petState) moving() bool {
	return !p.prefs.Paused || p.held != nil || p.run != nil || p.fall != nil || p.landing != nil
}

func (m *Model) petFallHeight(f *petFall) float64 {
	pane := m.petPane(m.pet.pane)
	return float64(max(0, pane.H-2-m.petHeight(pane)-f.fromTop))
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

func (m *Model) petHeight(r Rect) int {
	return max(0, min(6*m.pet.pack().displayScale, r.H-2, (r.W-2)/2))
}

// petAutoHeight 는 확대된 펫이 짧은 브랜치 목록에서 계속 축소되는 것을 피한다.
// 기본 크기 팩은 이전과 같이 한 줄 이상인 모든 창을 순회한다.
func (m *Model) petAutoHeight() int {
	h := 1
	if m.pet.pack().displayScale > 1 {
		for _, f := range petStops {
			h = max(h, m.petHeight(m.petPane(f)))
		}
	}
	return h
}

type petPosition struct {
	Rect
	dx, dy int // 왼쪽 위에서부터 4분의 1칸 단위의 변위
}

func placePet(x, y float64, h int) petPosition {
	qx, qy := round(x*petSubsteps), round(y*petSubsteps)
	return petPosition{Rect: Rect{qx / petSubsteps, qy / petSubsteps, 2 * h, h}, dx: qx % petSubsteps, dy: qy % petSubsteps}
}

func (m *Model) petGround(f Focus, offset float64) petPosition {
	r := m.petPane(f)
	h := m.petHeight(r)
	return placePet(float64(r.X+1)+offset*float64(r.W-2-2*h), float64(r.Y+r.H-1-h), h)
}

func (m *Model) petDropTarget(at spot) (Focus, float64, bool) {
	for _, f := range petStops {
		pane := m.petPane(f)
		h := m.petHeight(pane)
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
		above := max(0, m.petFallHeight(fall)-fall.fallen())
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
	cfg := petFrameConfig{kind: kind, left: p.left, position: r, graphics: m.img}
	pose, phase := 0, p.phase
	switch {
	case p.held != nil || p.run != nil:
		pose = pack.clipIndex("fly")
	case p.fall != nil:
		pose = pack.clipIndex("run")
	case p.landing != nil:
		return cfg.key(pack.clipIndex("land"), p.landing.frame)
	case p.action != nil:
		return cfg.key(p.action.rule.clip, p.action.frame)
	}
	clip := pack.clips[pose]
	frame := clip.frame(phase)
	if fall := p.fall; fall != nil {
		progress := min(1, fall.fallen()/max(1, m.petFallHeight(fall)))
		frame = min(clip.frames-1, round((.6-.4*progress)*float64(clip.frames)))
	}
	return cfg.key(pose, frame)
}

func (m *Model) petVisible() bool {
	return m.pet.prefs.Enabled && !m.p.TooSmall && m.mod == nil && m.petHeight(m.petPane(m.pet.pane)) > 0
}

// syncPet 은 창 크기가 바뀌거나 변경 내용 창이 사라지면 위치를 맞추고 타이머를 최대 하나만 유지한다.
func (m *Model) syncPet() tea.Cmd {
	if m.stopped() {
		return nil
	}
	p := &m.pet
	m.reconcilePetPane()

	preview, settings := m.mod.(*petSettings)
	active := m.petVisible()
	upload := m.syncPetImage(preview, active)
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
		duration := time.Duration(math.Sqrt(2*m.petFallHeight(fall)/petGravity) * float64(time.Second))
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
	m.roamPet(elapsed)
}

func (m *Model) walkPet(dt time.Duration) {
	p := &m.pet
	r := m.petGround(p.pane, p.offset)
	space := m.petPane(p.pane).W - 2 - r.W
	if space <= 0 {
		return
	}
	// 벽에서 남은 이동량을 유지하도록 돌아오는 구간을 [1,2)에 펼친다.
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
	minHeight := m.petAutoHeight()
	// 확대할 공간이 한 창뿐이면 같은 창의 반대편으로 날아가서 고유 동작을 이어 간다.
	stops := len(petStops) - 1
	if p.pack().displayScale > 1 {
		stops++
	}
	for n := 1; n <= stops; n++ {
		to := petStops[(i+n)%len(petStops)]
		if m.petHeight(m.petPane(to)) < minHeight {
			continue
		}
		from := m.petGround(p.pane, p.offset)
		offset := .30
		if (to != p.pane && p.left) || (to == p.pane && p.offset < .5) {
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
		if m.petLag > 0 { // 그림이 마지막 열에 닿지 않으므로 해당 줄기는 남긴다.
			u.W = min(u.W, r.X+t.columns-1-u.X)
		}
		return clearStems(screen, u)
	}
	return drawPetOverText(screen, r.Rect, t.spans)
}

// cmux 등은 이미지 순서와 무관하게 줄기 자리를 펫 위에 그린다. 그 자리를 비우고 펫 이미지 뒤에 줄기를 합성해 투명한 부분으로 보이게 한다.

// stemsUnder 는 at에 놓은 타일이 덮는 그래프 줄기 칸을 반환한다.
func (m *Model) stemsUnder(at spot, t *petTile) Rect {
	if !m.stemsOn() || m.lay == nil { // 그래프가 배치되지 않아 그릴 줄기가 없다.
		return Rect{}
	}
	s := m.stemRect()
	i := image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H).Intersect(image.Rect(at.x, at.y, at.x+t.columns, at.y+t.rows))
	return Rect{i.Min.X, i.Min.Y, i.Dx(), i.Dy()}
}

var stemCell = regexp.MustCompile(`\x{10EEEE}\p{Mn}*`)

// clearStems 는 행 배경색을 유지하며 줄기 자리 문자를 공백으로 바꾼다.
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

// stemsAt 은 타일이 덮는 줄기 행만 타일의 칸당 픽셀 크기로 그려 mixStems에서 잘라 쓸 이미지다.
type stemsAt struct {
	stems  stemKey
	cw, ch float64
}

// mixStems 는 타일이 덮는 줄기를 펫 뒤에 그린다. 덮는 줄기가 없으면 원래 타일을 반환한다.
func (m *Model) mixStems(t *petTile, at spot) *petTile {
	u := m.stemsUnder(at, t)
	if u.W == 0 {
		return t
	}
	a := &m.pet.art
	b := t.img.Bounds()
	cw, ch := float64(b.Dx())/float64(t.columns), float64(b.Dy())/float64(t.rows) // 타일의 칸당 픽셀 수
	s := m.stemRect()
	rows := stemKey{lay: m.lay, top: m.gTop + u.Y - s.Y, rows: u.H, cols: s.W}
	k := petMix{t.key, at, rows}
	if a.mix != nil && a.mixKey == k {
		return a.mix
	}
	if sk := (stemsAt{rows, cw, ch}); a.stems == nil || a.stemsKey != sk { // 메인 루프에서 그리므로 타일이 덮는 행만 그린다.
		a.stems, a.stemsKey = m.lay.Draw(rows.top, rows.rows, rows.cols, cw, ch), sk
	}
	px := func(x, y int) image.Point { return image.Pt(round(float64(x)*cw), round(float64(y)*ch)) }
	img := image.NewNRGBA(b)
	to := px(u.X-at.x, u.Y-at.y)
	if m.cellW > 0 { // 터미널이 그림을 왼쪽으로 그리는 만큼 오른쪽으로 보정한다.
		to.X += round(m.petLag * cw / float64(m.cellW))
	}
	draw.Draw(img, image.Rectangle{to, to.Add(px(u.W, u.H))}, a.stems, px(u.X-s.X, 0), draw.Src)
	draw.Draw(img, b, t.img, b.Min, draw.Over)
	slot := petSlots // 현재 이미지를 덮지 않도록 캐시 뒤의 두 ID를 교대로 쓴다.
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
		p.pane, p.offset, p.manualPane = f, offset, true
		pane := m.petPane(f)
		fall := &petFall{fromTop: max(0, at.y-pane.Y-1)}
		p.last = m.now()
		if m.petFallHeight(fall) > 0 {
			p.fall = fall
		} else {
			p.landing, p.phase = &petPlayback{}, 0
		}
	}
}

// dragPet 은 펫을 끄는 동안 경계나 다른 탭 위에서도 이동과 놓기 이벤트를 처리한다.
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

func (m *Model) syncPetImage(preview *petSettings, active bool) tea.Cmd {
	if !m.img {
		return nil
	}
	p := &m.pet
	var tile *petTile
	var at *spot
	if !m.p.TooSmall && (active || preview != nil) {
		p.art.fitCells(m.cellW, m.cellH)
		if preview != nil {
			tile = preview.previewTile(m)
		} else {
			r := m.petBounds()
			tile = m.mixStems(p.art.tile(m.roamingFrame(r)), spot{r.X, r.Y})
			at = &spot{r.X, r.Y}
		}
	}
	return p.art.syncImage(tile, at)
}

func (m *Model) roamPet(elapsed time.Duration) {
	p := &m.pet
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
	// 다시 그리기가 늦으면 남은 시간을 이륙과 착륙에 이어 쓴다.
	for elapsed > 0 {
		if p.action != nil {
			elapsed -= m.advancePetAction(pack, elapsed)
		} else if run := p.run; run != nil {
			dt := min(elapsed, petRunTime-run.elapsed)
			run.elapsed += dt
			elapsed -= dt
			if run.elapsed >= petRunTime {
				p.pane, p.offset, p.run, p.stay = run.to, run.offset, nil, 0
				p.manualPane = false
				p.onPetEvent("pane-enter")
			}
		} else {
			if p.stay <= 0 {
				p.stay = petStayMin + rand.N(petStayMax-petStayMin+1) //nolint:gosec // G404 펫이 머무는 시간에만 사용한다.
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

func (m *Model) reconcilePetPane() {
	p := &m.pet
	if !p.prefs.Enabled || m.mod != nil || m.p.TooSmall || !m.focused {
		p.held = nil
	}
	minHeight := m.petAutoHeight()
	height := m.petHeight(m.petPane(p.pane))
	if height == 0 || (!p.manualPane && p.held == nil && p.run == nil && height < minHeight) {
		p.manualPane = false
		p.run, p.held, p.fall, p.landing, p.stay = nil, nil, nil, nil, 0
		for _, f := range petStops {
			if m.petHeight(m.petPane(f)) >= minHeight {
				p.pane = f
				break
			}
		}
	}
	if p.run != nil && m.petHeight(m.petPane(p.run.to)) == 0 {
		p.run, p.stay = nil, 0
	}
}
