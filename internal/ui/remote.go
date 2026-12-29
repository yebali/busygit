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
	fetchEvery   = 5 * time.Minute // 초점을 가진 탭에서 자동으로 가져오기까지의 간격
	fetchTimeout = 2 * time.Minute
)

type bgFetchDone struct {
	tab          *tabState
	used, origin string // remoteOp와 같은 의미
	err          error
}

// autoFetch 는 fetchEvery가 지나면 백그라운드에서 가져온다. 폴링이 변경을 감지할 때까지 기존 표시를 유지한다. 쓰기 도중 종료하지 않도록 별도 컨텍스트를 쓴다.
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

// fetchBusy 는 자동 가져오기와 원격 작업이 같은 참조 잠금을 두고 경쟁할 때 표시할 안내다.
const fetchBusy = "Fetching in the background · try again in a moment"

// accountOp 는 원격별로 기억한 gh 계정을 WithAccount에 전달한다. 성공한 계정은 저장하고 완료 알림에 표시한다.
// keep은 runBranchKeep과 같이 실패해도 먼저 실행한다.
func (m *Model) accountOp(row, label, result string, op func(ctx context.Context, known map[string]string) (used, origin string, err error), done func(*Model) string, keep func(*Model)) tea.Cmd {
	known := maps.Clone(m.accounts)
	var used, origin string // 작업이 결과를 보내기 전에 기록하고 done에서 읽는다.
	return m.runBranchKeep(row, label, result, func(ctx context.Context) (err error) {
		used, origin, err = op(ctx, known)
		return err
	}, func(m *Model) tea.Cmd {
		m.rememberAccount(origin, used)
		msg := done(m)
		if used != "" {
			msg += " · as " + used
		}
		return m.toast(ToastOK, msg)
	}, keep)
}

// remoteOp 는 원격 작업을 실행하고 접근이 거부되면 WithAccount로 다른 gh 계정을 시도한다.
func (m *Model) remoteOp(row, label, result string, run func(context.Context, git.Runner) error, done func(*Model) string) tea.Cmd {
	if m.bgFetch {
		return m.toast(ToastTip, fetchBusy)
	}
	dir := m.d.Snap.Top
	return m.accountOp(row, label, result, func(ctx context.Context, known map[string]string) (string, string, error) {
		return git.WithAccount(ctx, dir, known, func(r git.Runner) error { return run(ctx, r) })
	}, done, nil)
}

// rememberAccount 는 성공한 gh 계정을 기억하고 기본 인증이 성공하면 잊는다.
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

// fetch 는 원격 위치만 갱신하고 새 커밋 수를 알린다.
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

// pull 은 git pull처럼 먼저 가져온다. 빨리 감을 수 있으면 빨리 감고, 로컬에만 있는 커밋이 있으면 가져온 상태로 방식을 묻는다.
func (m *Model) pull(b *git.Branch) tea.Cmd {
	name := b.Name
	moved := false // 작업이 결과를 보내기 전에 기록하고 done에서 읽는다.
	return m.remoteOp(name, "Pulling "+name, "Pulled "+name, func(ctx context.Context, r git.Runner) (err error) {
		if err = git.Fetch(ctx, r); err != nil {
			return err
		}
		moved, err = git.PullFetched(ctx, r, b)
		return err
	}, func(m *Model) string {
		m.fetchFailed = false
		fb, o := m.d.Snap.Get(name), m.d.Ori[name]
		switch {
		case moved:
			return "Pulled"
		case fb == nil || o.Ahead == 0:
			m.activity.result = "Already up to date"
			return m.activity.result
		}
		m.activity.result = "Fetched origin"
		if !pullAsks(o, fb.Root) {
			return "Nothing to pull · push with P"
		}
		m.openPull(fb)
		return "Fetched origin · pick how to pull"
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
	return m.remoteOp(b.Name, "Pushing "+b.Name, "Pushed "+b.Name, func(ctx context.Context, r git.Runner) error { return git.Push(ctx, r, b, force) }, func(*Model) string { return "Pushed" })
}
