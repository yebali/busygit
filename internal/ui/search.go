package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type searchState struct{ q string }

// editText applies one key to the input line. It returns false if the key is not a character.
func editText(s, k string) (string, bool) {
	switch k {
	case "backspace":
		r := []rune(s)
		if len(r) > 0 {
			r = r[:len(r)-1]
		}
		return string(r), true
	case "space":
		return s + " ", true
	}
	if utf8.RuneCountInString(k) == 1 {
		return s + k, true
	}
	return s, false
}

// searchHits is the rows (ids) in tree order whose branch or tag name contains the search term.
func (m *Model) searchHits() []string {
	if m.search == nil {
		return nil
	}
	return m.hitsFor(m.search.q)
}

// hitsFor is searchHits for the term q (also the last search, for vim's n and N).
func (m *Model) hitsFor(q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	var out []string
	for _, r := range m.treeRows() {
		if r.B == nil && r.T == nil {
			continue
		}
		if strings.Contains(strings.ToLower(strings.TrimPrefix(r.id(), tagPrefix)), q) {
			out = append(out, r.id())
		}
	}
	return out
}

func (m *Model) jumpHit(hs []string, step int) {
	if len(hs) == 0 {
		return
	}
	i := -1
	for j, h := range hs {
		if h == m.sel {
			i = j
		}
	}
	switch {
	case i < 0:
		i = 0
	default:
		i = (i + step + len(hs)) % len(hs)
	}
	m.choose(hs[i])
}

func (m *Model) repeatSearch(step int) {
	target := m.searchTarget()
	if target == FocusTree {
		m.jumpHit(m.hitsFor(m.lastSearch), step)
		return
	}
	m.endRange()
	v := m.listOf(target)
	if v.src.Key == v.l.key && v.l.repeatSearch(step) {
		m.focus = target
	}
}

func (m *Model) startSearch() tea.Cmd {
	if target := m.searchTarget(); target != FocusTree {
		from := m.focus
		if cmd := m.toList(target); m.focus != target {
			return cmd
		}
		m.endRange()
		v := m.listOf(target)
		v.l.startSearch(v.src.Key, from)
		v.l.search.before = m.diffView
		return nil
	}
	m.search = &searchState{}
	m.focus = FocusTree
	return nil
}

// searchKey is the key handling while the search line is open.
func (m *Model) searchKey(k string) (tea.Cmd, bool) {
	switch k {
	case "enter":
		m.lastSearch, m.search = m.search.q, nil
		return nil, true
	case "esc":
		m.search = nil
		return nil, true
	case "up":
		m.jumpHit(m.searchHits(), -1)
		return nil, true
	case "down":
		m.jumpHit(m.searchHits(), 1)
		return nil, true
	}
	q, ok := editText(m.search.q, k)
	if !ok {
		return nil, false
	}
	m.search.q = q
	if hs := m.searchHits(); len(hs) > 0 {
		m.choose(hs[0])
	}
	return nil, true
}

// highlight underlines the matched part of the name while searching.
func (m *Model) highlight(name string, s sty) string {
	if m.search == nil {
		return s.r(name)
	}
	u := s
	u.fg = cKey
	return findSpan(name, m.search.q).paint(name, s, u.bold().under())
}

type matchSpan struct{ start, end int }

func findSpan(name, q string) matchSpan {
	q = strings.TrimSpace(q)
	lower := strings.ToLower(name)
	i := strings.Index(lower, strings.ToLower(q))
	if q == "" || i < 0 {
		return matchSpan{}
	}
	// 소문자로 바꿀 때 UTF-8 바이트 수가 달라지는 문자도 원문 위치에 표시한다.
	start := utf8.RuneCountInString(lower[:i])
	return matchSpan{start, start + utf8.RuneCountInString(q)}
}

func (h matchSpan) paint(name string, base, highlight sty) string {
	if h.end <= 0 {
		return base.r(name)
	}
	runes := []rune(name)
	start, end := max(h.start, 0), min(h.end, len(runes))
	if start >= end {
		return base.r(name)
	}
	return base.r(string(runes[:start])) + highlight.r(string(runes[start:end])) + base.r(string(runes[end:]))
}

func (m *Model) searchLine(w int) string {
	q := m.search.q
	left := fg(cKey).bold().r("/") + " " + q + fg(cKey).r("▏")
	var right string
	hs := m.searchHits()
	switch {
	case strings.TrimSpace(q) == "":
		right = fg(cMut).r("enter close  esc clear")
	case len(hs) == 0:
		noun := "branch"
		if m.tagView {
			noun = "tag"
		}
		right = fg(cErr).r(fmt.Sprintf("No %s matches '%s'", noun, strings.TrimSpace(q))) + fg(cMut).r("  esc clear")
	default:
		at := "–"
		for i, h := range hs {
			if h == m.sel {
				at = fmt.Sprint(i + 1)
			}
		}
		right = fg(cMut).r(fmt.Sprintf("%s/%d  ↑↓ prev·next  enter close  esc clear", at, len(hs)))
	}
	gap := w - 1 - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return fit(" "+left+" "+right, w)
	}
	return " " + left + strings.Repeat(" ", gap) + right
}
