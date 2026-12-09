package ui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// stageJob is a stage or unstage already shown on screen, waiting for git.
type stageJob struct {
	dir string
	fs  []git.FileChange
	on  bool // stage; false unstages
}

type stageDone struct{ err error }

// stageNow shows fs staged (on) or unstaged in l at once, then queues the git command. Jobs run one at a time, since they share
// git's index lock, so keys pressed in a row all go through; once the queue is empty the state is reread to match git.
// The job at the head of m.stageQ is the one running.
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
			if f.Status == 'A' { // a new file is untracked again once unstaged
				f.Untracked = !on
			}
		}
	}
	l.marks = nil
	m.fEdits++ // file reads started before this are out of date
	m.stageQ = append(m.stageQ, stageJob{src.Dir, fs, on})
	if running {
		return nil
	}
	return m.runStage()
}

// runStage runs the job at the head of the queue, with the jobs right behind it that do the same in the same folder folded in (a held key queues many).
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
	spin := m.startSpin() // before busyOp is set, or it finds a spinner already "running"
	m.busyOp = label
	ctx, r, fs := m.ctx, git.Runner{Dir: j.dir}, j.fs
	return tea.Batch(spin, func() tea.Msg { return stageDone{err: op(ctx, r, fs)} })
}

// applyStage drops the job that ran and runs the next. With none left it ends like any operation that moves no ref: a light reread brings the screen to what git has (quitting instead, if asked meanwhile).
// A failure drops the jobs after it, which would build on a state git doesn't have.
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
