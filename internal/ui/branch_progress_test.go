package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func branchPane(m *Model) string {
	return ansi.Strip(strings.Join(m.renderTree(m.p.Tree), "\n"))
}

func TestCheckoutProgressFollowsTargetThroughRefresh(t *testing.T) {
	t.Parallel()
	m, _ := realModel(t)
	m.choose("develop")
	work := m.press("space")
	m.choose("main")
	screen := branchPane(m)
	if !strings.Contains(screen, m.spinner()+"  develop") || !strings.Contains(screen, "Checking out develop") {
		t.Fatalf("checkout activity moved with selection:\n%s", screen)
	}
	pump(m, work())
	screen = branchPane(m)
	if m.busyOp != "" || !strings.Contains(screen, "✓ Checked out develop") || m.d.Snap.Here != "develop" {
		t.Fatalf("checkout completion:\n%s", screen)
	}
}

func TestFinishedActionLeavesNoMarkOnTheRow(t *testing.T) {
	t.Parallel()
	m, _ := realModel(t)
	m.choose("develop")
	pump(m, m.press("space")())
	row := ansi.Strip(m.treeLine(m.d.Snap.Get("develop"), 50))
	if n := strings.Count(row, "✓"); n != 1 {
		t.Fatalf("current branch row has %d ✓, want only its own:\n%q", n, row)
	}
	if pane := branchPane(m); !strings.Contains(pane, "✓ Checked out develop") {
		t.Fatalf("result must stay in the footer:\n%s", pane)
	}
}

func TestFetchProgressAndFailureInBranchPane(t *testing.T) {
	t.Parallel()
	m, r := realModel(t)
	sel, names := m.sel, strings.Join(treeNames(m), ",")
	r.Git("remote", "set-url", "origin", r.Root+"/missing.git")
	work := m.press("f")
	if line := ansi.Strip(m.groupLine(50)); !strings.Contains(line, m.spinner()) || !strings.Contains(branchPane(m), "Fetching origin") {
		t.Fatalf("missing origin activity: %s", line)
	}
	pump(m, work())
	if screen := branchPane(m); !strings.Contains(screen, "× Fetching") || m.activity.running {
		t.Fatalf("missing failure:\n%s", screen)
	}
	if out := ansi.Strip(m.View().Content); !strings.Contains(out, "Error") || !strings.Contains(out, "Could not read from remote repository") {
		t.Fatalf("error dialog missing:\n%s", out)
	}
	if m.sel != sel || strings.Join(treeNames(m), ",") != names || m.busyOp != "" {
		t.Fatalf("data changed: sel %s names %v busy %q", m.sel, treeNames(m), m.busyOp)
	}
}

func TestPushProgressAndResultInBranchPane(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "-c", "demo")
	tip := r.Commit("local work")
	m := repoModel(t, r, r.Dir)
	m.choose("demo")
	work := m.press("P")
	m.choose("develop")
	if screen := branchPane(m); !strings.Contains(screen, "Pushing demo") || !strings.Contains(ansi.Strip(m.treeLine(m.d.Snap.Get("demo"), 50)), m.spinner()) {
		t.Fatalf("missing push indicator on demo:\n%s", screen)
	}
	pump(m, work())
	if screen := branchPane(m); !strings.Contains(screen, "✓ Pushed demo") || m.busyOp != "" {
		t.Fatalf("missing push result:\n%s", screen)
	}
	if got := r.GitIn(r.Origin, "rev-parse", "refs/heads/demo"); got != tip {
		t.Fatalf("remote tip %s, want %s", got, tip)
	}
}
