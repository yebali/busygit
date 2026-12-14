package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/state"
)

// writePetStrip 은 프레임마다 다른 표식을 넣어 재생 순서까지 뒤집는 전체 반전과 프레임별 좌우 반전을 구분한다.
func writePetStrip(t *testing.T, file string, n, x int) {
	t.Helper()
	writeSizedPetStrip(t, file, n, x, petPixels)
}

func writeSizedPetStrip(t *testing.T, file string, n, x, size int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, n*size, size))
	for i := range n {
		img.SetNRGBA(i*size+x, 7, color.NRGBA{R: uint8(i + 1), A: 255})
	}
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	f, err := root.OpenFile(filepath.Base(file), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Errorf("closing %q: %v", file, err)
		}
	}()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestPetV2AnimationTimingAndPreview(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(petPackDir(m.statePath), "fox")
	const manifest = `{"schemaVersion":2,"id":"fox","name":"Fox","animations":{"run":{"file":"walk.png","fps":20},"fly":{"file":"walk.png","fps":5},"land":{"file":"walk.png","fps":10},"yawn":{"file":"walk.png","fps":4},"zoom":{"file":"walk.png","fps":4},"shake-tail":{"label":"  꼬리 흔들기  ","file":"tail.png","leftFile":"left.png","fps":4},"walk":{"file":"walk.png","fps":10}}}`
	writeTestPet(t, dir, manifest)
	writePetStrip(t, filepath.Join(dir, "walk.png"), 3, 5)
	writePetStrip(t, filepath.Join(dir, "tail.png"), 37, 8)
	writePetStrip(t, filepath.Join(dir, "left.png"), 37, 30)
	m.pet.prefs = state.Pet{Kind: "fox"}
	m.openPetSettings()
	s := m.mod.(*petSettings)
	pack := m.pet.pack()
	if len(pack.clips) != 7 || pack.clips[0].id != "walk" || pack.clips[4].id != "shake-tail" {
		t.Fatal(pack.clips)
	}
	checkAnimationPreview(t, m, s, pack)
	checkRoamingFrames(t, m)
	s.row = 1
	s.key(m, "right")
	if s.kind != 0 || s.pose != 0 {
		t.Fatal("companion switch did not reset preview")
	}

	// 탐색 뒤 선택 파일이 사라져도 사용자 애니메이션의 마지막 프레임이 대체 이미지 범위를 넘지 않아야 한다.
	m.pet.held, m.pet.run = nil, nil
	m.openPetSettings()
	s = m.mod.(*petSettings)
	s.row = 4
	for range 4 {
		s.key(m, "right")
	}
	s.playback.advance(pack.clips[s.pose], 9*time.Second, true) // 36번 프레임은 대체 걷기 이미지의 범위를 넘는다.
	if err := os.Remove(filepath.Join(dir, "tail.png")); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.view(m), "\n"); !strings.Contains(got, "Showing Cat") {
		t.Fatal(got)
	}
}

func TestPetActionEventsAndInterruption(t *testing.T) {
	t.Parallel()
	for _, event := range []string{"roaming", "pane-enter", "land"} {
		for _, movement := range []string{"stop", "continue"} {
			t.Run(event+"/"+movement, func(t *testing.T) {
				t.Parallel()
				m := fakeWith(fakeData(), 120, 40)
				p := &m.pet
				pack := builtInPets[0]
				pose := pack.clipIndex("stretch")
				rule := petBehavior{On: event, Play: "stretch", Movement: movement, clip: pose}
				if event == "roaming" {
					rule.EverySeconds = []int{1, 1}
				}
				pack.behaviors = []petBehavior{rule}
				p.art.packs = petCatalog{pack}
				p.prefs.Enabled = true
				now := time.Unix(100, 0)
				m.now = func() time.Time { return now }
				m.syncPet()
				advance := func(d time.Duration) {
					for d > 0 {
						step := min(d, 50*time.Millisecond)
						now = now.Add(step)
						m.stepPet()
						d -= step
					}
				}
				triggerPetEvent(t, m, event, advance)
				if p.action == nil || m.roamingFrame(m.petBounds()).row/2 != pose {
					t.Fatal("event did not start the declared clip")
				}
				offset := p.offset
				advance(100 * time.Millisecond)
				if (p.offset == offset) != (movement == "stop") {
					t.Fatalf("movement %s", movement)
				}
				clip := pack.clips[pose]
				advance(time.Duration(clip.frames-p.action.frame)*clip.step - p.action.elapsed)
				if p.action != nil {
					t.Fatal("one-shot did not finish")
				}

				// 마우스 입력으로 재생 중인 동작의 보이는 부분을 잡는다.
				p.action = &petAction{rule: rule}
				drive(t, m)
				r := m.petBounds()
				span := p.art.tile(m.roamingFrame(r)).spans[0]
				drive(t, m, tea.MouseClickMsg{X: r.X + span.x, Y: r.Y + span.y, Button: tea.MouseLeft})
				if p.held == nil || p.action != nil {
					t.Fatal("drag failed to interrupt the action")
				}
			})
		}
	}
}

func TestPetV2InvalidDeclarations(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "fox")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writePetStrip(t, filepath.Join(dir, "walk.png"), 2, 1)
	writePetStrip(t, filepath.Join(dir, "left.png"), 1, 1)
	for _, tc := range []struct{ file, extra, rule string }{
		{"walk.png", `,"files":["walk.png"]`, ""}, {"", `,"files":["walk.png","left.png"],"leftFiles":["left.png"]`, ""},
		{"", `,"files":["walk.png"],"leftFiles":["left.png"]`, ""},
		{"../walk.png", "", ""}, {"walk.png", `,"leftFile":"left.png"`, ""},
		{"walk.png", "", `{"on":"land","play":"missing"}`},
		{"walk.png", "", `{"on":"roaming","play":"walk","everySeconds":[3,1]}`},
	} {
		manifest := fmt.Sprintf(`{"schemaVersion":2,"id":"fox","name":"Fox","animations":{"run":{"file":"walk.png","fps":4},"fly":{"file":"walk.png","fps":4},"land":{"file":"walk.png","fps":4},"a":{"file":"walk.png","fps":4},"b":{"file":"walk.png","fps":4},"c":{"file":"walk.png","fps":4},"walk":{"file":%q,"fps":4%s}},"behaviors":[%s]}`, tc.file, tc.extra, tc.rule)
		writeTestPet(t, dir, manifest)
		if _, err := readPetManifest(dir, "fox"); err == nil {
			t.Fatal("accepted", manifest)
		}
	}
}

// TestPetPackFrameSizes 에서는 큰 정사각형은 세부를 선명하게 유지하며 한 팩의 모든 프레임은 같은 크기를 쓴다.
func TestPetPackFrameSizes(t *testing.T) {
	t.Parallel()
	manifest := `{"schemaVersion":2,"id":"fox","name":"Fox","animations":{"walk":{"file":"walk.png","fps":4},"run":{"file":"walk.png","fps":4},"fly":{"file":"walk.png","fps":4},"land":{"file":"walk.png","fps":4},"a":{"file":"walk.png","fps":4},"b":{"file":"walk.png","fps":4},"c":{"file":"other.png","fps":4}}}`
	for _, tc := range []struct{ walk, other int }{
		{192, 192}, {384, 384}, {96, 192}, {192, 96}, {144, 144}, {480, 480},
	} {
		dir := filepath.Join(t.TempDir(), "fox")
		writeTestPet(t, dir, manifest)
		writeSizedPetStrip(t, filepath.Join(dir, "walk.png"), 3, 1, tc.walk)
		writeSizedPetStrip(t, filepath.Join(dir, "other.png"), 2, 1, tc.other)
		p, err := readPetManifest(dir, "fox")
		valid := tc.walk == tc.other && tc.walk%petPixels == 0 && tc.walk <= maxPetPixels
		if (err == nil) != valid {
			t.Fatalf("%d/%d-pixel frames: err %v", tc.walk, tc.other, err)
		}
		if !valid {
			continue
		}
		if p.size != tc.walk || p.clips[0].frames != 3 || p.clips[len(p.clips)-1].frames != 2 {
			t.Fatalf("%d-pixel pack: size %d, frames %d", tc.walk, p.size, p.clips[0].frames)
		}
		checkStripSize(t, p, tc.walk)
	}
}

func TestPetPackCustomActionCounts(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 1, 2, 3, 4, 12} {
		t.Run(fmt.Sprintf("%d custom actions", count), func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 120, 40)
			m.statePath = filepath.Join(t.TempDir(), "state.json")
			dir := filepath.Join(petPackDir(m.statePath), "fox")
			want := []string{"walk", "run", "fly", "land"}
			var animations, behaviors []string
			for _, id := range want {
				animations = append(animations, fmt.Sprintf(`%q:{"file":"strip.png","fps":8}`, id))
			}
			for i := range count {
				id := fmt.Sprintf("trick-%02d", i)
				want = append(want, id)
				animations = append(animations, fmt.Sprintf(`%q:{"file":"strip.png","fps":%d}`, id, i+1))
				behaviors = append(behaviors, fmt.Sprintf(`{"on":"roaming","everySeconds":[%d,%d],"play":%q}`, i+1, i+1, id))
			}
			manifest := fmt.Sprintf(`{"schemaVersion":2,"id":"fox","name":"Fox","animations":{%s},"behaviors":[%s]}`, strings.Join(animations, ","), strings.Join(behaviors, ","))
			writeTestPet(t, dir, manifest)
			writePetStrip(t, filepath.Join(dir, "strip.png"), 2, 3)
			m.pet.prefs.Kind = "fox"
			m.openPetSettings()
			s := m.mod.(*petSettings)
			if count < 3 {
				if s.kind != 0 || len(m.pet.art.issues) != 1 || !strings.Contains(m.pet.art.issues[0], "3 custom animations required") {
					t.Fatal(m.pet.art.issues)
				}
				return
			}
			checkCustomActions(t, m, s, want, count)
		})
	}
}

func TestMultipartPetActionPlayback(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(petPackDir(m.statePath), "fox")
	const manifest = `{"schemaVersion":2,"id":"fox","name":"Fox",
		"animations":{"walk":{"file":"outro.png","fps":12},"run":{"file":"outro.png","fps":12},"fly":{"file":"outro.png","fps":12},"land":{"file":"outro.png","fps":12},"yawn":{"file":"outro.png","fps":12},"zoom":{"file":"outro.png","fps":12},
			"song":{"files":["intro.png","outro.png"],"leftFiles":["left-intro.png","left-outro.png"],"fps":0.5}},
		"behaviors":[{"on":"land","play":"song","loop":true},{"on":"pane-enter","play":"song"}]}`
	writeTestPet(t, dir, manifest)
	writePetStrip(t, filepath.Join(dir, "intro.png"), 140, 3)
	writePetStrip(t, filepath.Join(dir, "left-intro.png"), 140, 7)
	writePetStrip(t, filepath.Join(dir, "outro.png"), 5, 11)
	writePetStrip(t, filepath.Join(dir, "left-outro.png"), 5, 18)
	p := &m.pet
	p.prefs.Kind = "fox"
	m.openPetSettings()
	pack := p.pack()
	s := m.mod.(*petSettings)
	s.row = 4
	for range 4 {
		s.key(m, "right")
	}
	clip := pack.clips[s.pose]
	if clip.frames != 145 || clip.step != 2*time.Second {
		t.Fatalf("loaded %d frames at %v per frame", clip.frames, clip.step)
	}
	checkStripTransition(t, p, s, clip)
	p.onPetEvent("land")
	length := time.Duration(clip.frames) * clip.step
	m.advancePetAction(pack, 40*length+140*clip.step+time.Second)
	if p.action == nil || p.action.frame != 140 || p.action.elapsed != time.Second {
		t.Fatalf("loop lost its position: %+v", p.action)
	}
	m.openPetSettings()
	if p.action != nil {
		t.Fatal("opening My pet must interrupt an indefinite behavior")
	}
	p.onPetEvent("pane-enter")
	m.advancePetAction(pack, length-time.Second)
	if p.action == nil || p.action.frame != 144 {
		t.Fatal("long one-shot ended early")
	}
	if used := m.advancePetAction(pack, 3*time.Second); used != time.Second || p.action != nil {
		t.Fatalf("one-shot consumed %v", used)
	}
}

func TestPetPlaybackBeyondDurationRange(t *testing.T) {
	t.Parallel()
	const century = 100 * 365 * 24 * time.Hour
	clip := petAnimation{frames: 4, step: century}
	var clock petPlayback
	for i := 1; i < 4; i++ {
		if _, done := clock.advance(clip, century, false); done || clock.frame != i {
			t.Fatalf("after %d centuries: %+v", i, clock)
		}
	}
	if left, done := clock.advance(clip, century+time.Second, false); !done || left != time.Second {
		t.Fatalf("left %v, done %v", left, done)
	}
}

// TestPetRandomActionsCoverEveryAnimation 에서는 배회하거나 비행을 끝내면 해당 이벤트 외에도 팩의 모든 규칙에 쓰인 애니메이션에서 고른다.
func TestPetRandomActionsCoverEveryAnimation(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	p := &m.pet
	pack := builtInPets[0]
	rule := func(on, play string) petBehavior {
		return petBehavior{On: on, Play: play, Movement: "stop", clip: pack.clipIndex(play)}
	}
	pack.behaviors = []petBehavior{rule("roaming", "stretch"), rule("pane-enter", "eat-fish"), rule("land", "groom")}
	p.art.packs = petCatalog{pack}
	for _, event := range []string{"roaming", "pane-enter"} {
		seen := map[string]bool{}
		for range 200 {
			a := p.randomAction(event)
			if a.rule.Loop || (a.rule.On != event) {
				t.Fatalf("%s played %+v", event, a.rule)
			}
			seen[a.rule.Play] = true
		}
		if len(seen) != 3 {
			t.Fatalf("%s played only %v", event, seen)
		}
	}
	p.prefs.Enabled = true
	p.onPetEvent("pane-enter")
	if p.action == nil {
		t.Fatal("no action after a flight")
	}
}

func checkRoamingFrames(t *testing.T, m *Model) {
	t.Helper()
	m.pet.left = true
	m.pet.phase = 125 * time.Millisecond
	key := m.roamingFrame(petPosition{Rect: Rect{H: 5}})
	if key.frame != 1 || key.row != 1 {
		t.Fatal(key)
	}
	tile := m.pet.art.tile(key)
	at := tile.img.Bounds().Min
	if c := tile.img.NRGBAAt(at.X+petPixels-6, at.Y+7); c.R != 2 {
		t.Fatal("mirroring changed frame order", c)
	}
	m.pet.run = &petCrossing{}
	if key := m.roamingFrame(petPosition{}); key.frame != 0 || key.row != 5 {
		t.Fatal("crossing to another pane should fly", key)
	}
	m.pet.run, m.pet.fall = nil, &petFall{}
	if key := m.roamingFrame(petPosition{}); key.row != 3 {
		t.Fatal("fall pose", key)
	}
	m.pet.fall, m.pet.held = nil, &spot{}
	if key := m.roamingFrame(petPosition{}); key.frame != 0 || key.row != 5 {
		t.Fatal("drag pose should fly", key)
	}
}

func checkAnimationPreview(t *testing.T, m *Model, s *petSettings, pack petPack) {
	t.Helper()
	s.row = 4
	if view := strings.Join(s.view(m), "\n"); !strings.Contains(view, "1/7 · Walk") {
		t.Fatal("missing default walk label", view)
	}
	for range 4 {
		s.key(m, "right")
	}
	if view := strings.Join(s.view(m), "\n"); !strings.Contains(view, "5/7 · 꼬리 흔들기") {
		t.Fatal("missing pack action label", view)
	}
	s.playback.advance(pack.clips[s.pose], 1500*time.Millisecond, true) // 초당 4프레임으로 6장을 재생해 기존 680ms를 넘긴다.
	for _, graphics := range []bool{true, false} {
		k := s.previewFrame(graphics)
		if k.frame != 6 || k.row != 8 {
			t.Fatal(k)
		}
		k.row++
		tile := m.pet.art.tile(k)
		at := tile.img.Bounds().Min
		if c := tile.img.NRGBAAt(at.X+30, at.Y+7); c.R != 7 {
			t.Fatal("explicit left strip", c)
		}
	}
	for range 3 {
		s.key(m, "right")
	}
	if s.pose != 0 || s.playback != (petPlayback{}) {
		t.Fatal("preview did not wrap and restart")
	}
}

func triggerPetEvent(t *testing.T, m *Model, event string, advance func(time.Duration)) {
	t.Helper()
	p := &m.pet
	switch event {
	case "roaming":
		advance(time.Second - time.Millisecond)
		if p.action != nil {
			t.Fatal("early timer")
		}
		advance(time.Millisecond)
	case "pane-enter":
		m.startPetRun()
		advance(petRunTime)
	case "land":
		pane := m.petPane(p.pane)
		m.releasePet(spot{pane.X + 4, pane.Y + 1})
		if p.fall == nil {
			t.Fatal("expected a drop")
		}
		for i := 0; (p.fall != nil || p.landing != nil) && i < 200; i++ {
			advance(10 * time.Millisecond)
		}
	}
}

func checkStripSize(t *testing.T, p petPack, size int) {
	t.Helper()
	for row := range 2 {
		src, _, err := p.strip(row, 0)
		if err != nil || src.Bounds().Dy() != size {
			t.Fatalf("%d-pixel strip: %v", size, err)
		}
		art := petRenderer{packs: petCatalog{p}}
		for _, graphics := range []bool{false, true} {
			cfg := petFrameConfig{left: row == 1, position: placePet(0, 0, 5), graphics: graphics}
			tile := art.tile(cfg.key(0, 2))
			// 한 픽셀 표식은 텍스트 대체 블록을 채우기에 부족하다.
			if tile.img.Bounds().Dy() != size || graphics && len(tile.spans) == 0 {
				t.Fatalf("%d-pixel tile: %v, %d spans", size, tile.img.Bounds(), len(tile.spans))
			}
		}
	}
}

func checkCustomActions(t *testing.T, m *Model, s *petSettings, want []string, count int) {
	t.Helper()
	s.row = 4
	pack := m.pet.pack()
	if len(pack.clips) != len(want) || len(pack.behaviors) != count {
		t.Fatalf("loaded %d animations and %d behaviors", len(pack.clips), len(pack.behaviors))
	}
	for i, id := range want {
		if got := pack.clips[s.pose].id; got != id {
			t.Fatalf("preview %d: got %s, want %s", i, got, id)
		}
		if i >= 4 && pack.behaviors[i-4].clip != s.pose {
			t.Fatalf("behavior for %s points at a different clip", id)
		}
		s.key(m, "right")
	}
	if s.pose != 0 {
		t.Fatal("preview did not wrap")
	}
	s.key(m, "left")
	if s.pose != len(want)-1 {
		t.Fatal("previous did not wrap")
	}
}

func checkStripTransition(t *testing.T, p *petState, s *petSettings, clip petAnimation) {
	t.Helper()
	s.playback.advance(clip, 139*clip.step, true)
	for _, want := range []struct {
		frame, rightX, leftX int
		red                  uint8
	}{{139, 3, 7, 140}, {140, 11, 18, 1}} {
		k := s.previewFrame(true)
		if k.frame != want.frame {
			t.Fatal("preview frame", k.frame)
		}
		for _, x := range []int{want.rightX, want.leftX} {
			if c := p.art.tile(k).img.NRGBAAt(x, 7); c.R != want.red || c.A != 255 {
				t.Fatalf("frame %d row %d pixel %d: %v", k.frame, k.row, x, c)
			}
			k.row++
		}
		s.playback.advance(clip, clip.step, true)
	}
}
