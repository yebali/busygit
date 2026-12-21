package ui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// branchActivity 는 저장소 탭에 속한다. 트리를 이동해도 작업 표시가 따라가지 않도록 시작 시 행을 기억한다.
type branchActivity struct {
	row, label, result string
	running            bool
	autoFetch          bool // 이후 전경 작업이 배경 상태를 대체한다.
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
	return m.runBranchKeep(row, label, result, op, done, nil)
}

// runBranchKeep 은 runBranch처럼 실행하고, 실패해도 남는 결과는 keep으로 먼저 반영한다.
func (m *Model) runBranchKeep(row, label, result string, op func(context.Context) error, done func(*Model) tea.Cmd, keep func(*Model)) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.beginBranch(row, label, result)
	return tea.Batch(spin, m.command(func(ctx context.Context) tea.Msg { return opDone{err: op(ctx), done: done, keep: keep} }))
}

var okMark = fg(cWt).r("✓")

// branchStatus 는 전경 작업의 결과를 자동 가져오기보다 우선해 표시한다.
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

// rowMark 는 목록 행의 상태 표시를 반환한다. 성공은 하단에 표시하므로 현재 브랜치와 혼동되는 체크 표시는 생략한다.
func (m *Model) rowMark() (row, mark string) {
	row, mark, _ = m.branchStatus()
	if mark == okMark {
		mark = ""
	}
	return
}
