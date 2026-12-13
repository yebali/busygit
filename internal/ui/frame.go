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
	for i := range out {
		out[i] = strings.Repeat(" ", max(w, 0))
	}
	return out
}

// box is a bordered box. Each line is exactly r.W columns. n is the number key that jumps straight to that pane, shown before the title.
func box(r Rect, n int, title, hint, foot string, focus bool, body []string) []string {
	return boxp(r, n, fg(cFg).bold().r(title), hint, foot, focus, body)
}

// boxp is box with an already-painted title.
func boxp(r Rect, n int, title, hint, foot string, focus bool, body []string) []string {
	bc, head := cLine, fg(cDim).r(strconv.Itoa(n))+" "
	if focus {
		bc, head = cFocus, fg(cKey).r("●")+" "+fg(cKey).bold().r(strconv.Itoa(n))+" "
	}
	return boxc(r, bc, head+title, hint, foot, body)
}

// boxc is a box that takes a border color and an already-painted title.
func boxc(r Rect, bc, title, hint, foot string, body []string) []string {
	if r.W < 4 || r.H < 2 {
		return blank(r.W, r.H)
	}
	b := fg(bc)
	edge := func(l, rgt, left, right string) string {
		in := r.W - 2
		left = ansi.Truncate(left, max(in-3, 0), "…") // "─ " and " " are attached before and after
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
	for i := 0; i < r.H-2; i++ {
		s := ""
		if i < len(body) {
			s = body[i]
		}
		out = append(out, b.r("│")+fit(s, r.W-2)+b.r("│"))
	}
	return append(out, edge("╰", "╯", foot, ""))
}

// overlay overlays top at (x,y) of base. Line width stays the same.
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
		// a wide character straddling the edge is left by TruncateLeft, so cut one more column to erase it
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

// paneNames names the panes a list's ← goes back to, for the key hints.
var paneNames = map[Focus]string{FocusTree: "branches", FocusGraph: "commits", FocusFiles: "files"}

// keyHints is the key-hint line for the focused pane: its main keys, most used first, between : and ? (which lead to every key) and q.
// When width runs short, entries are dropped from the end.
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
			pane = []keyHint{{"", "↑↓→ move"}, {"[ ]", "branches"}, {"/", "search"}, {"f", "fetch"}}
			break
		}
		pane = []keyHint{{"", "↑↓→ move"}, {"enter", "files"}, {"space", "checkout"}, {"[ ]", "tags"}, {"/", "search"}, {"f", "fetch"}, {"p", "pull"}, {"P", "push"},
			{"b", "new branch"}, {"w", "worktree"}, {"d", "delete"}, {"r", "rebase"}, {"m", "merge"}, {"B", "change base"}, {"y", "copy path"}}
	case FocusGraph: // branch keys act on the branch whose chip the cursor last landed on
		pane = []keyHint{{"", "↑↓ move  ← branches"}, {"enter", "files"}, {"space", "checkout"}, {"b", "new branch"}, {"w", "worktree"}, {"r", "rebase"}, {"m", "merge"}, {"f", "fetch"}}
		if m.searchTarget() == FocusDTree {
			pane = slices.Insert(pane, 2, keyHint{"/", "search files"})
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
	if ind != "" { // the indicator keeps its place at the right end; hints give way
		w = max(w-len(ind)-2, 0)
	}
	for i, h := range m.keyHints() {
		var s string
		switch {
		case h.k == ":":
			s = sty{bg: cBg2}.r(" " + fg(cKey).bold().on(cBg2).r(":") + sty{bg: cBg2}.r(" commands ") + fg(cMut).on(cBg2).r("(ctrl+p)") + sty{bg: cBg2}.r(" "))
		case h.k == "":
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

// spot is a screen cell.
type spot struct{ x, y int }

// anchorAt records where a note attaches (x is the end of the row's name) when the row is the selected one of the focused pane.
func (m *Model) anchorAt(f Focus, sel bool, x, y int) {
	if sel && m.focus == f {
		m.anchor = &spot{x, y}
	}
}

// renderToast draws the current note or result: a chip right after the name on the focused pane's selected row (what it is about),
// or at the bottom right when there is no such row. It never takes keys. (An error is a dialog: errBox.)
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
	at := spot{m.w - cw - 1, m.h - 1 - len(lines)} // no row to attach to: above the key line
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
