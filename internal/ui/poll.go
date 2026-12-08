package ui

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/ime"
)

const pollEvery = 3 * time.Second

// imeIn and imeOut switch the input method when focus is gained and lost (tests replace them with no-ops).
var imeIn, imeOut = ime.ToASCII, ime.Restore

type pollTick struct{}

type pollMsg struct {
	sig git.Sig
	err error
	dir string
}

// poll lightly checks for outside changes when focused and idle, and fetches when the last fetch is getting old.
func (m *Model) poll() tea.Cmd {
	if !m.focused || m.busyOp != "" || m.loading {
		return m.after(pollEvery, pollTick{})
	}
	dir, ctx := m.dir, m.ctx
	return tea.Batch(m.autoFetch(), func() tea.Msg {
		s, err := git.ReadSig(ctx, dir)
		return pollMsg{sig: s, err: err, dir: dir}
	})
}

// applyPoll rereads only when something changed. If the ref tips are unchanged, history is not reread.
func (m *Model) applyPoll(msg pollMsg) tea.Cmd {
	next := m.after(pollEvery, pollTick{})
	switch {
	case msg.dir != m.dir || m.busyOp != "" || m.loading:
	case msg.err != nil:
		if _, err := os.Stat(m.dir); err != nil { // the worktree is gone: fall back to the main folder
			return tea.Batch(next, m.reload())
		}
	case msg.sig.Refs != m.sig.Refs:
		return tea.Batch(next, m.reload())
	case msg.sig != m.sig:
		return tea.Batch(next, m.load(dataMsg{light: true}))
	}
	return next
}
