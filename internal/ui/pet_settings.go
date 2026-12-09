package ui

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/state"
)

const petPreviewHeight = 5

func petDisplayName(p state.Pet, pack petPack) string {
	if p.Name != "" {
		return p.Name
	}
	if pack.id == "cat" {
		return "Mocha"
	}
	return pack.name
}

type petSettings struct {
	prefs           state.Pet
	row, kind, pose int
	playback        petPlayback
}

func (m *Model) refreshPetPacks() {
	m.pet.resetBehaviors()
	a := &m.pet.art
	a.packs, a.issues = discoverPets(petPackDir(m.statePath))
	a.rejected = nil
	a.clearFrames()
}

func (m *Model) openPetSettings() tea.Cmd {
	m.refreshPetPacks()
	p := m.pet.prefs
	return m.open(&petSettings{prefs: p, kind: m.pet.art.packs.index(p.Kind)})
}

func (s *petSettings) change(m *Model, delta int) {
	switch s.row {
	case 0:
		s.prefs.Enabled = !s.prefs.Enabled
	case 1:
		packs := m.pet.art.packs
		s.kind = (s.kind + delta + len(packs)) % len(packs)
		s.pose, s.playback = 0, petPlayback{}
		s.prefs.Kind = packs[s.kind].id
		s.prefs.Name = ""
	case 3:
		s.prefs.Paused = !s.prefs.Paused
	case 4:
		n := len(m.pet.art.packs[s.kind].clips)
		s.pose = (s.pose + delta + n) % n
		s.playback = petPlayback{}
	}
}

func (s *petSettings) save(m *Model) tea.Cmd {
	if s.prefs.Kind == "" {
		s.prefs.Kind = m.pet.art.packs[s.kind].id
	}
	s.prefs.Name = strings.TrimSpace(s.prefs.Name)
	if m.statePath != "" {
		if err := state.SavePet(m.statePath, s.prefs); err != nil {
			return m.toast(ToastErr, "Couldn't save pet settings", err.Error())
		}
	}
	m.pet.prefs = s.prefs
	m.pet.resetBehaviors()
	m.pet.run, m.pet.held, m.pet.fall, m.pet.age = nil, nil, nil, 0
	m.closeModal()
	return nil
}

func (s *petSettings) key(m *Model, k string) tea.Cmd {
	switch k {
	case "esc":
		m.closeModal()
	case "enter":
		return s.save(m)
	case "up":
		s.row = (s.row + 4) % 5
	case "down", "tab":
		s.row = (s.row + 1) % 5
	case "left":
		s.change(m, -1)
	case "right":
		s.change(m, 1)
	default:
		if s.row == 2 {
			if name, ok := editText(s.prefs.Name, k); ok {
				s.prefs.Name = petName(name)
			}
		} else if k == "space" {
			s.change(m, 1)
		}
	}
	return nil
}

func petName(s string) string {
	var out []rune
	for _, r := range s {
		if unicode.IsPrint(r) {
			out = append(out, r)
			if len(out) == 24 {
				break
			}
		}
	}
	return string(out)
}

func (s *petSettings) paste(_ *Model, text string) {
	if s.row == 2 {
		s.prefs.Name = petName(s.prefs.Name + text)
	}
}

func onOff(b bool) string {
	if b {
		return "On"
	}
	return "Off"
}

func (a petAnimation) displayName() string {
	if a.Label != "" {
		return a.Label
	}
	return strings.ToUpper(a.id[:1]) + strings.ReplaceAll(a.id[1:], "-", " ")
}

func (s *petSettings) previewFrame(graphics bool) petFrameKey {
	return petFrameKey{kind: s.kind, row: s.pose * 2, frame: s.playback.frame, height: petPreviewHeight, graphics: graphics}
}

func (s *petSettings) view(m *Model) []string {
	w := min(60, m.w-2)
	pack := m.pet.art.packs[s.kind]
	preview := m.pet.art.tile(s.previewFrame(m.img))
	name := s.prefs.Name
	if name == "" && s.row != 2 {
		name = petDisplayName(s.prefs, pack)
	}
	if s.row == 2 {
		name += "▏"
	}
	previewLabel := fmt.Sprintf("%d/%d · %s", s.pose+1, len(pack.clips), pack.clips[s.pose].displayName())
	values := []string{onOff(s.prefs.Enabled), pack.name, name, onOff(!s.prefs.Paused), previewLabel}
	labels := []string{"Enabled", "Companion", "Name", "Auto-roam", "Preview"}
	var body []string
	for i, value := range values {
		template := " " + fg(cMut).r(fit(labels[i], 10)) + " " + fg(cFg).r(value)
		line := fit(template, w-16)
		if s.row == i {
			line = paint(line, cSel)
		}
		body = append(body, line)
		m.hit(Rect{1, i + 1, w - 16, 1}, func(m *Model) tea.Cmd { s.row = i; s.change(m, 1); return nil })
	}
	save := button("enter", "Save", true)
	body = append(body, "", " "+save+" "+fg(cMut).r("↑↓ select  ←→ change"))
	m.hit(Rect{2, len(body), 12, 1}, func(m *Model) tea.Cmd { return s.save(m) })
	addNote := func(msg string) {
		for _, line := range strings.Split(ansi.Wrap(msg, w-4, ""), "\n") {
			body = append(body, " "+fg(cMut).r(line))
		}
	}
	if s.prefs.Kind != "" && s.prefs.Kind != pack.id {
		addNote(fmt.Sprintf("Pack %q is missing. Showing Cat.", s.prefs.Kind))
	} else if reason := m.pet.art.rejected[s.kind]; reason != "" {
		addNote("Showing Cat. " + pack.name + ": " + reason)
	}
	if issues := m.pet.art.issues; len(issues) > 0 {
		msg := issues[0]
		if len(issues) > 1 {
			msg += fmt.Sprintf(" (+%d more)", len(issues)-1)
		}
		addNote(msg)
	}
	if dir := petPackDir(m.statePath); dir != "" {
		addNote("Packs: " + dir)
	}
	rows := boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r("My pet"), fg(cMut).r("esc cancel"), "", body)
	r := Rect{w - 13, 1, petPreviewHeight * 2, petPreviewHeight}
	return drawPetSpans(rows, r, preview.spans)
}
