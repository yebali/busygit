package ui

import (
	"maps"
	"strings"
	"testing"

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
