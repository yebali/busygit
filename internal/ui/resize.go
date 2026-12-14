package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/state"
)

type rzHide struct{ seq int }

// rzOn 은 경계 하나를 가리킨다. on이 거짓이면 선택한 경계가 없다.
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

// setSize 는 경계 k를 v로 옮겨 저장하고 상태를 표시한다. 화면이 좁거나 변경 내용 창이 없으면 안내만 표시한다.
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

// showRz 는 경계 중앙에 크기 제한 사유만 표시한다. 드래그하거나 포인터를 올린 상태가 아니면 1.6초 후 사라진다.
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

// mouseRz 는 경계에서 누르기, 끌기, 놓기, 포인터 이동을 처리하면 true를 반환한다.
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
		return m.resizeMotion(msg)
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

// recolor 는 지정 영역의 선 문자를 c로 칠한다. 잘린 앞부분에 색 코드가 남아 줄이 길어지지 않도록 행마다 한 번만 덧그린다.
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

// renderRz 는 경계를 강조하고 이동이 제한된 사유를 덧그린다.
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
	if !m.rzShow.on || m.rzWhy == "" || (m.rzShow.k == SizeDiff && p.DH == 0) { // 크기 수치 없이 제한 사유만 표시한다.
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

func (m *Model) resizeMotion(msg tea.MouseMotionMsg) (tea.Cmd, bool) {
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
	return nil, false
}
