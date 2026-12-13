package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// searchTarget 은 커밋을 고른 직후에도 5번의 파일 트리에서 검색을 시작하도록 한다.
func (m *Model) searchTarget() Focus {
	switch m.focus {
	case FocusFiles:
		return FocusFiles
	case FocusGraph:
		if c := m.commit(m.gCursor); c != nil && c.WIP == "" {
			return FocusDTree
		}
	case FocusDTree, FocusDiff:
		if m.diffOnly() {
			return FocusFiles
		}
		return FocusDTree
	}
	return FocusTree
}

func (m *Model) searchingFiles() *fileList {
	if m.wt.search != nil {
		return &m.wt
	}
	if m.pick.search != nil {
		return &m.pick
	}
	return nil
}

// fileSearch 는 검색을 시작한 위치와 접힘을 보관한다. hits는 접힘과 무관한 파일 순서다.
type fileSearch struct {
	before    diffView
	from      Focus
	key       string
	q         string
	hits      []int
	at        int
	path, dir string
	fi, top   int
	resized   bool
	fold      map[string]bool
}

func (l *fileList) resize(oldHeight, height int) {
	if oldHeight == height {
		return
	}
	l.follow = true
	if l.search != nil {
		l.search.resized = true
	}
}

func (l *fileList) startSearch(key string, from Focus) {
	s := &fileSearch{key: key, from: from, dir: l.dir, fi: l.fi, top: l.top, fold: l.fold}
	if len(l.files) > 0 {
		s.path = l.files[l.fi].Path
	}
	l.search, l.follow = s, true
}

func (l *fileList) acceptSearch() bool {
	if l.search == nil || len(l.search.hits) == 0 {
		return false
	}
	l.lastSearch, l.search, l.follow = l.search.q, nil, true
	return true
}

func (m *Model) fileSearchKey(l *fileList, k string) bool {
	s := l.search
	switch k {
	case "esc", "enter":
		if k == "enter" && l.acceptSearch() {
			return true
		}
		l.cancelSearch()
		v := m.listOf(m.focus)
		if f, ok := l.cur(v.src); ok && s.before.diffKey == v.src.Key+"\x00"+f.Path && s.before.diffGen == srcGen(m, v.src) {
			m.diffView = s.before
		}
		m.focus = s.from
	case "up", "down":
		if n := len(s.hits); n > 0 {
			step := 1
			if k == "up" {
				step = -1
			}
			s.at = (s.at + step + n) % n
			l.previewHit()
		}
	case "left", "right", "tab":
		l.cancelSearch()
		return false
	default:
		if q, ok := editText(s.q, k); ok {
			l.updateSearch(q, "")
		}
	}
	return true
}

func (l *fileList) pasteSearch(text string) {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	l.updateSearch(l.search.q+text, "")
}

func (l *fileList) cancelSearch() {
	if l.search != nil {
		l.restoreCursor()
		l.search = nil
	}
}

func (l *fileList) restoreCursor() {
	s := l.search
	l.fold, l.top, l.follow = s.fold, s.top, s.resized
	l.fi, l.dir = s.fi, s.dir
	if l.fi >= len(l.files) || l.files[l.fi].Path != s.path {
		for i, f := range l.files {
			if f.Path == s.path {
				l.fi = i
				break
			}
		}
		l.follow = true
	}
	l.fix()
}

func (l *fileList) searchHits(q string) []int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	var hits []int
	for i, f := range l.files {
		if strings.Contains(strings.ToLower(f.Path), q) {
			hits = append(hits, i)
		}
	}
	return hits
}

// updateSearch 는 입력 시 첫 결과를, 목록 갱신 시 기존 경로가 남아 있으면 그 파일을 보여 준다.
func (l *fileList) updateSearch(q, keep string) {
	s := l.search
	s.q = q
	if s.key != l.key {
		return
	}
	s.hits, s.at = l.searchHits(q), 0
	if len(s.hits) == 0 {
		l.restoreCursor()
		return
	}
	if keep != "" {
		for i, fi := range s.hits {
			if l.files[fi].Path == keep {
				s.at = i
				break
			}
		}
	}
	l.previewHit()
}

func (l *fileList) previewHit() {
	s := l.search
	l.fold = maps.Clone(s.fold)
	l.revealFile(s.hits[s.at])
}

func (l *fileList) revealFile(fi int) {
	l.fi, l.dir, l.follow = fi, "", true
	for dir := range l.fold {
		if strings.HasPrefix(l.files[fi].Path, dir) {
			delete(l.fold, dir)
		}
	}
}

func (l *fileList) repeatSearch(step int) bool {
	hits := l.searchHits(l.lastSearch)
	if len(hits) == 0 {
		return false
	}
	pos := l.fi
	if l.dir != "" {
		for _, row := range l.rows {
			if row.Path == l.dir {
				pos = row.Lo
				break
			}
		}
	} else if step > 0 {
		pos++
	}
	i, _ := slices.BinarySearch(hits, pos)
	if step < 0 {
		i--
	}
	l.revealFile(hits[(i+len(hits))%len(hits)])
	return true
}

func (s *fileSearch) line(w int) string {
	q := s.q
	var right string
	switch {
	case len(s.hits) > 0:
		right = fg(cMut).r(fmt.Sprintf("%d/%d", s.at+1, len(s.hits)))
	case strings.TrimSpace(q) != "":
		right = fg(cErr).r("No file matches '" + strings.TrimSpace(q) + "'")
		if ansi.StringWidth(right)+ansi.StringWidth(q)+5 > w {
			right = fg(cErr).r("0/0")
		}
	}
	room := max(w-5-ansi.StringWidth(right), 1)
	if n := ansi.StringWidth(q); n > room {
		q = ansi.TruncateLeft(q, n-room+1, "…")
	}
	left := " " + fg(cKey).bold().r("/") + " " + q + fg(cKey).r("▏")
	return fit(left, w-ansi.StringWidth(right)) + right
}

// rowMatch 는 전체 경로의 일치 구간 중 현재 행에 표시되는 부분만 돌려준다.
// 폴더 경로는 모든 하위 파일에서 같으므로 첫 일치 파일만 확인하면 된다.
func (l *fileList) rowMatch(row fileRow) matchSpan {
	s := l.search
	if s == nil || len(s.hits) == 0 {
		return matchSpan{}
	}
	fi := row.F
	if fi < 0 {
		i, _ := slices.BinarySearch(s.hits, row.Lo)
		if i == len(s.hits) || s.hits[i] >= row.Hi {
			return matchSpan{}
		}
		fi = s.hits[i]
	}
	path := l.files[fi].Path
	prefix := path[:strings.LastIndex(path, "/")+1]
	if row.F < 0 {
		prefix = strings.TrimSuffix(row.Path, row.Dir)
	}
	h := findSpan(path, s.q)
	offset := utf8.RuneCountInString(prefix)
	return matchSpan{h.start - offset, h.end - offset}
}
