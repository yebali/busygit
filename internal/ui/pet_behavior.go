package ui

import (
	"math/rand/v2"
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
	p.waits = nil
}

func (r petBehavior) delay() time.Duration {
	low, high := r.EverySeconds[0], r.EverySeconds[1]
	return time.Duration(low+rand.IntN(high-low+1)) * time.Second
}

// Roaming delays count only ordinary walking time, across pane crossings.
func (p *petState) nextRoaming(rules []petBehavior, dt time.Duration) (time.Duration, int) {
	if len(rules) == 0 {
		return dt, -1
	}
	if p.waits == nil {
		p.waits = make([]time.Duration, len(rules))
		for i, r := range rules {
			if r.On == "roaming" {
				p.waits[i] = r.delay()
			}
		}
	}
	due := -1
	for i, r := range rules {
		if r.On == "roaming" && p.waits[i] <= dt {
			dt, due = p.waits[i], i
		}
	}
	for i, r := range rules {
		if r.On == "roaming" {
			p.waits[i] -= dt
		}
	}
	if due >= 0 {
		p.waits[due] = rules[due].delay()
	}
	return dt, due
}

func (p *petState) onPetEvent(event string) {
	if p.prefs.Paused || p.art.rejected[p.art.packs.index(p.prefs.Kind)] != "" {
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
