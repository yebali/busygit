package ui

import (
	"maps"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/gittest"
	"github.com/yebali/busygit/internal/state"
)

// realModel builds a Model from a gittest repository (main, develop, pushed to origin).
func realModel(t *testing.T) (*Model, *gittest.Repo) {
	t.Helper()
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "develop")
	r.Git("push", "-q", "origin", "main", "develop")
	m, err := New(r.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	drive(t, m, tea.WindowSizeMsg{Width: 160, Height: 50})
	return m, r
}

func TestFetchFailureKeepsData(t *testing.T) {
	m, r := realModel(t)
	sel, names := m.sel, strings.Join(treeNames(m), ",")
	r.Git("remote", "set-url", "origin", r.Root+"/nope.git")
	out := drive(t, m, key("f"))
	if !strings.Contains(out, "Error") || !strings.Contains(out, "Could not read from remote repository") {
		t.Fatalf("error toast missing:\n%s", out)
	}
	if m.sel != sel || strings.Join(treeNames(m), ",") != names || m.busyOp != "" {
		t.Fatalf("data changed: sel %s names %v busy %q", m.sel, treeNames(m), m.busyOp)
	}
}

func TestFetchOK(t *testing.T) {
	m, r := realModel(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")
	out := drive(t, m, key("f"))
	if !strings.Contains(out, "Fetched from origin") || !strings.Contains(out, "1 new commit") {
		t.Fatalf("toast missing:\n%s", out)
	}
	if o := m.d.Ori["develop"]; o.Kind != git.OriIn {
		t.Fatalf("develop ori %+v", o)
	}
}

func TestPushDivergedAsksConfirm(t *testing.T) {
	d := fakeData()
	d.Snap.Get("feature/cart").Origin = hx("c2")
	d.Ori["feature/cart"] = git.OriRel{Kind: git.OriDiv, Ahead: 1, Behind: 1}
	m := fakeWith(d, 160, 50)
	m.choose("feature/cart")
	out := drive(t, m, key("P"))
	if !strings.Contains(out, "Diverged from the remote") || !strings.Contains(out, "Push with --force-with-lease?") || !strings.Contains(out, "enter Push") {
		t.Fatalf("confirm missing:\n%s", out)
	}
	out = drive(t, m, key("esc"))
	if m.mod != nil || m.busyOp != "" || strings.Contains(out, "Diverged from the remote") {
		t.Fatal("esc should close without pushing")
	}
}

func TestBusyBlocksSecondOp(t *testing.T) {
	m := fakeWith(fakeData(), 160, 50)
	m.busyOp = "Fetching"
	if out := drive(t, m, key("f")); !strings.Contains(out, "Already working on it") {
		t.Fatal("second op should be blocked")
	}
}

// The gh account that reached an origin is kept per origin across runs, and dropped once the configured credentials work again.
func TestRememberAccount(t *testing.T) {
	m, _ := stateModel(t)
	const o = "https://github.com/o/r.git"
	saved := func() map[string]string { return state.LoadMap(accountsPath(m.statePath)) }
	m.rememberAccount(o, "me")
	m.rememberAccount("", "me") // not https: nothing to remember by
	if want := map[string]string{o: "me"}; !maps.Equal(m.accounts, want) || !maps.Equal(saved(), want) {
		t.Fatalf("remembered %v, saved %v", m.accounts, saved())
	}
	m.rememberAccount(o, "")
	if len(m.accounts) != 0 || len(saved()) != 0 {
		t.Fatalf("forgot %v, saved %v", m.accounts, saved())
	}
}

// The focused tab fetches by itself once its last fetch is older than fetchEvery: quietly, and the poll then rereads what moved.
// A failure shows only next to "last fetch" and is retried no sooner than fetchEvery.
func TestAutoFetch(t *testing.T) {
	m, r := realModel(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")

	out := drive(t, m, pollTick{}) // never fetched: fetch now
	if o := m.d.Ori["develop"]; o.Kind != git.OriIn || m.bgFetch || m.fetchFailed || strings.Contains(out, "Fetched") {
		t.Fatalf("after auto fetch: develop %+v, running %v, failed %v\n%s", o, m.bgFetch, m.fetchFailed, out)
	}
	started := m.bgFetchAt
	now = now.Add(fetchEvery - time.Second)
	if drive(t, m, pollTick{}); m.bgFetchAt != started {
		t.Fatal("fetched again before fetchEvery")
	}

	r.Git("remote", "set-url", "origin", r.Root+"/nope.git")
	now = now.Add(fetchEvery)
	out = drive(t, m, pollTick{})
	if !m.fetchFailed || !strings.Contains(out, "fetch failed") || strings.Contains(out, "Error") {
		t.Fatalf("failure: failed %v\n%s", m.fetchFailed, out)
	}
	failedAt := m.bgFetchAt
	now = now.Add(time.Minute)
	if drive(t, m, pollTick{}); m.bgFetchAt != failedAt {
		t.Fatal("retried a failed fetch before fetchEvery")
	}
}

// While a background fetch runs, commands that reach origin wait instead of racing it for the same refs.
func TestBackgroundFetchHoldsRemoteOps(t *testing.T) {
	m := fakeWith(fakeData(), 160, 50)
	m.bgFetch = true
	if out := drive(t, m, key("f")); !strings.Contains(out, "Already fetching") || m.busyOp != "" {
		t.Fatalf("f during a background fetch:\n%s", out)
	}
	m.remoteOp("main", "Pushing main", "Pushed main", nil, nil)
	if out := drive(t, m); !strings.Contains(out, "Fetching in the background") || m.busyOp != "" {
		t.Fatalf("remote op during a background fetch:\n%s", out)
	}
}

// p on a checked-out branch fetches first, like git pull: it takes commits origin got after the last fetch too.
func TestPullFetchesFirst(t *testing.T) {
	m, r := realModel(t)
	c := r.Clone()
	r.CommitIn(c, "seen")
	r.GitIn(c, "push", "-q", "origin", "main")
	r.Git("fetch", "-q", "origin")
	drive(t, m, tea.FocusMsg{}) // reread: main shows ↓1
	newest := r.CommitIn(c, "not fetched yet")
	r.GitIn(c, "push", "-q", "origin", "main")
	m.choose("main")
	if out := drive(t, m, key("p")); !strings.Contains(out, "Pulled") {
		t.Fatalf("no pull:\n%s", out)
	}
	if got := r.Git("rev-parse", "main"); got != newest {
		t.Fatalf("main at %s, want %s", got, newest)
	}
}

// A fetch made a moment ago, by f or outside busygit, counts: no background fetch until it is fetchEvery old.
func TestAutoFetchWaitsAfterRecentFetch(t *testing.T) {
	m, r := realModel(t)
	r.Git("fetch", "-q", "origin")
	drive(t, m, tea.FocusMsg{}) // reread: last fetch just now
	if drive(t, m, pollTick{}); !m.bgFetchAt.IsZero() {
		t.Fatal("fetched right after a fetch")
	}
}
