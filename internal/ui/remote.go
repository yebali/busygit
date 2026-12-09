package ui

import (
	"context"
	"maps"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/state"
)

func init() {
	runs["p"] = (*Model).pull
	runs["P"] = (*Model).push
}

func accountsPath(statePath string) string {
	return filepath.Join(filepath.Dir(statePath), "accounts.json")
}

const (
	fetchEvery   = 5 * time.Minute // the focused tab fetches by itself once its last fetch is older than this
	fetchTimeout = 2 * time.Minute
)

type bgFetchDone struct {
	tab          *tabState
	used, origin string // as in remoteOp
	err          error
}

// autoFetch fetches in the background once the last fetch is older than fetchEvery. The origin state
// stays on screen until the poll sees the moved refs and rereads. It is not tied to m.ctx, so quitting lets git finish rather than killing it mid-write.
func (m *Model) autoFetch() tea.Cmd {
	now := m.now()
	if m.bgFetch || !m.hasOrigin() || now.Sub(m.d.Snap.FetchedAt) < fetchEvery || now.Sub(m.bgFetchAt) < fetchEvery {
		return nil
	}
	spin := m.startSpin()
	m.activity = branchActivity{row: originGroup, label: "Auto-fetching origin", result: "Auto-fetch complete · origin", autoFetch: true}
	m.bgFetch, m.bgFetchAt = true, now
	dir, known, tab := m.d.Snap.Top, maps.Clone(m.accounts), m.tabState
	return tea.Batch(spin, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		used, origin, err := git.WithAccount(ctx, dir, known, func(r git.Runner) error { return git.Fetch(ctx, r) })
		return bgFetchDone{tab: tab, used: used, origin: origin, err: err}
	})
}

func (m *Model) applyBgFetch(msg bgFetchDone) {
	m.bgFetch, m.fetchFailed = false, msg.err != nil
	if m.activity.autoFetch {
		m.activity.finish(msg.err)
	}
	if msg.err == nil {
		m.d.Snap.FetchedAt = m.now()
		m.rememberAccount(msg.origin, msg.used)
	}
}

// fetchBusy is the answer to an op that reaches origin while the background fetch runs: the two would fight over the same ref locks.
const fetchBusy = "Fetching in the background · try again in a moment"

// accountOp runs op, which reaches origin through git.WithAccount, with the gh accounts remembered per origin (known).
// The account that worked is remembered for that origin and named after done's message in the success toast.
func (m *Model) accountOp(row, label, result string, op func(ctx context.Context, known map[string]string) (used, origin string, err error), done func(*Model) string) tea.Cmd {
	known := maps.Clone(m.accounts)
	var used, origin string // written by the op before it reports back, read in done
	return m.runBranch(row, label, result, func(ctx context.Context) (err error) {
		used, origin, err = op(ctx, known)
		return err
	}, func(m *Model) tea.Cmd {
		m.rememberAccount(origin, used)
		msg := done(m)
		if used != "" {
			msg += " · as " + used
		}
		return m.toast(ToastOK, msg)
	})
}

// remoteOp runs a command that reaches origin. If origin refuses access, git.WithAccount tries the other gh accounts (see accountOp).
func (m *Model) remoteOp(row, label, result string, run func(context.Context, git.Runner) error, done func(*Model) string) tea.Cmd {
	if m.bgFetch {
		return m.toast(ToastTip, fetchBusy)
	}
	dir := m.d.Snap.Top
	return m.accountOp(row, label, result, func(ctx context.Context, known map[string]string) (string, string, error) {
		return git.WithAccount(ctx, dir, known, func(r git.Runner) error { return run(ctx, r) })
	}, done)
}

// rememberAccount keeps the gh account that reached origin, or forgets it once the configured credentials do.
func (m *Model) rememberAccount(origin, used string) {
	if origin == "" || m.accounts[origin] == used {
		return
	}
	if used == "" {
		delete(m.accounts, origin)
	} else {
		if m.accounts == nil {
			m.accounts = map[string]string{}
		}
		m.accounts[origin] = used
	}
	if m.statePath != "" {
		_ = state.SaveMap(accountsPath(m.statePath), m.accounts)
	}
}

// fetch refreshes only the origin position and reports how many new commits appeared.
func (m *Model) fetch() tea.Cmd {
	switch {
	case m.busyOp != "":
		return m.toast(ToastTip, "Already working on it")
	case m.bgFetch:
		return m.toast(ToastTip, "Already fetching")
	}
	old := make(map[string]bool, len(m.d.Log))
	for _, c := range m.d.Log {
		old[c.Hash] = true
	}
	cmd := m.remoteOp(originGroup, "Fetching origin", "Fetched origin", git.Fetch, func(m *Model) string {
		m.fetchFailed = false
		n := 0
		for _, c := range m.d.Log {
			if c.WIP == "" && !old[c.Hash] {
				n++
			}
		}
		if n > 0 {
			return "Fetched from origin · " + count(n, "new commit")
		}
		return "Fetched from origin"
	})
	m.fetching = true
	return cmd
}

func (m *Model) pull(b *git.Branch) tea.Cmd {
	if m.d.Ori[b.Name].Ahead > 0 { // local commits origin lacks: a fast-forward can't take origin, so ask how
		return m.openPull(b)
	}
	return m.remoteOp(b.Name, "Pulling "+b.Name, "Pulled "+b.Name, func(ctx context.Context, r git.Runner) error {
		if b.WT == nil {
			return git.Pull(ctx, r, b)
		}
		if err := git.Fetch(ctx, r); err != nil { // like git pull: fetch, then fast-forward in its worktree
			return err
		}
		return git.FastForward(ctx, b)
	}, func(*Model) string { return "Pulled" })
}

func (m *Model) push(b *git.Branch) tea.Cmd {
	if m.d.Ori[b.Name].Kind == git.OriDiv {
		m.confirm("Diverged from the remote", []string{"Push with --force-with-lease?"}, "Push", func(m *Model) tea.Cmd { return m.doPush(b, true) })
		return nil
	}
	return m.doPush(b, false)
}

func (m *Model) doPush(b *git.Branch, force bool) tea.Cmd {
	return m.remoteOp(b.Name, "Pushing "+b.Name, "Pushed "+b.Name, func(ctx context.Context, r git.Runner) error { return git.Push(ctx, r, b, force) }, func(*Model) string { return "Pushed" })
}
