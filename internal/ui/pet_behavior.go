package ui

import (
	"math/rand/v2"
	"slices"
	"time"
)

type petAction struct {
	rule petBehavior
	petPlayback
}

type petPlayback struct {
	frame   int
	elapsed time.Duration // 현재 프레임에서 흐른 시간
}

func (p *petState) pack() petPack { return p.art.packs[p.art.packs.index(p.prefs.Kind)] }

func (p *petState) resetBehaviors() {
	p.action = nil
	p.landing = nil
	p.wait = 0
}

func (r petBehavior) delay() time.Duration {
	low, high := r.EverySeconds[0], r.EverySeconds[1]
	return time.Duration(low+petChoice(high-low+1)) * time.Second
}

// nextRoaming 은 창을 이동해도 실제 걸은 시간만 센다. 공통 타이머의 지연을 규칙 수로 나눠 전체 빈도를 유지한다.
func (p *petState) nextRoaming(rules []petBehavior, dt time.Duration) (time.Duration, bool) {
	var roam []petBehavior
	for _, r := range rules {
		if r.On == "roaming" {
			roam = append(roam, r)
		}
	}
	if len(roam) == 0 {
		return dt, false
	}
	next := func() time.Duration { return roam[petChoice(len(roam))].delay() / time.Duration(len(roam)) }
	if p.wait == 0 {
		p.wait = next()
	}
	if p.wait > dt {
		p.wait -= dt
		return dt, false
	}
	dt, p.wait = p.wait, next()
	return dt, true
}

// randomAction 은 규칙에 쓰인 애니메이션을 같은 확률로 고른다. 해당 이벤트의 규칙이 없으면 제자리에서 한 번 재생한다.
func (p *petState) randomAction(event string) *petAction {
	pack := p.pack()
	var clips []int
	for _, r := range pack.behaviors {
		if !slices.Contains(clips, r.clip) {
			clips = append(clips, r.clip)
		}
	}
	clip := clips[petChoice(len(clips))]
	rule := petBehavior{On: event, Play: pack.clips[clip].id, Movement: "stop", clip: clip}
	if i := slices.IndexFunc(pack.behaviors, func(r petBehavior) bool { return r.On == event && r.clip == clip }); i >= 0 {
		rule = pack.behaviors[i]
	}
	return &petAction{rule: rule}
}

func (p *petState) onPetEvent(event string) {
	if p.prefs.Paused || p.art.rejected[p.art.packs.index(p.prefs.Kind)] != "" {
		return
	}
	if event == "pane-enter" { // 비행 후 동작하는 팩은 모든 애니메이션에서 고른다.
		if slices.ContainsFunc(p.pack().behaviors, func(r petBehavior) bool { return r.On == event }) {
			p.action = p.randomAction(event)
		}
		return
	}
	// 이벤트마다 일치하는 동작 하나를 고른다.
	var matches int
	for _, r := range p.pack().behaviors {
		if r.On == event {
			matches++
			if petChoice(matches) == 0 {
				p.action = &petAction{rule: r}
			}
		}
	}
}

// advance 는 전체 재생 시간이 time.Duration을 넘어도 되도록 프레임별 시간을 추적한다. 한 번 재생이 끝나면 남은 시간을 돌려준다.
func (p *petPlayback) advance(clip petAnimation, dt time.Duration, loop bool) (left time.Duration, finished bool) {
	for dt > 0 {
		remaining := clip.step - p.elapsed
		if dt < remaining {
			p.elapsed += dt
			break
		}
		dt -= remaining
		p.elapsed = 0
		p.frame++
		if p.frame == clip.frames {
			p.frame = 0
			if !loop {
				return dt, true
			}
		}
	}
	return 0, false
}

func (m *Model) advancePetAction(pack petPack, dt time.Duration) time.Duration {
	action := m.pet.action
	left, finished := action.advance(pack.clips[action.rule.clip], dt, action.rule.Loop)
	if finished {
		m.pet.action = nil
	}
	if action.rule.Movement == "continue" {
		m.walkPet(dt - left)
	}
	return dt - left
}

func petChoice(n int) int {
	return rand.IntN(n) //nolint:gosec // G404 펫 동작과 재생 시점만 고른다.
}
