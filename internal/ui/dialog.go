package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// buttons is the button row at the bottom of the dialog: 0 cancel, 1 run. Choose with ←→ and press with enter.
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

// errBox is the error dialog: only enter, esc or its button close it, so no key acts on the screen behind it.
// It covers whatever dialog was open and gives it back when closed.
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

// confirmBox is the confirmation dialog.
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

// ListItem is an item in the list dialog. If Why is set, it is drawn dimmed and cannot be selected.
type ListItem struct{ Label, Desc, Why string }

type listBox struct {
	title, ok string
	top       []string
	items     []ListItem
	i, btn    int
	foot      func(i int) []string
	run       func(*Model, int) tea.Cmd
}

// list opens the list dialog on items[sel] even when that item is disabled: enter on it only shows its Why.
// openPull relies on this, so p enter on a root that is only ahead never runs its reset.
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

// dim turns the screen behind the dialog into dim-colored text.
func dim(screen []string) []string {
	out := make([]string, len(screen))
	for i, l := range screen {
		out[i] = fg(cDim).r(ansi.Strip(l))
	}
	return out
}

type opDone struct {
	noReload bool
	err      error
	done     func(*Model) tea.Cmd
	light    bool // reread only the state afterwards (the operation moved no ref)
}

type spinTick struct{}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) spinner() string { return spinFrames[m.spin%len(spinFrames)] }

// titleSpin is the spinner attached after a pane title while fetching.
func (m *Model) titleSpin() string {
	if m.fetching {
		return " " + fg(cKey).r(m.spinner())
	}
	return ""
}

// startOp runs a file operation and refreshes the affected view on success.
func (m *Model) startOp(label string, op func(ctx context.Context) error, done func(*Model) tea.Cmd, light bool) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.startSpin()
	m.busyOp = label
	ctx := m.ctx
	return tea.Batch(spin, func() tea.Msg { return opDone{err: op(ctx), done: done, light: light} })
}

func (m *Model) applyOp(msg opDone) tea.Cmd {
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
