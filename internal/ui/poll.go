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

type repoChanged struct{}

type pollMsg struct {
	sig git.Sig
	err error
	tab *tabState
	seq int
}

// poll 은 알림을 놓쳐도 주기적으로 상태를 확인한다. 자동 가져오기는 초점이 있을 때만 실행한다.
func (m *Model) poll() tea.Cmd {
	next := m.after(pollEvery, pollTick{})
	if m.busyOp != "" || m.loading || m.checking {
		return next
	}
	m.recheck = true
	if m.focused {
		return tea.Batch(next, m.autoFetch())
	}
	return next
}

// checkLocal 은 검사나 작업 중 도착한 알림을 모아 끝난 직후 한 번만 다시 확인한다.
func (m *Model) checkLocal() tea.Cmd {
	if !m.recheck || m.checking || m.busyOp != "" || m.loading || m.stopped() {
		return nil
	}
	m.recheck, m.checking = false, true
	dir, tab, seq := m.d.Snap.Dir, m.tabState, m.loadSeq
	return m.command(func(ctx context.Context) tea.Msg {
		s, err := git.ReadSig(ctx, dir)
		return pollMsg{sig: s, err: err, tab: tab, seq: seq}
	})
}

// applyPoll 은 같은 탭의 최신 검사만 반영하고 이미 읽은 상태를 재사용한다.
func (m *Model) applyPoll(msg pollMsg) tea.Cmd {
	m.checking = false
	switch {
	case msg.tab != m.tabState || msg.seq != m.loadSeq || m.busyOp != "" || m.loading:
		m.recheck = true
	case msg.err != nil:
		if _, err := os.Stat(m.dir); err != nil {
			return m.reload()
		}
	case msg.sig.Refs != m.sig.Refs || msg.sig.Rest != m.sig.Rest:
		return m.load(dataMsg{light: msg.sig.Refs == m.sig.Refs, sig: msg.sig})
	case msg.sig.Files != m.sig.Files:
		// 수정 중인 파일의 내용만 바뀌면 변경 목록과 diff만 갱신한다.
		m.sig = msg.sig
		m.gen++
	}
	return nil
}
