package ui

import (
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestWatchChangesFollowsWorktree(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	wt := filepath.Join(r.Root, "wt-dev")
	r.Git("worktree", "add", "-q", wt, "develop")
	r.Write(wt, "src/next.txt", "n\n")
	m := repoModel(t, r, r.Dir)
	m.focused = false
	events := make(chan tea.Msg, 1)
	stop := m.WatchChanges(func(msg tea.Msg) {
		select {
		case events <- msg:
		default:
		}
	})
	defer stop()
	waitFor := func(ready func() bool) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case e := <-events:
				drive(t, m, e)
				if ready() {
					return
				}
			case <-timer.C:
				t.Fatal("missing repository notification")
			}
		}
	}
	m.choose("develop")
	drive(t, m, key("space"))
	if m.d.Snap.Dir != wt || m.d.Snap.GitDir == m.d.Snap.CommonDir {
		t.Fatal("expected a linked worktree")
	}
	waitFor(func() bool { return true })
	for _, branch := range []string{"feature/one", "feature/two"} {
		r.Git("branch", branch)
		waitFor(func() bool { return m.d.Snap.Get(branch) != nil })
	}
	r.GitIn(wt, "add", "src/next.txt")
	waitFor(func() bool { return len(m.wt.files) == 1 && m.wt.files[0].Staged })
}
