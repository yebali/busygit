package ui

import (
	"context"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// stageJob 은 화면에 먼저 표시하고 Git 실행을 기다리는 스테이징이나 해제 작업이다.
type stageJob struct {
	dir string
	fs  []git.FileChange
	on  bool // 참이면 스테이징하고 거짓이면 해제한다.
}

type stageDone struct{ err error }

// stageNow 는 목록에 먼저 반영하고 Git 명령을 대기열에 넣는다. 인덱스 잠금을 공유하므로 맨 앞 작업부터 하나씩 실행하고 모두 끝나면 상태를 다시 읽는다.
func (m *Model) stageNow(l *fileList, src chgSource, fs []git.FileChange, on bool) tea.Cmd {
	if !on {
		if fs = slices.DeleteFunc(fs, func(f git.FileChange) bool { return !f.Staged }); len(fs) == 0 {
			return m.toast(ToastTip, "Nothing staged to unstage")
		}
	}
	running := len(m.stageQ) > 0
	if m.busyOp != "" && !running {
		return m.toast(ToastTip, "Already working on it")
	}
	in := make(map[string]bool, len(fs))
	for _, f := range fs {
		in[f.Path] = true
	}
	for i := range l.files {
		if f := &l.files[i]; in[f.Path] {
			f.Staged = on
			if f.Status == 'A' { // 새 파일의 스테이징을 해제하면 다시 미추적 상태가 된다.
				f.Untracked = !on
			}
		}
	}
	l.marks = nil
	m.fEdits++ // 이전에 시작한 파일 읽기는 오래된 결과다.
	m.stageQ = append(m.stageQ, stageJob{src.Dir, fs, on})
	if running {
		return nil
	}
	return m.runStage()
}

// runStage 는 맨 앞 작업과 같은 폴더에서 같은 동작을 하는 연속 작업을 합쳐 실행한다.
func (m *Model) runStage() tea.Cmd {
	j := &m.stageQ[0]
	for len(m.stageQ) > 1 && m.stageQ[1].dir == j.dir && m.stageQ[1].on == j.on {
		j.fs = append(j.fs, m.stageQ[1].fs...)
		m.stageQ = slices.Delete(m.stageQ, 1, 2)
	}
	op, label := git.Unstage, "Unstaging"
	if j.on {
		op, label = git.Stage, "Staging"
	}
	spin := m.startSpin() // 이미 실행 중이라고 판단하지 않도록 busyOp를 설정하기 전에 호출한다.
	m.busyOp = label
	r, fs := git.Runner{Dir: j.dir}, j.fs
	return tea.Batch(spin, m.command(func(ctx context.Context) tea.Msg { return stageDone{err: op(ctx, r, fs)} }))
}

// applyStage 는 완료한 작업을 빼고 다음 작업을 실행한다. 끝나면 상태만 다시 읽거나 요청에 따라 종료한다. 실패하면 잘못된 상태를 전제로 하는 후속 작업을 버린다.
func (m *Model) applyStage(msg stageDone) tea.Cmd {
	if m.stageQ = m.stageQ[1:]; msg.err != nil {
		m.stageQ = nil
		return tea.Batch(m.toast(ToastErr, errLines(msg.err)...), m.applyOp(opDone{light: true}))
	}
	if len(m.stageQ) > 0 {
		return m.runStage()
	}
	return m.applyOp(opDone{light: true})
}
