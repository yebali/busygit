package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

type hereFlashOff struct{}

func init() { runs["space"] = (*Model).checkout }

// checkout moves to the folder if the branch has its own worktree, with no git command; otherwise it switches in the current worktree.
func (m *Model) checkout(b *git.Branch) tea.Cmd {
	name := b.Name
	if b.WT != nil {
		path := b.WT.Path
		m.dir = path
		return m.reloadThen(func(m *Model) tea.Cmd {
			return tea.Batch(m.afterSwitch(name), m.toast(ToastOK, "Moved to the "+home(path)+" worktree · your shell follows when you quit"))
		})
	}
	dir := m.dir
	return m.runOp("Checking out "+name, func(ctx context.Context) error { return git.Switch(ctx, dir, name) }, func(m *Model) tea.Cmd {
		return m.afterSwitch(name)
	})
}

// afterSwitch blinks the status line ✓ cell and the new row once.
func (m *Model) afterSwitch(name string) tea.Cmd {
	m.hereFlash = true
	m.focus = FocusTree
	m.choose(name)
	return m.after(350*time.Millisecond, hereFlashOff{})
}
