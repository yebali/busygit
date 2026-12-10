package ui

import (
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// featureRepo is a repository with feature/a (1 commit) branched from develop and checked out. It also has release.
func featureRepo(t *testing.T) *gittest.Repo {
	r := mainDevelopRepo(t)
	r.Git("branch", "release")
	r.Git("push", "-q", "origin", "release")
	r.Git("switch", "-q", "-c", "feature/a", "develop")
	r.CommitFile("a.txt", "mine\n", "a1")
	r.Git("config", "branch.feature/a.gh-merge-base", "develop")
	return r
}

func TestRebaseConfirmShowsDirection(t *testing.T) {
	t.Parallel()
	r := featureRepo(t)
	m := repoModel(t, r, r.Dir)
	m.choose("release")
	out := drive(t, m, key("r"))
	for _, s := range []string{"branch", "✓ feature/a", "onto", "release", "Sets gh-merge-base to release"} {
		if !strings.Contains(out, s) {
			t.Fatalf("missing %q:\n%s", s, out)
		}
	}
	out = drive(t, m, key("enter"))
	if g := r.Git("config", "--get", "branch.feature/a.gh-merge-base"); g != "release" {
		t.Fatalf("record %q", g)
	}
	if !strings.Contains(out, "Rebased ✓ feature/a onto release") {
		t.Fatalf("toast:\n%s", out)
	}
}

func TestRebaseConflictToast(t *testing.T) {
	t.Parallel()
	r := featureRepo(t)
	r.Git("switch", "-q", "develop")
	r.CommitFile("a.txt", "theirs\n", "d1")
	r.Git("push", "-q", "origin", "develop")
	r.Git("switch", "-q", "feature/a")
	before := r.Git("rev-parse", "HEAD")
	m := repoModel(t, r, r.Dir)
	m.choose("feature/a")
	drive(t, m, key("r"), key("enter"))
	got := ""
	if e, ok := m.mod.(*errBox); ok {
		got = strings.Join(e.lines, "\n")
	}
	for _, s := range []string{"Rebasing feature/a onto develop hit a conflict, so it was undone", "Stopped at", "a1", "Conflicting files: a.txt", "Do the rebase yourself in your editor"} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in toast:\n%s", s, got)
		}
	}
	if r.Git("rev-parse", "HEAD") != before {
		t.Fatal("HEAD moved")
	}
}

func TestMergeDialogDisablesFF(t *testing.T) {
	t.Parallel()
	r := featureRepo(t)
	r.Git("switch", "-q", "develop")
	r.CommitFile("d.txt", "d\n", "d1")
	r.Git("switch", "-q", "feature/a")
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	out := drive(t, m, key("m"))
	for _, s := range []string{"Merge · how?", "merge", "develop · 1 commit", "into", "✓ feature/a", "Not possible: ✓ has 1 commit of its own", "git merge --no-ff develop"} {
		if !strings.Contains(out, s) {
			t.Fatalf("missing %q:\n%s", s, out)
		}
	}
	out = drive(t, m, key("down"), key("down"))
	if !strings.Contains(out, "won't show as merged · delete it with d when done") {
		t.Fatalf("squash note:\n%s", out)
	}
	drive(t, m, key("up"), key("up"))
	out = drive(t, m, key("enter"))
	if ps := strings.Fields(r.Git("rev-list", "--parents", "-n1", "HEAD")); len(ps) != 3 {
		t.Fatalf("no merge commit: %v", ps)
	}
	if !strings.Contains(out, "into ✓ feature/a") {
		t.Fatalf("toast:\n%s", out)
	}
}
