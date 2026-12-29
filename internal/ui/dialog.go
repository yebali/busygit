package ui

import (
	"context"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// buttons 는 좌우 키로 취소(0)와 실행(1)을 고르고 Enter로 누르는 하단 버튼 행이다.
func buttons(m *Model, ok string, sel, y int, press func(*Model, int) tea.Cmd) string {
	c, o := button("esc", "Cancel", sel == 0), button("enter", ok, sel == 1)
	x := 1
	m.hit(Rect{x, y, ansi.StringWidth(c), 1}, func(m *Model) tea.Cmd { return press(m, 0) })
	m.hit(Rect{x + ansi.StringWidth(c) + 1, y, ansi.StringWidth(o), 1}, func(m *Model) tea.Cmd { return press(m, 1) })
	return " " + c + " " + o
}

func button(k, label string, sel bool) string {
	s := " " + fg(cKey).bold().r(k) + " " + fg(cFg).r(label) + " "
	if sel {
		s = paint(s, cSel)
	}
	return s
}

// errBox 는 뒤의 창으로 키가 전달되지 않게 막는다. Enter, Esc 또는 버튼으로 닫으면 이전 창을 복원한다.
type errBox struct {
	lines []string
	prev  modal
}

func (e *errBox) close(m *Model) tea.Cmd { m.mod = e.prev; return nil }

func (e *errBox) key(m *Model, k string) tea.Cmd {
	if k == "enter" || k == "esc" {
		return e.close(m)
	}
	return nil
}

func (e *errBox) view(m *Model) []string {
	w := dlgWidth(m, e.lines, 40)
	body := []string{""}
	for _, l := range e.lines {
		for _, p := range strings.Split(ansi.Wrap(l, w-4, ""), "\n") {
			body = append(body, " "+p)
		}
	}
	btn := button("enter", "Close", true)
	body = append(body, "", " "+btn)
	m.hit(Rect{2, len(body), ansi.StringWidth(btn), 1}, e.close)
	return boxc(Rect{0, 0, w, len(body) + 2}, cErr, fg(cErr).bold().r("Error"), fg(cMut).r("esc"), "", body)
}

func dlgWidth(m *Model, lines []string, min0 int) int {
	w := min0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l)+2)
	}
	return min(w+2, max(m.w-4, 20))
}

// confirmBox 는 확인 대화상자다.
type confirmBox struct {
	title, ok string
	body      []string
	btn       int
	run       func(*Model) tea.Cmd
}

func (m *Model) confirm(title string, body []string, ok string, run func(*Model) tea.Cmd) {
	m.open(&confirmBox{title: title, body: body, ok: ok, btn: 1, run: run})
}

func (c *confirmBox) press(m *Model, i int) tea.Cmd {
	m.closeModal()
	if i == 1 && c.run != nil {
		return c.run(m)
	}
	return nil
}

func (c *confirmBox) key(m *Model, k string) tea.Cmd {
	switch k {
	case "esc":
		m.closeModal()
	case "left":
		c.btn = 0
	case "right":
		c.btn = 1
	case "enter":
		return c.press(m, c.btn)
	}
	return nil
}

func (c *confirmBox) view(m *Model) []string {
	var body []string
	for _, l := range c.body {
		body = append(body, " "+l)
	}
	body = append(body, "")
	w := dlgWidth(m, append(body, c.title+"          "), 40)
	body = append(body, buttons(m, c.ok, c.btn, len(body)+1, c.press))
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r(c.title), "", "", body)
}

// ListItem 은 목록 대화상자의 항목이다. Why가 있으면 흐리게 표시하고 선택을 막는다.
type ListItem struct{ Label, Desc, Why string }

type listBox struct {
	title, ok string
	top       []string
	items     []ListItem
	i, btn    int
	foot      func(i int) []string
	run       func(*Model, int) tea.Cmd
}

// list 는 비활성 항목도 초기 위치로 허용하고 Enter를 누르면 이유만 표시한다. 앞선 루트에서 p와 Enter만으로 초기화되지 않게 한다.
func (m *Model) list(title string, top []string, items []ListItem, sel int, foot func(i int) []string, ok string, run func(*Model, int) tea.Cmd) {
	m.open(&listBox{title: title, top: top, items: items, i: max(min(sel, len(items)-1), 0), btn: 1, foot: foot, ok: ok, run: run})
}

func (l *listBox) press(m *Model, b int) tea.Cmd {
	if b == 0 || len(l.items) == 0 {
		m.closeModal()
		return nil
	}
	if l.i < len(l.items) && l.items[l.i].Why != "" {
		return m.toast(ToastTip, l.items[l.i].Why)
	}
	m.closeModal()
	return l.run(m, l.i)
}

func (l *listBox) key(m *Model, k string) tea.Cmd {
	switch k {
	case "esc":
		m.closeModal()
	case "up":
		l.i = max(l.i-1, 0)
	case "down":
		l.i = min(l.i+1, len(l.items)-1)
	case "left":
		l.btn = 0
	case "right":
		l.btn = 1
	case "enter":
		return l.press(m, l.btn)
	}
	return nil
}

func (l *listBox) view(m *Model) []string {
	var body []string
	for _, t := range l.top {
		body = append(body, " "+t)
	}
	if len(l.top) > 0 {
		body = append(body, "")
	}
	lw := 15
	for _, it := range l.items {
		lw = max(lw, min(ansi.StringWidth(it.Label)+2, 44))
	}
	for i, it := range l.items {
		rd := "( )"
		if i == l.i {
			rd = fg(cKey).r("(•)")
		}
		ls, desc := fg(cFg), fg(cMut).r(it.Desc)
		if it.Why != "" {
			ls, desc = fg(cDim), fg(cMut).r(it.Why)
		}
		line := " " + rd + " " + ls.r(fit(it.Label, lw)) + " " + desc
		if i == l.i {
			line = paint(line, cSel)
		}
		body = append(body, line)
		ii := i
		m.hit(Rect{1, len(body), 200, 1}, func(m *Model) tea.Cmd { l.i = ii; return nil })
	}
	if l.foot != nil {
		for _, f := range l.foot(l.i) {
			body = append(body, " "+f)
		}
	}
	body = append(body, "")
	w := dlgWidth(m, append(body, l.title+"          "), 40)
	for i := range body {
		body[i] = fit(body[i], w-2)
	}
	body = append(body, buttons(m, l.ok, l.btn, len(body)+1, l.press))
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r(l.title), "", "", body)
}

// imgRun 은 Kitty 이미지 ID를 담은 전경색이거나 이어진 자리 문자다.
var imgRun = regexp.MustCompile(`\x1b\[38;5;(\d+)m|(?:` + stemCell.String() + `)+`)

// dim 은 대화상자 뒤의 텍스트를 흐리게 표시한다. 자리 문자에는 앞의 이미지 ID 색을 다시 붙여 그림이 끊기지 않게 한다.
func dim(screen []string) []string {
	on := fg(cDim).sgr()
	out := make([]string, len(screen))
	for i, l := range screen {
		if !strings.ContainsRune(l, kitty.Placeholder) {
			out[i] = fg(cDim).r(ansi.Strip(l))
			continue
		}
		var b strings.Builder
		id, at := "", 0
		for _, s := range imgRun.FindAllStringSubmatchIndex(l, -1) {
			b.WriteString(ansi.Strip(l[at:s[0]]))
			at = s[1]
			switch {
			case s[2] >= 0:
				id = l[s[2]:s[3]]
			case id != "":
				b.WriteString("\x1b[38;5;" + id + "m" + l[s[0]:s[1]] + on)
			default:
				b.WriteString(l[s[0]:s[1]])
			}
		}
		b.WriteString(ansi.Strip(l[at:]))
		out[i] = fg(cDim).r(b.String())
	}
	return out
}

type opDone struct {
	noReload bool
	err      error
	done     func(*Model) tea.Cmd
	keep     func(*Model) // 실패해도 남는 작업 결과를 성공 여부와 관계없이 먼저 반영한다.
	light    bool         // 참조가 바뀌지 않아 작업 후 상태만 갱신한다.
}

type spinTick struct{}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) spinner() string { return spinFrames[m.spin%len(spinFrames)] }

// titleSpin 은 가져오는 동안 창 제목 뒤에 붙는 진행 표시다.
func (m *Model) titleSpin() string {
	if m.fetching {
		return " " + fg(cKey).r(m.spinner())
	}
	return ""
}

// startOp 는 파일 작업에 성공하면 해당 화면을 갱신한다.
func (m *Model) startOp(label string, op func(ctx context.Context) error, done func(*Model) tea.Cmd, light bool) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.startSpin()
	m.busyOp = label
	return tea.Batch(spin, m.command(func(ctx context.Context) tea.Msg { return opDone{err: op(ctx), done: done, light: light} }))
}

func (m *Model) applyOp(msg opDone) tea.Cmd {
	if msg.keep != nil {
		msg.keep(m)
	}
	if m.activity.running {
		if msg.err == nil && !msg.noReload && !m.quitting {
			return m.load(dataMsg{branchRefresh: true, then: msg.done})
		}
		m.activity.finish(msg.err)
	}
	m.busyOp, m.fetching = "", false
	if m.quitting {
		return m.quit(true)
	}
	if msg.err != nil {
		return m.toast(ToastErr, errLines(msg.err)...)
	}
	if msg.noReload {
		return msg.done(m)
	}
	return m.load(dataMsg{then: msg.done, light: msg.light})
}

func errLines(err error) []string {
	var out []string
	for _, l := range strings.Split(err.Error(), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}
