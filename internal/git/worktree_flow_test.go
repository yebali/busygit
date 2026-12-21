package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

func TestLinkedWorktreeRebaseMergeAndCleanup(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	base := r.Git("rev-parse", "HEAD")
	const name = "feature/stack"
	path := filepath.Join(r.Root, "기능 [work tree]")
	if err := AddWorktree(ctx, Runner{Dir: r.Dir}, path, name, "develop"); err != nil {
		t.Fatal(err)
	}
	r.CommitFileIn(path, "feature.txt", "feature change\n", "feature")
	next := r.CommitFile("base.txt", "base change\n", "advance develop")
	s := mustLoad(t, path)
	b := s.HereBranch()
	if b == nil || b.Name != name || b.Base != "develop" || !b.Recorded {
		t.Fatalf("linked worktree branch: %+v", b)
	}
	if err := Rebase(ctx, path, b, "develop", "", false, "develop"); err != nil {
		t.Fatal(err)
	}
	tip := r.GitIn(path, "rev-parse", "HEAD")
	if r.GitIn(path, "rev-parse", "HEAD^") != next || r.Git("rev-parse", "HEAD") != next {
		t.Fatal("restacking moved the base or used the wrong parent")
	}
	if err := Merge(ctx, r.Dir, "develop", name, MergeCommit); err != nil {
		t.Fatal(err)
	}
	merged := r.Git("rev-parse", "HEAD")
	if r.Git("rev-parse", "HEAD^2") != tip || r.Git("show", "HEAD:feature.txt") != "feature change" {
		t.Fatal("merge lost the feature tip or content")
	}
	checkMergedWorktreeCleanup(t, r, name, path, merged, base)
}

func checkMergedWorktreeCleanup(t *testing.T, r *gittest.Repo, name, path, merged, base string) {
	t.Helper()
	r.Git("push", "-q", "origin", "develop")
	s, plan := planFor(t, r.Dir, name, ScopeLocal)
	if plan.Force {
		t.Fatal("merged branch classified as requiring force")
	}
	if _, _, _, err := Delete(ctx, s, plan, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) || r.Git("branch", "--list", name) != "" {
		t.Fatal("cleanup left the feature worktree or branch")
	}
	if r.Git("rev-parse", "develop") != merged || r.Git("rev-parse", "main") != base {
		t.Fatal("cleanup modified surviving branches")
	}
}
