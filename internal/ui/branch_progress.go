package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// branchActivity belongs to the repository tab. The row identity is captured at
// dispatch so navigating the tree cannot move an operation's indicator.
type branchActivity struct {
	row, label, result string
	running            bool
	autoFetch          bool // a later foreground action replaces the background status
	failure            string
}

func (a *branchActivity) finish(err error) {
	a.running = false
	if err != nil {
		a.failure = strings.Join(strings.Fields(err.Error()), " ")
		if a.failure == "" {
			a.failure = "failed"
		}
	}
}

func (m *Model) beginBranch(row, label, result string) tea.Cmd {
	spin := m.startSpin()
	m.activity = branchActivity{row: row, label: label, result: result, running: true}
	m.busyOp = label
	return spin
}

func (m *Model) runBranch(row, label, result string, op func(context.Context) error, done func(*Model) tea.Cmd) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.beginBranch(row, label, result)
	ctx := m.ctx
	return tea.Batch(spin, func() tea.Msg { return opDone{err: op(ctx), done: done} })
}

var okMark = fg(cWt).r("✓")

// A foreground action takes precedence when an automatic fetch overlaps it.
func (m *Model) branchStatus() (row, mark, text string) {
	a := m.activity
	switch {
	case a.running || a.autoFetch && m.bgFetch:
		return a.row, fg(cKey).r(m.spinner()), a.label
	case a.failure != "":
		return a.row, fg(cErr).r("×"), a.label + " · " + a.failure
	case a.result != "":
		return a.row, okMark, a.result
	}
	return "", "", ""
}

// rowMark is branchStatus for a list row. Success leaves no mark there: the footer already says it,
// and a ✓ in the row would read as the current-branch ✓.
func (m *Model) rowMark() (row, mark string) {
	row, mark, _ = m.branchStatus()
	if mark == okMark {
		mark = ""
	}
	return
}
