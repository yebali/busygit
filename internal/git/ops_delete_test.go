package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

func planFor(t *testing.T, dir, name string, sc Scope) (*Snapshot, DeletePlan) {
	t.Helper()
	s := mustLoad(t, dir)
	rels, _, err := Classify(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	return s, PlanDelete(s, rels, s.Get(name), sc)
}

// parentChild 는 develop 위의 feature/p와 그 위의 feature/c를 만들고 둘의 기준을 기록한다.
func parentChild(t *testing.T) *gittest.Repo {
	t.Helper()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/p", "develop")
	r.CommitFile("p.txt", "p\n", "p1")
	r.Git("switch", "-q", "-c", "feature/c")
	r.CommitFile("c.txt", "c\n", "c1")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/p.gh-merge-base", "develop")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	r.Git("config", "branch.feature/c.description", "PR: feature/p")
	return r
}

func TestDeleteRewritesChildren(t *testing.T) {
	t.Parallel()
	r := parentChild(t)
	s, p := planFor(t, r.Dir, "feature/p", ScopeLocal)
	if len(p.Children) != 1 || p.Children[0] != "feature/c" || p.NewBase != "develop" || !p.Force {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if r.Git("branch", "--list", "feature/p") != "" {
		t.Fatal("branch still there")
	}
	if g, d := cfg(r, "branch.feature/c.gh-merge-base"), cfg(r, "branch.feature/c.description"); g != "develop" || d != "PR: develop" {
		t.Fatalf("child records %q %q", g, d)
	}
}

func TestDeleteWorktreeOnly(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-w")
	r.Git("worktree", "add", "-q", "-b", "feature/w", wt, "develop")
	s, p := planFor(t, r.Dir, "feature/w", ScopeWorktree)
	if len(p.Children) != 0 {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree folder left: %v", err)
	}
	if r.Git("branch", "--list", "feature/w") == "" {
		t.Fatal("branch should stay")
	}
}

func TestDeleteRemote(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "feature/r", "develop")
	r.Git("push", "-q", "origin", "feature/r")
	s, p := planFor(t, r.Dir, "feature/r", ScopeRemote)
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if out := r.GitIn(r.Origin, "branch", "--list", "feature/r"); out != "" {
		t.Fatalf("origin still has %q", out)
	}
	if r.Git("branch", "--list", "feature/r") != "" {
		t.Fatal("local branch still there")
	}
}

func TestDeleteUnmergedForces(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/u", "develop")
	r.CommitFile("u.txt", "u\n", "u1")
	r.Git("switch", "-q", "main")
	s, p := planFor(t, r.Dir, "feature/u", ScopeLocal)
	if !p.Force {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if r.Git("branch", "--list", "feature/u") != "" {
		t.Fatal("branch still there")
	}
}

// TestDeleteMergedIntoBaseNotHead 에서는 HEAD에 없어도 기준에 병합됐다면 삭제할 수 있다.
func TestDeleteMergedIntoBaseNotHead(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/m", "develop")
	r.CommitFile("m.txt", "m\n", "m1")
	r.Git("switch", "-q", "develop")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "-m", "merge m", "feature/m")
	r.Git("push", "-q", "origin", "develop")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/m.gh-merge-base", "develop")
	s, p := planFor(t, r.Dir, "feature/m", ScopeLocal)
	if p.Force {
		t.Fatalf("merged branch planned as force: %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
}
