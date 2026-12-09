package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/state"
)

type rzHide struct{ seq int }

// rzOn points at one border (none if on is false).
type rzOn struct {
	on bool
	k  SizeKind
}

func (m *Model) sizeVal(k SizeKind) int {
	switch k {
	case SizeLeft:
		return m.p.LW
	case SizeTree:
		return m.p.TH
	}
	return m.p.DH
}

// setSize moves border k to v, saves it, then shows the size indicator. When it can't be changed (narrow screen, no diff pane), it only shows a toast.
func (m *Model) setSize(k SizeKind, v int) tea.Cmd {
	s, why := Resize(m.p, m.sizes, k, v)
	if why == whyNarrow || why == whyNoDiff {
		return m.toast(ToastTip, strings.Split(why, " · ")...)
	}
	m.sizes = s
	m.relayout()
	return tea.Batch(m.saveSizes(), m.showRz(k, why))
}

func (m *Model) saveSizes() tea.Cmd {
	if m.statePath == "" {
		return nil
	}
	if err := state.Save(m.statePath, m.sizes); err != nil && !m.saveWarned {
		m.saveWarned = true
		return m.toast(ToastTip, "Couldn't save pane sizes", err.Error())
	}
	return nil
}

// showRz shows the reason (why) it is stuck at the middle of the border line (it does not show the size number). Unless it is being dragged or hovered, it disappears after 1.6 seconds.
func (m *Model) showRz(k SizeKind, why string) tea.Cmd {
	m.rzShow, m.rzWhy = rzOn{true, k}, why
	if m.rzDrag.on || m.rzHover.on {
		return nil
	}
	m.rzSeq++
	return m.after(1600*time.Millisecond, rzHide{seq: m.rzSeq})
}

func (m *Model) resetSizes() tea.Cmd {
	m.sizes = state.Sizes{Vim: m.sizes.Vim}
	m.relayout()
	return tea.Batch(m.saveSizes(), m.toast(ToastOK, "Pane sizes reset "+fg(cMut).r("· left column 40% · branches fit their content · diff 45%")))
}

// mouseRz handles press, drag, release, and hover on a border line. It returns true if handled.
func (m *Model) mouseRz(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.MouseClickMsg:
		mm := msg.Mouse()
		if k, ok := m.p.SplitAt(mm.X, mm.Y); ok && mm.Button == tea.MouseLeft {
			m.rzDrag = rzOn{true, k}
			m.rzStart = [3]int{mm.X, mm.Y, m.sizeVal(k)}
			return m.showRz(k, ""), true
		}
	case tea.MouseMotionMsg:
		mm := msg.Mouse()
		if m.rzDrag.on {
			k, s := m.rzDrag.k, m.rzStart
			switch k {
			case SizeLeft:
				return m.setSize(k, s[2]+(mm.X-s[0])), true
			case SizeTree:
				return m.setSize(k, s[2]+(mm.Y-s[1])), true
			}
			return m.setSize(k, s[2]-(mm.Y-s[1])), true
		}
		if k, ok := m.p.SplitAt(mm.X, mm.Y); ok {
			m.rzHover = rzOn{true, k}
			return m.showRz(k, ""), true
		}
		if m.rzHover.on {
			m.rzHover = rzOn{}
			return m.showRz(m.rzShow.k, m.rzWhy), true
		}
	case tea.MouseReleaseMsg:
		if m.rzDrag.on {
			k := m.rzDrag.k
			m.rzDrag = rzOn{}
			return tea.Batch(m.saveSizes(), m.showRz(k, "")), true
		}
	case rzHide:
		if msg.seq == m.rzSeq && !m.rzDrag.on && !m.rzHover.on {
			m.rzShow = rzOn{}
		}
		return nil, true
	}
	return nil, false
}

// recolor repaints the box-drawing characters inside screen's x0..x1 × y0..y1 in color c. It overlays once per line
// (overlay leaves the color codes of the truncated prefix, so overlaying per character would make the line grow).
func recolor(screen []string, x0, x1, y0, y1 int, c string) []string {
	for y := max(y0, 0); y <= y1 && y < len(screen); y++ {
		seg := ansi.Strip(ansi.Cut(screen[y], x0, x1+1))
		var b strings.Builder
		run, box := "", false
		flush := func() {
			if run != "" {
				if box {
					b.WriteString(fg(c).r(run))
				} else {
					b.WriteString(fg(cFg).r(run))
				}
			}
			run = ""
		}
		for _, r := range seg {
			isBox := r >= 0x2500 && r <= 0x257F
			if isBox != box {
				flush()
				box = isBox
			}
			run += string(r)
		}
		flush()
		screen = overlay(screen, []string{b.String()}, x0, y)
	}
	return screen
}

// renderRz overlays the border highlight and the reason it is stuck.
func (m *Model) renderRz(screen []string) []string {
	p := m.p
	if p.Narrow || p.TooSmall {
		return screen
	}
	hl := m.rzDrag
	if !hl.on {
		hl = m.rzHover
	}
	top, tb := p.Graph.Y, p.Tree.Y+p.TH
	if hl.on {
		switch hl.k {
		case SizeLeft:
			screen = recolor(screen, p.LW-1, p.LW, top, top+p.Rows-1, cKey)
		case SizeTree:
			screen = recolor(screen, 0, p.LW-1, tb-1, tb, cKey)
		case SizeDiff:
			screen = recolor(screen, p.LW, p.Cols-1, p.DiffB.Y-1, p.DiffB.Y, cKey)
		}
	}
	if !m.rzShow.on || m.rzWhy == "" || (m.rzShow.k == SizeDiff && p.DH == 0) { // don't show the size number, only the reason it is stuck
		return screen
	}
	label := fg(cBg).bold().on(cErr).r(" " + m.rzWhy + " ")
	w := ansi.StringWidth(label)
	var x, y int
	switch m.rzShow.k {
	case SizeLeft:
		x, y = p.LW-w/2, top+p.Rows/2
	case SizeTree:
		x, y = (p.LW-w)/2, tb
	default:
		x, y = p.LW+(p.Cols-p.LW-w)/2, p.DiffB.Y
	}
	x = max(min(x, m.w-w), 0)
	return overlay(screen, []string{label}, x, y)
}
