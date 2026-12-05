package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

func init() {
	runs["p"] = (*Model).pull
	runs["P"] = (*Model).push
}

// fetch refreshes only the origin position and reports how many new commits appeared.
func (m *Model) fetch() tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	old := make(map[string]bool, len(m.d.Log))
	for _, c := range m.d.Log {
		old[c.Hash] = true
	}
	r := git.Runner{Dir: m.d.Snap.Top}
	cmd := m.runOp("Fetching from origin", func(ctx context.Context) error { return git.Fetch(ctx, r) }, func(m *Model) tea.Cmd {
		n := 0
		for _, c := range m.d.Log {
			if c.WIP == "" && !old[c.Hash] {
				n++
			}
		}
		if n > 0 {
			return m.toast(ToastOK, "Fetched from origin · "+count(n, "new commit"))
		}
		return m.toast(ToastOK, "Fetched from origin")
	})
	m.fetching = true
	return cmd
}

func (m *Model) pull(b *git.Branch) tea.Cmd {
	s := m.d.Snap
	return m.runOp("Pulling "+b.Name, func(ctx context.Context) error { return git.Pull(ctx, s, b) }, func(m *Model) tea.Cmd {
		return m.toast(ToastOK, "Pulled")
	})
}

func (m *Model) push(b *git.Branch) tea.Cmd {
	if m.d.Ori[b.Name].Kind == git.OriDiv {
		m.confirm("Diverged from the remote", []string{"Push with --force-with-lease?"}, "Push", func(m *Model) tea.Cmd { return m.doPush(b, true) })
		return nil
	}
	return m.doPush(b, false)
}

func (m *Model) doPush(b *git.Branch, force bool) tea.Cmd {
	s := m.d.Snap
	return m.runOp("Pushing "+b.Name, func(ctx context.Context) error { return git.Push(ctx, s, b, force) }, func(m *Model) tea.Cmd {
		return m.toast(ToastOK, "Pushed")
	})
}
