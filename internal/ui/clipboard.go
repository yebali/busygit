package ui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// isCopyKey 는 브랜치 창과 커밋 창에서 선택한 항목을 복사하는 키인지 확인한다.
func isCopyKey(k string) bool {
	switch k {
	case "c", "super+c", "meta+c", "ctrl+c", "ctrl+shift+c":
		return true
	}
	return false
}

// copyName 은 브랜치 창에서 선택한 브랜치나 태그의 이름을 복사한다. 원격에만 있는 브랜치도 origin/ 없이 복사한다.
func (m *Model) copyName() tea.Cmd {
	if b := cmp.Or(m.selected(), m.originSel()); b != nil {
		return m.copyItem("branch name", b.Name, b.Name)
	}
	if t := m.tagSel(); t != nil {
		return m.copyItem("tag name", t.Name, t.Name)
	}
	return m.toast(ToastTip, "No branch selected")
}

// copyCommitID 는 브랜치 선택과 관계없이 커서가 가리키는 커밋의 전체 해시를 복사한다.
func (m *Model) copyCommitID() tea.Cmd {
	c := m.commit(m.gCursor)
	switch {
	case c == nil || c.Hash == "":
		return m.toast(ToastTip, "No commit selected")
	case c.WIP != "":
		return m.toast(ToastTip, "Uncommitted changes have no commit ID")
	}
	return m.copyItem("commit ID", c.Hash, short(c.Hash))
}

// copyItem 은 text를 복사하고 알림에는 종류인 what과 shown을 표시한다.
func (m *Model) copyItem(what, text, shown string) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	spin := m.startSpin()
	m.busyOp = "Copying " + what
	return tea.Batch(spin, m.copyCmd(text, "Copied "+what+" · "+shown))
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
