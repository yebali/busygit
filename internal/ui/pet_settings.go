package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/state"
)

const petPreviewHeight = 5

// 펫 설정의 각 행이다. 가져오기에는 직접 입력하거나 끌어 놓은 폴더를 사용한다.
const (
	petRows      = 6
	petImportRow = 5
)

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

	path    string   // 가져오기 행에 입력한 폴더
	matches []string // Tab으로 순회할 폴더
	match   int
	hint    string // Tab으로 찾은 결과
	note    string // 최근 가져오기 결과
	issue   string // 가져오지 못한 항목
	busy    bool   // 가져오기 진행 중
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
	if m.pet.prefs.Kind != s.prefs.Kind {
		m.pet.manualPane = false
	}
	m.pet.prefs = s.prefs
	m.pet.resetBehaviors()
	m.pet.run, m.pet.held, m.pet.fall, m.pet.stay = nil, nil, nil, 0
	m.closeModal()
	return nil
}

func (s *petSettings) key(m *Model, k string) tea.Cmd {
	if s.row == petImportRow {
		switch {
		case s.busy && (k == "enter" || k == "tab"):
			return nil
		case s.busy:
		case k == "enter" && strings.TrimSpace(s.path) != "":
			return s.importTyped(m)
		case k == "tab":
			s.complete()
			return nil
		default:
			if text, ok := editText(s.path, k); ok {
				s.path, s.matches, s.hint = text, nil, ""
				return nil
			}
		}
	}
	return s.navigate(m, k)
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

// paste 는 어느 행에서나 끌어 놓은 폴더를 가져온다. 나머지 텍스트는 이름이나 경로에 입력한다.
func (s *petSettings) paste(m *Model, text string) tea.Cmd {
	if s.busy {
		return nil
	}
	if paths := droppedPaths(text); paths != nil {
		s.row, s.path = petImportRow, printable(text)
		return s.startImport(m, paths)
	}
	switch {
	case s.row == 2:
		s.prefs.Name = petName(s.prefs.Name + text)
	case s.row == petImportRow:
		line, _, _ := strings.Cut(text, "\n")
		s.path, s.matches, s.hint = s.path+printable(line), nil, ""
	case strings.ContainsAny(text, `/\`):
		s.row, s.path = petImportRow, printable(text)
		s.note, s.issue = "", "Couldn't import: no folder at "+s.path
	}
	return nil
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(s))
}

func (s *petSettings) importTyped(m *Model) tea.Cmd {
	paths := droppedPaths(s.path)
	if paths == nil {
		paths = []string{typedPath(s.path)}
	}
	return s.startImport(m, paths)
}

func (s *petSettings) startImport(m *Model, paths []string) tea.Cmd {
	dir := petPackDir(m.statePath)
	if dir == "" {
		s.note, s.issue = "", "Couldn't import: busygit has no settings folder here"
		return nil
	}
	s.busy, s.note, s.issue, s.hint, s.matches = true, "", "", "", nil
	return petImportCmd(dir, paths)
}

// complete 는 Tab으로 폴더명이나 공통 접두어를 완성한 뒤 후보를 순회한다.
func (s *petSettings) complete() {
	if len(s.matches) > 1 && s.path == s.matches[s.match] {
		s.match = (s.match + 1) % len(s.matches)
		s.path = s.matches[s.match]
		return
	}
	matches := folderMatches(s.path)
	s.matches, s.match = nil, 0
	switch len(matches) {
	case 0:
		s.hint = "No folder starts with that"
	case 1:
		s.path = matches[0]
		switch n := petPackCount(s.path); n {
		case 0:
			s.hint = "No pet pack here. Tab lists the folders inside"
		case 1:
			s.hint = "A pet pack. Enter imports it"
		default:
			s.hint = fmt.Sprintf("%d pet packs. Enter imports them all", n)
		}
	default:
		s.matches = matches
		if p := commonPrefix(matches); len([]rune(p)) > len([]rune(s.path)) {
			s.path = p
		} else {
			s.path = matches[0]
		}
		var names []string
		for _, f := range matches[:min(len(matches), 6)] {
			name := filepath.Base(strings.TrimRight(f, petPathSeparators))
			if n := petPackCount(strings.TrimRight(f, petPathSeparators)); n > 0 {
				name += fmt.Sprintf(" (%s)", count(n, "pet"))
			}
			names = append(names, name)
		}
		if len(matches) > 6 {
			names = append(names, fmt.Sprintf("+%d more", len(matches)-6))
		}
		s.hint = strings.Join(names, " · ")
	}
}

// applyPetImport 는 가져온 결과를 표시하고 Enter로 저장할 수 있게 첫 팩을 선택한다.
func (m *Model) applyPetImport(msg petImported) tea.Cmd {
	cmd := m.showPetImport(msg)
	if len(msg.alerts) > 0 {
		return m.toast(ToastErr, msg.alerts...)
	}
	return cmd
}

func (m *Model) showPetImport(msg petImported) tea.Cmd {
	s, open := m.mod.(*petSettings)
	if msg.err != nil {
		if !open {
			return m.toast(ToastErr, "Couldn't import a pet", msg.err.Error())
		}
		s.busy, s.note, s.issue = false, "", "Couldn't import: "+msg.err.Error()
		return nil
	}
	var shown string
	if open {
		shown = m.pet.art.packs[s.kind].id
	}
	m.refreshPetPacks()
	packs := m.pet.art.packs

	var names []string
	first := -1
	for _, id := range msg.ids {
		if i := slices.IndexFunc(packs, func(p petPack) bool { return p.id == id }); i >= 0 {
			names = append(names, packs[i].name)
			if first < 0 {
				first = i
			}
		}
	}
	note := "Imported " + strings.Join(names, ", ")
	var issue string
	if len(msg.issues) > 0 {
		issue = "Skipped " + msg.issues[0]
		if len(msg.issues) > 1 {
			issue += fmt.Sprintf(" (+%d more)", len(msg.issues)-1)
		}
	}
	if !open {
		return m.toast(ToastOK, note)
	}
	s.kind = packs.index(shown) // 팩이 추가되면 목록 위치가 바뀔 수 있다.
	s.busy, s.path, s.note, s.issue = false, "", note, issue
	if first >= 0 {
		s.kind, s.row, s.pose, s.playback = first, 1, 0, petPlayback{}
		if s.prefs.Kind != packs[first].id {
			s.prefs.Kind, s.prefs.Name = packs[first].id, ""
		}
		s.prefs.Enabled = true
		s.note += ". Enter saves " + packs[first].name + " as your pet"
	}
	return nil
}

// tailFit 은 긴 경로에서 입력 중인 폴더가 있는 뒷부분을 남긴다.
func tailFit(s string, w int) string {
	if ansi.StringWidth(s) <= w {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && ansi.StringWidth(string(rs))+1 > w {
		rs = rs[1:]
	}
	return "…" + string(rs)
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

func (s *petSettings) previewTile(m *Model) *petTile {
	key := s.previewFrame(m.img)
	// 저장 전에도 선택 중인 팩의 배율을 쓰고, 좁은 화면에서는 입력란과 안내 공간을 남긴다.
	scale := m.pet.art.packs[s.kind].displayScale
	key.height = max(petPreviewHeight, min(petPreviewHeight*scale, (m.w-TooSmallW)/2, m.h-TooSmallH))
	return m.pet.art.tile(key)
}

func (s *petSettings) view(m *Model) []string {
	w := min(60, m.w-2)
	pack := m.pet.art.packs[s.kind]
	preview := s.previewTile(m)
	name := s.prefs.Name
	if name == "" && s.row != 2 {
		name = petDisplayName(s.prefs, pack)
	}
	if s.row == 2 {
		name += "▏"
	}
	previewLabel := fmt.Sprintf("%d/%d · %s", s.pose+1, len(pack.clips), pack.clips[s.pose].displayName())
	values := []string{onOff(s.prefs.Enabled), pack.name, name, onOff(!s.prefs.Paused), previewLabel}
	body := s.fields(m, w, preview.rows, values)
	addNote := func(msg, color string) {
		for _, line := range strings.Split(ansi.Wrap(msg, w-4, ""), "\n") {
			body = append(body, " "+fg(color).r(line))
		}
	}
	if s.row == petImportRow && s.hint != "" {
		addNote(s.hint, cMut)
	}
	importing := s.row == petImportRow && strings.TrimSpace(s.path) != ""
	act, keys := button("enter", "Save", true), "↑↓ select  ←→ change"
	if s.row == petImportRow {
		keys = "tab complete folder"
		if importing {
			act = button("enter", "Import", true)
		}
	}
	body = append(body, "", " "+act+" "+fg(cMut).r(keys))
	m.hit(Rect{2, len(body), 12, 1}, func(m *Model) tea.Cmd {
		if importing {
			return s.importTyped(m)
		}
		return s.save(m)
	})
	s.notes(m, pack, addNote)
	rows := boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r("My pet"), fg(cMut).r("esc cancel"), "", body)
	r := Rect{w - 3 - preview.columns, 1, preview.columns, preview.rows}
	return drawPetSpans(rows, r, preview.spans)
}

func (s *petSettings) navigate(m *Model, k string) tea.Cmd {
	switch k {
	case "esc":
		m.closeModal()
	case "enter":
		return s.save(m)
	case "up":
		s.row = (s.row + petRows - 1) % petRows
	case "down", "tab":
		s.row = (s.row + 1) % petRows
	case "left":
		s.change(m, -1)
	case "right":
		s.change(m, 1)
	default:
		switch {
		case s.row == 2:
			if name, ok := editText(s.prefs.Name, k); ok {
				s.prefs.Name = petName(name)
			}
		case k == "space":
			s.change(m, 1)
		case !s.busy && utf8.RuneCountInString(k) == 1:
			// 일부 터미널은 끌어 놓은 경로를 키 입력으로 보내므로 다른 행에서도 경로 입력을 시작한다.
			s.row, s.path, s.matches, s.hint = petImportRow, k, nil, ""
		}
	}
	return nil
}

func (s *petSettings) notes(m *Model, pack petPack, addNote func(string, string)) {
	if s.note != "" {
		addNote(s.note, cWt)
	}
	if s.issue != "" {
		addNote(s.issue, cErr)
	}
	if s.prefs.Kind != "" && s.prefs.Kind != pack.id {
		addNote(fmt.Sprintf("Pack %q is missing. Showing Cat.", s.prefs.Kind), cMut)
	} else if reason := m.pet.art.rejected[s.kind]; reason != "" {
		addNote("Showing Cat. "+pack.name+": "+reason, cMut)
	}
	if issues := m.pet.art.issues; len(issues) > 0 {
		msg := issues[0]
		if len(issues) > 1 {
			msg += fmt.Sprintf(" (+%d more)", len(issues)-1)
		}
		addNote(msg, cMut)
	}
	if dir := petPackDir(m.statePath); dir != "" {
		addNote("Packs: "+dir, cMut)
	}
}

func (s *petSettings) fields(m *Model, w, previewHeight int, values []string) []string {
	labels := []string{"Enabled", "Companion", "Name", "Auto-roam", "Preview", "Import"}
	var body []string
	for i, label := range labels {
		width := w - 6 - 2*previewHeight
		if i == petImportRow {
			for len(body) < previewHeight {
				body = append(body, "")
			}
			width = w - 3
		}
		var value string
		switch {
		case i < petImportRow:
			value = fg(cFg).r(values[i])
		case s.busy:
			value = fg(cFg).r("Importing…")
		case s.path != "" && s.row == i:
			value = fg(cFg).r(tailFit(s.path, width-13) + "▏")
		case s.path != "":
			value = fg(cFg).r(tailFit(s.path, width-12))
		case s.row == i:
			value = fg(cFg).r("▏") + fg(cDim).r("Type a folder, or drop one on this window")
		default:
			value = fg(cDim).r("Type a folder, or drop one on this window")
		}
		line := fit(" "+fg(cMut).r(fit(label, 10))+" "+value, width)
		if s.row == i {
			line = paint(line, cSel)
		}
		body = append(body, line)
		m.hit(Rect{1, len(body), width, 1}, func(m *Model) tea.Cmd { s.row = i; s.change(m, 1); return nil })
	}
	return body
}
