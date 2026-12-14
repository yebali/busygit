package ui

import (
	"context"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/ime"
)

const pollEvery = 3 * time.Second

// imeIn 과 imeOut은 초점을 얻거나 잃을 때 입력기를 전환한다. 테스트에서는 동작을 비운다.
var imeIn, imeOut = ime.ToASCII, ime.Restore

type pollTick struct{}

type pollMsg struct {
	sig git.Sig
	err error
	dir string
}

// poll 은 초점이 있고 작업 중이 아닐 때 외부 변경을 확인하고 마지막 가져오기가 오래됐으면 다시 가져온다.
func (m *Model) poll() tea.Cmd {
	if !m.focused || m.busyOp != "" || m.loading {
		return m.after(pollEvery, pollTick{})
	}
	dir := m.dir
	return tea.Batch(m.autoFetch(), m.command(func(ctx context.Context) tea.Msg {
		s, err := git.ReadSig(ctx, dir)
		return pollMsg{sig: s, err: err, dir: dir}
	}))
}

// applyPoll 은 변경이 있을 때만 다시 읽는다. 참조가 그대로면 이력을 유지한다.
func (m *Model) applyPoll(msg pollMsg) tea.Cmd {
	next := m.after(pollEvery, pollTick{})
	switch {
	case msg.dir != m.dir || m.busyOp != "" || m.loading:
	case msg.err != nil:
		if _, err := os.Stat(m.dir); err != nil { // 작업 트리가 사라지면 기본 폴더로 돌아간다.
			return tea.Batch(next, m.reload())
		}
	case msg.sig.Refs != m.sig.Refs:
		return tea.Batch(next, m.reload())
	case msg.sig != m.sig:
		return tea.Batch(next, m.load(dataMsg{light: true}))
	}
	return next
}
