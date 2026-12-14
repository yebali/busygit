package ui

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/yebali/busygit/internal/state"
)

const petFrames = 20

func TestPetPaletteSettingsAndPersistence(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 100, 30)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	if m.syncPet() != nil || m.pet.pending {
		t.Fatal("disabled pet scheduled work")
	}
	open := append([]tea.Msg{key(":")}, keys("pet")...)
	open = append(open, key("enter"))
	if view := drive(t, m, open...); !strings.Contains(view, "My pet") || !strings.Contains(view, "Enabled") {
		t.Fatal(view)
	}
	drive(t, m, key("right"), key("down"), key("right"), key("down"), tea.PasteMsg{Content: "Blue"}, key("down"), key("right"), key("enter"))
	want := state.Pet{Enabled: true, Kind: "cat", Name: "Blue", Paused: true}
	if m.pet.prefs != want || state.LoadPet(m.statePath) != want || m.mod != nil {
		t.Fatalf("saved %+v", m.pet.prefs)
	}
	drive(t, m, open...)
	drive(t, m, key("right"), key("esc"))
	if m.pet.prefs != want {
		t.Fatal("cancel applied edits")
	}
	drive(t, m, open...)
	drive(t, m, key("right"), key("enter"), petTick{})
	if m.pet.pending || m.petVisible() || state.LoadPet(m.statePath).Enabled {
		t.Fatal("disabled pet is still active")
	}
}

func TestPetRoamsVisiblePaneFloors(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	// 선택 동작이 없는 팩으로 창 사이를 끊김 없이 이동하는지 확인한다.
	pack := builtInPets[0]
	pack.behaviors = nil
	m.pet.art.packs = petCatalog{pack}
	m.pet.prefs.Enabled = true
	now := time.Now()
	m.now = func() time.Time { return now }
	advance := func(duration time.Duration) {
		for duration > 0 {
			dt := min(petInterval, duration)
			now = now.Add(dt)
			m.Update(petTick{})
			duration -= dt
		}
	}
	for _, withDiff := range []bool{true, false} {
		m.p = Compute(m.w, m.h, state.Sizes{}, Hint{HasFiles: withDiff})
		m.pet.pane = FocusTree
		m.syncPet()
		order := []Focus{FocusFiles, FocusDiff, FocusGraph, FocusTree}
		if !withDiff {
			order = slices.Delete(order, 1, 2)
		}
		for _, to := range order {
			m.pet.stay = petStayMin
			advance(petStayMin)
			if run := m.pet.run; run == nil || run.to != to {
				t.Fatalf("missing crossing to %v: %+v", to, run)
			}
			advance(petRunTime)
			r, floor := m.petBounds(), m.petPane(to)
			if m.pet.pane != to || m.pet.run != nil || r.Y+r.H != floor.Y+floor.H-1 {
				t.Fatalf("bad landing: %v in %v", r, floor)
			}
		}
	}
	m.pet.pane = FocusDiff
	m.syncPet()
	if m.pet.pane == FocusDiff {
		t.Fatal("stayed in hidden diff")
	}
	m.pet.prefs.Paused = true
	offset, frame := m.pet.offset, m.pet.phase
	m.Update(petTick{})
	if m.pet.offset != offset || m.pet.phase != frame || m.pet.pending {
		t.Fatal("paused pet advanced")
	}
}

func TestPetDragOwnsMouseAndHiddenPaneRecovery(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 130, 35)
	m.pet.prefs = state.Pet{Kind: "cat", Enabled: true}
	drive(t, m)
	r := m.petBounds()
	glyph := m.pet.art.tile(m.roamingFrame(r)).spans[0]
	focus, sel := m.focus, m.sel
	drive(t, m, tea.MouseClickMsg{X: r.X + glyph.x, Y: r.Y + glyph.y, Button: tea.MouseLeft})
	if m.pet.held == nil {
		t.Fatal("pressing visible pixels didn't pick up pet")
	}
	drive(t, m, tea.MouseMotionMsg{X: m.p.LW, Y: m.p.Tree.Y, Button: tea.MouseLeft})
	if m.rzDrag.on || m.tabDrag != nil {
		t.Fatal("drag captured by another control")
	}
	dest := m.p.Graph
	drive(t, m, tea.MouseReleaseMsg{X: dest.X + 3, Y: dest.Y + 2, Button: tea.MouseLeft})
	if m.pet.held != nil || m.pet.pane != FocusGraph || focus != m.focus || sel != m.sel {
		t.Fatal("drop changed selection or missed destination")
	}
	m.pet.held = &spot{8, 8}
	drive(t, m, tea.MouseReleaseMsg{X: 1, Y: 0, Button: tea.MouseLeft})
	if m.pet.pane != FocusGraph || m.pet.held != nil {
		t.Fatal("invalid drop did not restore source pane")
	}
	m.pet.held = &spot{8, 8}
	drive(t, m, tea.BlurMsg{})
	if m.pet.held != nil {
		t.Fatal("lost release left pet grabbed")
	}
}

func TestPetFramesFitBothRenderers(t *testing.T) {
	t.Parallel()
	art := petRenderer{packs: builtInPets}
	for k := range builtInPets {
		for pose := range builtInPets[k].clips {
			for _, graphics := range []bool{false, true} {
				for _, left := range []bool{false, true} {
					cfg := petFrameConfig{kind: k, left: left, position: placePet(0, 0, 5), graphics: graphics}
					s := art.tile(cfg.key(pose, 3)).spans
					if len(s) == 0 {
						t.Fatal("empty frame", k, pose)
					}
					for _, span := range s {
						if span.x+span.width > 10 || span.y >= 5 || ansi.StringWidth(span.text) != span.width {
							t.Fatalf("invalid span %+v", span)
						}
						if strings.ContainsRune(span.text, kitty.Placeholder) != graphics {
							t.Fatal("wrong renderer")
						}
					}
				}
			}
		}
		key := petFrameKey{kind: k, height: 5, graphics: true}
		checkPreviewUpload(t, &art, key)
	}
}

func TestPetFrameEdgesStayInTheirVirtualCells(t *testing.T) {
	t.Parallel()
	const size = 24
	src := image.NewNRGBA(image.Rect(0, 0, petFrames*size, 6*size))
	// 모서리에 한 픽셀씩만 있으면 텍스트 렌더링 임계값에 미달한다.
	for row := range 6 {
		for frame := range petFrames {
			for _, x := range []int{0, size - 1} {
				for _, y := range []int{0, size - 1} {
					src.SetNRGBA(frame*size+x, row*size+y, color.NRGBA{A: 255})
				}
			}
		}
	}
	art := petRenderer{packs: builtInPets}
	for _, cell := range []image.Point{image.Pt(8, 18), image.Pt(10, 16)} {
		art.fitCells(cell.X, cell.Y)
		art.source = src.SubImage(image.Rect(0, 0, petFrames*size, size))
		sheet := art.fitFrame(art.source, 0, false).Bounds()
		tw, th := sheet.Dx(), sheet.Dy()
		if tw*cell.Y != th*2*cell.X {
			t.Fatalf("tile %dx%d does not fit a 2:1 grid of %v cells", tw, th, cell)
		}
		for row := range 6 {
			art.sheetRow = row
			art.source = src.SubImage(image.Rect(0, row*size, petFrames*size, (row+1)*size))
			for frame := range min(petFrames, builtInPets[0].clips[row/2].frames) {
				spans := art.tile(petFrameKey{row: row, frame: frame, height: 5, graphics: true}).spans
				for _, x := range []int{(tw - size) / 2, (tw-size)/2 + size - 1} {
					for _, y := range []int{th - size, th - 1} {
						// 정수 표본은 floor(i*tile/cells) 위치에서 프레임을 나눈다.
						cx, cy := ((x+1)*10-1)/tw, ((y+1)*5-1)/th
						if !slices.ContainsFunc(spans, func(s petSpan) bool { return s.y == cy && cx >= s.x && cx < s.x+s.width }) {
							t.Fatalf("missing corner at (%d,%d) in row %d frame %d, cell size %v", cx, cy, row, frame, cell)
						}
					}
				}
			}
		}
		key := petFrameKey{height: 5, graphics: true}
		checkPreviewUpload(t, &art, key)
	}
}

func TestPetSearchOnPetBranch(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 100, 30)
	b := m.d.Snap.Get("feature/signup")
	b.Name = "feature/window-pets"
	m.sel = b.Name
	p := &palette{q: "pet"}
	p.refresh(m)
	if len(p.items) == 0 || p.items[0].label != "My pet" {
		t.Fatal("pet settings should be the first result")
	}
}

func TestPetTimingAndSubcellTravel(t *testing.T) {
	t.Parallel()
	advance := func(steps []time.Duration) *Model {
		m := fakeWith(fakeData(), 120, 40)
		var now = time.Unix(100, 0)
		m.now = func() time.Time { return now }
		m.pet.prefs.Enabled = true
		m.pet.stay = 50 * time.Millisecond
		m.syncPet()
		for _, dt := range steps {
			now = now.Add(dt)
			m.Update(petTick{})
		}
		return m
	}
	fine := advance([]time.Duration{20 * time.Millisecond, 30 * time.Millisecond, 40 * time.Millisecond})
	late := advance([]time.Duration{90 * time.Millisecond})
	if late.pet.run == nil || late.pet.run.elapsed != 40*time.Millisecond || late.petBounds() != fine.petBounds() || late.pet.phase != fine.pet.phase {
		t.Fatal("a delayed frame changed the takeoff time or position")
	}
	early := advance([]time.Duration{petInterval})
	if early.petBounds().dx == 0 {
		t.Fatal("walking snapped to whole cells")
	}
	phase := early.pet.phase
	early.focused = false
	early.syncPet()
	early.now = func() time.Time { return time.Unix(100, 0).Add(2 * petInterval) }
	early.Update(petTick{})
	if early.pet.phase == phase {
		t.Fatal("pet stopped when the terminal lost focus")
	}
}

func TestPetFractionalTilePreservesPixelsAndHits(t *testing.T) {
	t.Parallel()
	art := petRenderer{packs: builtInPets}
	art.fitCells(8, 18)
	base := petFrameKey{kind: 0, row: 1, frame: builtInPets[0].clips[0].frames - 1, height: 5, graphics: true}
	first := art.tile(base)
	k := base
	k.dx, k.dy = 3, 2
	shifted := art.tile(k)
	b := first.img.Bounds()
	sx := round(float64(b.Dx()*k.dx) / float64(first.columns*petSubsteps))
	sy := round(float64(b.Dy()*k.dy) / float64(first.rows*petSubsteps))
	visible := func(x, y int) bool {
		return slices.ContainsFunc(shifted.spans, func(s petSpan) bool { return s.y == y && x >= s.x && x < s.x+s.width })
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := first.img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			if shifted.img.NRGBAAt(sx+x, sy+y) != c {
				t.Fatal("subcell move clipped or changed artwork")
			}
			if c.A == 0 {
				continue
			}
			cx := ((x+sx+1)*shifted.columns - 1) / shifted.img.Bounds().Dx()
			cy := ((y+sy+1)*shifted.rows - 1) / shifted.img.Bounds().Dy()
			if !visible(cx, cy) {
				t.Fatal("shifted pixel lost its mouse hit")
			}
		}
	}
}

func TestPetTickReusesPanesUntilInput(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	m.pet.prefs.Enabled = true
	drive(t, m)
	bg := m.pet.background
	if bg == nil {
		t.Fatal("missing pane snapshot")
	}
	drive(t, m, petTick{})
	if m.pet.background != bg {
		t.Fatal("animation rebuilt the panes")
	}
	drive(t, m, key("4"))
	if m.pet.background == bg || m.focus != FocusGraph {
		t.Fatal("pane snapshot stale after input")
	}
}

func checkPreviewUpload(t *testing.T, art *petRenderer, key petFrameKey) {
	t.Helper()
	tile := art.tile(key)
	cmd := art.syncImage(tile, nil)
	if cmd == nil || !strings.Contains(string(cmd().(tea.RawMsg).Msg.(petGraphicsPacket)), "U=1") {
		t.Fatal("missing preview image upload")
	}
	art.writing = false // 터미널이 이미지를 수신했다.
	if art.syncImage(tile, nil) != nil {
		t.Fatal("retransmitted a cached preview image")
	}
}

func TestPetGraphicsPreserveTextWhileMovingAndHiding(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	m.img = true
	m.pet.prefs = state.Pet{Enabled: true, Paused: true, Kind: "cat"}
	m.pet.pane, m.pet.offset = FocusTree, 1
	before := strings.Repeat("\x1b[1;34m한W👩‍💻e\u0301\x1b[0m ", 18)
	screen := make([]string, m.h)
	for i := range screen {
		screen[i] = before
	}
	cmd := m.syncPet()
	checkPetOverlay(t, m, screen, before)
	packet := func(cmd tea.Cmd) (tea.Msg, string) {
		t.Helper()
		if cmd == nil {
			t.Fatal("missing graphics command")
		}
		msg := cmd().(tea.RawMsg)
		return msg, string(msg.Msg.(petGraphicsPacket))
	}
	show, data := packet(cmd)
	placed := m.pet.art.placed
	id := firstPetImageID + placed.tile.slot
	position := func(p petPlacement) string {
		return fmt.Sprintf("\x1b7\x1b[%d;%dH\x1b_Ga=p,i=%d,p=1,c=%d,r=%d,z=1,C=1,q=2\x1b\\\x1b8",
			p.at.y+1, p.at.x+1, id, p.tile.columns, p.tile.rows)
	}
	if !strings.HasSuffix(data, position(placed)) {
		t.Fatal("image was not placed above the text with the cursor restored")
	}

	// 첫 패킷을 받기 전에 여러 이동이 들어올 수 있다.
	m.pet.pane = FocusGraph
	if m.syncPet() != nil {
		t.Fatal("queued a concurrent placement")
	}
	m.pet.pane = FocusTree
	m.pet.offset = 0
	_, cmd = m.Update(show)
	move, data := packet(cmd)
	removed := fmt.Sprintf("\x1b_Ga=d,d=i,i=%d,p=1,q=2\x1b\\", id)
	now := m.pet.art.placed
	if now.tile != placed.tile || now.at == placed.at || data != removed+position(now) {
		t.Fatal("moving a cached pose must remove the previous placement and place it at the latest position")
	}
	m.pet.prefs.Enabled = false
	if m.syncPet() != nil {
		t.Fatal("hide overtook the pending move")
	}
	_, cmd = m.Update(move)
	hide, data := packet(cmd)
	if data != removed {
		t.Fatal("hiding should only remove the last image placement")
	}
	if _, cmd := m.Update(hide); cmd != nil || m.pet.art.writing || m.pet.art.placed.tile != nil {
		t.Fatal("stale placement after hide")
	}
}

func TestPetTextFallbackProtectsPartialGraphemes(t *testing.T) {
	t.Parallel()
	// 첫 칸은 거의 불투명하고 두 번째는 불투명하며 세 번째는 투명하다. 한 픽셀이라도 투명하면 글자를 보존한다.
	im := image.NewNRGBA(image.Rect(0, 0, 6, 2))
	for y := range 2 {
		for x := range 4 {
			im.SetNRGBA(x, y, color.NRGBA{R: 180, A: 255})
		}
	}
	im.SetNRGBA(0, 1, color.NRGBA{R: 180, A: 254})
	tile := petTile{img: im, rows: 1, columns: 3}
	spans := tile.cells()
	if len(spans) != 2 || spans[0].opaque || !spans[1].opaque || spans[1].x != 1 {
		t.Fatalf("incorrect alpha coverage: %+v", spans)
	}
	for _, tc := range []struct{ text, want string }{
		{"ABC", "A▀C"}, {"  C", "▀▀C"}, {"한C", "한C"}, {"e\u0301BC", "e\u0301▀C"},
	} {
		got := drawPetOverText([]string{fg(cFg).r(tc.text)}, Rect{}, spans)[0]
		if ansi.Strip(got) != tc.want {
			t.Errorf("%q -> %q, want %q", tc.text, ansi.Strip(got), tc.want)
		}
	}
	const text = "A한👩‍💻B"
	for _, tc := range []struct {
		x, width int
		want     string
	}{
		{0, 2, "▀한👩‍💻B"}, {2, 2, text}, {1, 4, "A▀▀▀▀B"}, {4, 2, "A한👩‍💻▀"},
	} {
		s := petSpan{x: tc.x, width: tc.width, text: strings.Repeat("▀", tc.width), opaque: true}
		got := ansi.Strip(drawPetOverText([]string{text}, Rect{}, []petSpan{s})[0])
		if got != tc.want {
			t.Errorf("span %d+%d: got %q, want %q", tc.x, tc.width, got, tc.want)
		}
	}
}

func TestPetReleasedAboveFloorAcceleratesAndLands(t *testing.T) {
	t.Parallel()
	for _, pack := range builtInPets {
		kind := pack.id
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 120, 48)
			now := time.Unix(100, 0)
			m.now = func() time.Time { return now }
			m.pet.prefs = state.Pet{Kind: kind, Enabled: true, Paused: true}
			drive(t, m)
			g := m.p.Graph
			drop := spot{g.X + g.W/2, g.Y + 2}
			r := m.petBounds()
			hit := m.pet.art.tile(m.roamingFrame(r)).spans[0]
			drive(t, m, tea.MouseClickMsg{X: r.X + hit.x, Y: r.Y + hit.y, Button: tea.MouseLeft},
				tea.MouseMotionMsg{X: drop.x, Y: drop.y, Button: tea.MouseLeft})
			held := m.petBounds()
			drive(t, m, tea.MouseReleaseMsg{X: drop.x, Y: drop.y, Button: tea.MouseLeft})
			start := m.petBounds()
			if start != held || !m.pet.pending || m.pet.pane != FocusGraph {
				t.Fatalf("release from %+v jumped to %+v; timer %v", held, start, m.pet.pending)
			}

			tick := func(dt time.Duration) petPosition {
				now = now.Add(dt)
				m.Update(petTick{})
				return m.petBounds()
			}
			a, b := tick(150*time.Millisecond), tick(150*time.Millisecond)
			if petTestY(a) <= petTestY(start) || petTestY(b)-petTestY(a) <= petTestY(a)-petTestY(start) {
				t.Fatalf("did not accelerate: %v -> %v -> %v", start, a, b)
			}
			checkPetLanding(t, m, pack, start, b, tick)
		})
	}
}

func TestPetCatchDuringFallAndResumeRoaming(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 48)
	now := time.Unix(100, 0)
	m.now = func() time.Time { return now }
	m.pet.prefs = state.Pet{Kind: "cat", Enabled: true}
	drive(t, m)
	catch := func() {
		t.Helper()
		r := m.petBounds()
		spans := m.pet.art.tile(m.roamingFrame(r)).spans
		span := spans[len(spans)/2]
		drive(t, m, tea.MouseClickMsg{X: r.X + span.x + span.width/2, Y: r.Y + span.y, Button: tea.MouseLeft})
		if m.pet.held == nil || m.pet.fall != nil {
			t.Fatal("did not catch pet")
		}
	}
	drop := func(x, y int) {
		drive(t, m, tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	tick := func(dt time.Duration) { now = now.Add(dt); drive(t, m, petTick{}) }
	catch()
	g := m.p.Graph
	drop(g.X+g.W/2, g.Y+1)
	tick(150 * time.Millisecond)
	if m.pet.fall == nil || m.roamingFrame(m.petBounds()).row/2 != m.pet.pack().clipIndex("run") {
		t.Fatal("missing airborne pose")
	}
	catch()
	pane := m.p.Files
	drop(pane.X+pane.W/2, pane.Y+1)
	if m.pet.pane != FocusFiles || m.pet.fall == nil || m.pet.fall.elapsed != 0 {
		t.Fatal("second release did not restart at the new location")
	}
	checkResumedRoaming(t, m, tick)
	catch()
	drop(pane.X+pane.W/2, pane.Y+pane.H-2)
	if m.pet.fall != nil || m.pet.landing == nil || m.petBounds() != m.petGround(FocusFiles, m.pet.offset) {
		t.Fatal("expected immediate landing at floor level")
	}
}

func checkPetOverlay(t *testing.T, m *Model, screen []string, before string) {
	t.Helper()
	for _, line := range m.renderPet(screen) {
		if line != before {
			t.Fatal("native pet modified the underlying styled text")
		}
	}
	if len(m.hits) == 0 {
		t.Fatal("missing pet hit areas")
	}
}

func checkPetLanding(t *testing.T, m *Model, pack petPack, start, b petPosition, tick func(time.Duration) petPosition) {
	t.Helper()
	floor := m.petGround(FocusGraph, m.pet.offset)
	prev := b
	sawLanding := false
	for i := 0; i < 90 && m.pet.pending; i++ {
		r := tick(petInterval)
		if r == floor && m.pet.landing != nil && m.pet.landing.frame > 0 && m.roamingFrame(r).row/2 == pack.clipIndex("land") {
			sawLanding = true
		}
		if r.X != start.X || r.dx != start.dx || petTestY(r) < petTestY(prev) || petTestY(r) > petTestY(floor) {
			t.Fatalf("left vertical fall path: %+v -> %+v, floor %+v", prev, r, floor)
		}
		prev = r
	}
	checkPetAtRest(t, m, sawLanding, prev, floor, tick)
}

func checkResumedRoaming(t *testing.T, m *Model, tick func(time.Duration)) {
	t.Helper()
	for i := 0; i < 60 && m.pet.fall != nil; i++ {
		tick(petInterval)
	}
	if m.pet.fall != nil || m.petBounds() != m.petGround(FocusFiles, m.pet.offset) {
		t.Fatal("missed the new floor")
	}
	if m.pet.landing == nil || m.roamingFrame(m.petBounds()).row/2 != m.pet.pack().clipIndex("land") {
		t.Fatal("expected dedicated landing clip")
	}
	for i := 0; m.pet.landing != nil && i < 90; i++ {
		tick(petInterval)
	}
	before := m.pet.offset
	tick(100 * time.Millisecond)
	if m.pet.offset == before {
		t.Fatal("roaming didn't resume after landing")
	}
}

func checkPetAtRest(t *testing.T, m *Model, sawLanding bool, prev, floor petPosition, tick func(time.Duration) petPosition) {
	t.Helper()
	if !sawLanding || prev != floor || m.pet.pending || m.pet.stay != 0 || tick(time.Second) != floor {
		t.Fatal("paused pet did not stop at the pane floor")
	}
}

func petTestY(r petPosition) int { return r.Y*petSubsteps + r.dy }
