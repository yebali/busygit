package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func blank(w, h int) []string {
	out := make([]string, max(h, 0))
	line := strings.Repeat(" ", max(w, 0))
	for i := range out {
		out[i] = line
	}
	return out
}

// box 는 각 줄이 정확히 r.W칸인 테두리 창이다. 제목 앞에 바로 가기 숫자 n을 표시한다.
func box(r Rect, n int, title, hint, foot string, focus bool, body []string) []string {
	return boxp(r, n, fg(cFg).bold().r(title), hint, foot, focus, body)
}

// boxp 는 이미 색을 입힌 제목으로 창을 그린다.
func boxp(r Rect, n int, title, hint, foot string, focus bool, body []string) []string {
	bc, head := cLine, fg(cDim).r(strconv.Itoa(n))+" "
	if focus {
		bc, head = cFocus, fg(cKey).r("●")+" "+fg(cKey).bold().r(strconv.Itoa(n))+" "
	}
	return boxc(r, bc, head+title, hint, foot, body)
}

// boxc 는 테두리 색과 이미 색을 입힌 제목을 받아 창을 그린다.
func boxc(r Rect, bc, title, hint, foot string, body []string) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	b := fg(bc)
	edge := func(l, rgt, left, right string) string {
		in := r.W - 2
		left = ansi.Truncate(left, max(in-3, 0), "…") // 앞에 "─ "를, 뒤에 공백을 붙인다.
		if left != "" {
			left = b.r("─ ") + left + " "
		}
		lw := ansi.StringWidth(left)
		if right != "" && lw+ansi.StringWidth(right)+3 <= in {
			right = " " + right + b.r(" ─")
		} else {
			right = ""
		}
		fill := in - lw - ansi.StringWidth(right)
		return b.r(l) + left + b.r(strings.Repeat("─", max(fill, 0))) + right + b.r(rgt)
	}
	out := make([]string, 0, r.H)
	out = append(out, edge("╭", "╮", title, hint))
	side := b.r("│")
	for i := 0; i < r.H-2; i++ {
		s := ""
		if i < len(body) {
			s = body[i]
		}
		out = append(out, side+fit(s, r.W-2)+side)
	}
	return append(out, edge("╰", "╯", foot, ""))
}

// overlay 는 줄 너비를 유지하며 base의 (x,y)에 top을 덧그린다.
func overlay(base, top []string, x, y int) []string {
	out := append([]string(nil), base...)
	for i, t := range top {
		row := y + i
		if row < 0 || row >= len(out) {
			continue
		}
		line := out[row]
		bw := ansi.StringWidth(line)
		if x >= bw {
			continue
		}
		t = ansi.Truncate(t, bw-max(x, 0), "")
		tw := ansi.StringWidth(t)
		left := ansi.Truncate(line, max(x, 0), "")
		left += strings.Repeat(" ", max(x-ansi.StringWidth(left), 0))
		// TruncateLeft가 경계에 걸친 넓은 문자를 남기므로 한 칸 더 잘라낸다.
		right := ansi.TruncateLeft(line, x+tw, "")
		for k := x + tw + 1; ansi.StringWidth(right) > bw-ansi.StringWidth(left)-tw && k <= bw; k++ {
			right = ansi.TruncateLeft(line, k, "")
		}
		gap := bw - ansi.StringWidth(left) - tw - ansi.StringWidth(right)
		out[row] = left + reset + t + reset + strings.Repeat(" ", max(gap, 0)) + right
	}
	return out
}

func ago(now, t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

type keyHint struct{ k, label string }

// paneNames 는 왼쪽 키로 돌아갈 창의 이름을 안내에 제공한다.
var paneNames = map[Focus]string{FocusTree: "branches", FocusGraph: "commits", FocusFiles: "files"}

// keyHints 는 초점 창의 주요 키를 사용 빈도순으로 나열한다. 폭이 부족하면 뒤부터 생략한다.
func (m *Model) keyHints() []keyHint {
	if m.searchingFiles() != nil {
		return []keyHint{{"", "↑↓ prev·next"}, {"enter", "select"}, {"esc", "cancel"}}
	}
	var pane []keyHint
	switch m.focus {
	case FocusWD:
		pane = []keyHint{{"", "↓ branches"}, {"enter", "open project"}, {"t", "new tab"}, {"{ }", "switch tab"}, {"x", "close tab"}}
	case FocusTree:
		if m.tagView {
			pane = []keyHint{{"", "↑↓→ move"}, {"[ ]", "branches"}, {"/", "search"}, {"c", "copy name"}, {"f", "fetch"}}
			break
		}
		pane = []keyHint{{"", "↑↓→ move"}, {"enter", "files"}, {"space", "checkout"}, {"[ ]", "tags"}, {"/", "search"}, {"f", "fetch"}, {"p", "pull"}, {"P", "push"},
			{"b", "new branch"}, {"w", "worktree"}, {"d", "delete"}, {"r", "rebase"}, {"m", "merge"}, {"B", "change base"}, {"c", "copy name"}, {"y", "copy path"}}
	case FocusGraph: // 브랜치 키는 커서가 마지막으로 닿은 이름표의 브랜치에 적용한다.
		pane = []keyHint{{"", "↑↓ move  ← branches"}, {"enter", "files"}, {"c", "copy ID"}, {"space", "checkout"}, {"b", "new branch"}, {"w", "worktree"}, {"r", "rebase"}, {"m", "merge"}, {"f", "fetch"}}
		if m.searchTarget() == FocusDTree {
			pane = slices.Insert(pane, 3, keyHint{"/", "search files"})
		}
	case FocusFiles, FocusDTree:
		v := m.listOf(m.focus)
		pane = []keyHint{{"", "↑↓ move  ← " + paneNames[v.back]}, {"enter", "diff"}}
		switch {
		case v.l.dir != "" && v.l.fold[v.l.dir]:
			pane[1].label = "open folder"
		case v.l.dir != "":
			pane[1].label = "fold folder"
		}
		pane = append(pane, keyHint{"/", "search"})
		if v.src.Hash == "" {
			pane = append(pane, keyHint{"space", "mark"}, keyHint{"a", "mark all"}, keyHint{"s", "stage"}, keyHint{"u", "unstage"}, keyHint{"d", "discard"})
		}
	case FocusDiff:
		pane = []keyHint{{"", "↑↓ scroll  ← files"}, {"/", "search files"}}
	}
	if m.vimOn() {
		pane = vimHints(pane, m.focus == FocusFiles || m.focus == FocusDTree)
	}
	return slices.Concat([]keyHint{{":", "commands"}, {"?", "all keys"}}, pane, []keyHint{{"q", "quit"}})
}

func (m *Model) renderKeys(y, w int) string {
	var b strings.Builder
	x, full := 0, w
	ind := m.vimIndicator()
	if ind != "" { // 오른쪽 끝의 표시를 유지하고 키 안내를 줄인다.
		w = max(w-len(ind)-2, 0)
	}
	for i, h := range m.keyHints() {
		var s string
		switch h.k {
		case ":":
			s = sty{bg: cBg2}.r(" " + fg(cKey).bold().on(cBg2).r(":") + sty{bg: cBg2}.r(" commands ") + fg(cMut).on(cBg2).r("(ctrl+p)") + sty{bg: cBg2}.r(" "))
		case "":
			s = fg(cMut).r(h.label)
		default:
			s = fg(cKey).bold().r(h.k) + fg(cMut).r(" "+h.label)
		}
		sw := ansi.StringWidth(s)
		sep := 0
		if i > 0 {
			sep = 2
		}
		if x+sep+sw > w {
			break
		}
		b.WriteString(strings.Repeat(" ", sep))
		x += sep
		if h.k != "" {
			k := h.k
			switch k {
			case ":":
				k = "ctrl+p"
			case "[ ]":
				k = "]"
			case "{ }":
				k = "}"
			case "dd", "yy":
				k = k[:1]
			}
			m.hit(Rect{x, y, sw, 1}, func(m *Model) tea.Cmd { return m.press(k) })
		}
		b.WriteString(s)
		x += sw
	}
	if ind == "" {
		return fit(b.String(), w)
	}
	return fit(b.String(), w) + strings.Repeat(" ", max(full-w-len(ind), 0)) + fg(cKey).bold().r(ind)
}

var chipStyle = map[ToastKind]struct{ c, ic string }{ToastOK: {cWt, "✓"}, ToastTip: {cKey, "›"}}

// spot 은 화면의 한 칸이다.
type spot struct{ x, y int }

// anchorAt 은 초점 창의 선택 행에서 알림을 붙일 이름 끝 위치를 기록한다.
func (m *Model) anchorAt(f Focus, sel bool, x, y int) {
	if sel && m.focus == f {
		m.anchor = &spot{x, y}
	}
}

// renderToast 는 선택 행의 이름 뒤나 오른쪽 아래에 키를 받지 않는 알림을 그린다. 오류는 별도 창에 표시한다.
func (m *Model) renderToast(screen []string) []string {
	if m.t == nil {
		return screen
	}
	tt := chipStyle[m.t.kind]
	var plain []string
	for _, l := range m.t.lines {
		plain = append(plain, ansi.Strip(l))
	}
	text := tt.ic + " " + strings.Join(plain, " · ")
	lines := strings.Split(ansi.Wrap(text, max(m.w-4, 10), ""), "\n")
	cw := 0
	for _, l := range lines {
		cw = max(cw, ansi.StringWidth(l)+2)
	}
	at := spot{m.w - cw - 1, m.h - 1 - len(lines)} // 붙일 행이 없으면 키 안내 위에 놓는다.
	if a := m.anchor; a != nil && m.mod == nil {
		at = spot{max(min(a.x+1, m.w-1-cw), 0), min(a.y, m.h-1-len(lines))}
	}
	chip := fg(cInk).bold().on(tt.c)
	var out []string
	for _, l := range lines {
		out = append(out, chip.r(" "+fit(l, cw-2)+" "))
	}
	m.hit(Rect{at.x, at.y, cw, len(out)}, func(m *Model) tea.Cmd { m.t = nil; return nil })
	return overlay(screen, out, at.x, at.y)
}
