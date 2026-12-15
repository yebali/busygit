package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// copyCommitID 는 브랜치 선택과 관계없이 커서가 가리키는 커밋의 전체 해시를 복사한다.
func (m *Model) copyCommitID() tea.Cmd {
	c := m.commit(m.gCursor)
	switch {
	case c == nil || c.Hash == "":
		return m.toast(ToastTip, "No commit selected")
	case c.WIP != "":
		return m.toast(ToastTip, "Uncommitted changes have no commit ID")
	case m.busyOp != "":
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.startSpin()
	m.busyOp = "Copying commit ID"
	return tea.Batch(spin, m.copyCmd(c.Hash, "Copied commit ID · "+short(c.Hash)))
}

// copyPath 는 y로 작업 트리 경로를 클립보드에 복사한다.
func (m *Model) copyPath(b *git.Branch) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	path := b.WT.Path
	spin := m.beginBranch(b.Name, "Copying worktree path for "+b.Name, "Copied worktree path for "+b.Name)
	return tea.Batch(spin, m.copyCmd(path, "Copied the path · "+home(path)))
}

// copyCmd 는 키를 누른 시점의 값을 복사하고 저장소를 다시 읽지 않고 결과를 알린다.
func (m *Model) copyCmd(text, success string) tea.Cmd {
	write := m.copyText
	return func() tea.Msg {
		return opDone{err: write(text), noReload: true, done: func(m *Model) tea.Cmd {
			return m.toast(ToastOK, success)
		}}
	}
}
