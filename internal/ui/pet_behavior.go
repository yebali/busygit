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
	elapsed time.Duration // time within this frame
}

func (p *petState) pack() petPack { return p.art.packs[p.art.packs.index(p.prefs.Kind)] }

func (p *petState) resetBehaviors() {
	p.action = nil
	p.landing = nil
	p.wait = 0
}

func (r petBehavior) delay() time.Duration {
	low, high := r.EverySeconds[0], r.EverySeconds[1]
	return time.Duration(low+rand.IntN(high-low+1)) * time.Second
}

// Roaming delays count only ordinary walking time, across pane crossings. One timer serves every roaming rule, so randomAction makes each animation
// as frequent as the others; split by the number of rules, it fires about as often as one timer per rule did together.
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
	next := func() time.Duration { return roam[rand.IntN(len(roam))].delay() / time.Duration(len(roam)) }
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

// randomAction plays one of the animations the pack's behaviors use, each as likely as the others: as event's rule for it plays it, or else once, standing still.
func (p *petState) randomAction(event string) *petAction {
	pack := p.pack()
	var clips []int
	for _, r := range pack.behaviors {
		if !slices.Contains(clips, r.clip) {
			clips = append(clips, r.clip)
		}
	}
	clip := clips[rand.IntN(len(clips))]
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
	if event == "pane-enter" { // a pack that acts after a flight picks any of its animations
		if slices.ContainsFunc(p.pack().behaviors, func(r petBehavior) bool { return r.On == event }) {
			p.action = p.randomAction(event)
		}
		return
	}
	// Choose one matching behavior per event.
	var matches int
	for _, r := range p.pack().behaviors {
		if r.On == event {
			matches++
			if rand.IntN(matches) == 0 {
				p.action = &petAction{rule: r}
			}
		}
	}
}

// Track time within the current frame so the total playtime can exceed a
// time.Duration. Return unspent time when a one-shot ends partway into a tick.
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
