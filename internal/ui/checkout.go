package ui

import (
	"context"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

type hereFlashOff struct{}

func init() { runs["space"] = (*Model).checkout }

// checkout 은 별도 작업 트리가 있으면 Git 명령 없이 폴더를 옮기고 없으면 현재 작업 트리에서 전환한다.
func (m *Model) checkout(b *git.Branch) tea.Cmd {
	name := b.Name
	if b.WT != nil {
		path := b.WT.Path
		if m.busyOp != "" {
			return m.toast(ToastTip, "Already working on it")
		}
		spin := m.beginBranch(name, "Opening worktree for "+name, "Opened worktree for "+name)
		m.dir = path
		return tea.Batch(spin, m.load(dataMsg{branchRefresh: true, then: func(m *Model) tea.Cmd {
			msg := "Moved to the " + home(path) + " worktree"
			if os.Getenv("BUSYGIT_CD_FILE") != "" {
				msg += " · your shell follows when you quit"
			}
			return tea.Batch(m.afterSwitch(name), m.toast(ToastOK, msg))
		}}))
	}
	dir := m.dir
	return m.runBranch(name, "Checking out "+name, "Checked out "+name, func(ctx context.Context) error { return git.Switch(ctx, dir, name) }, func(m *Model) tea.Cmd {
		return m.afterSwitch(name)
	})
}

// afterSwitch 는 상태 줄의 체크 표시와 새 행을 한 번 깜빡인다.
func (m *Model) afterSwitch(name string) tea.Cmd {
	m.hereFlash = true
	m.focus = FocusTree
	m.choose(name)
	return m.after(350*time.Millisecond, hereFlashOff{})
}
