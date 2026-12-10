package git

import (
	"path/filepath"
	"testing"
)

func TestWorktreePath(t *testing.T) {
	t.Parallel()
	if got := WorktreePath("/s/shop-backend", "feature/order-history"); got != filepath.FromSlash("/s/shop-backend-order-history") {
		t.Fatalf("got %s", got)
	}
	if got := WorktreePath("/s/repo", "a/b/c"); got != filepath.FromSlash("/s/repo-b-c") {
		t.Fatalf("got %s", got)
	}
	if got := WorktreePath("/s/repo", "solo"); got != filepath.FromSlash("/s/repo-solo") {
		t.Fatalf("got %s", got)
	}
}

func cfg(r interface{ Git(...string) string }, key string) string {
	return r.Git("config", "--get", key)
}

func TestCreateBranchRecords(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	if err := CreateBranch(ctx, Runner{Dir: r.Dir}, "feature/x", "develop"); err != nil {
		t.Fatal(err)
	}
	if r.Git("rev-parse", "feature/x") != r.Git("rev-parse", "develop") {
		t.Fatal("branch not at base")
	}
	if g, d := cfg(r, "branch.feature/x.gh-merge-base"), cfg(r, "branch.feature/x.description"); g != "develop" || d != "PR: develop" {
		t.Fatalf("records %q %q", g, d)
	}
}

func TestAddWorktreeNewBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	p := filepath.Join(r.Root, "work-y")
	if err := AddWorktree(ctx, Runner{Dir: r.Dir}, p, "feature/y", "develop"); err != nil {
		t.Fatal(err)
	}
	if got := r.GitIn(p, "symbolic-ref", "--short", "HEAD"); got != "feature/y" {
		t.Fatalf("HEAD %s", got)
	}
	if g := cfg(r, "branch.feature/y.gh-merge-base"); g != "develop" {
		t.Fatalf("record %q", g)
	}
}

func TestAddWorktreeExistingBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "feature/z", "develop")
	r.Git("config", "branch.feature/z.gh-merge-base", "main")
	p := filepath.Join(r.Root, "work-z")
	if err := AddWorktree(ctx, Runner{Dir: r.Dir}, p, "", "feature/z"); err != nil {
		t.Fatal(err)
	}
	if got := r.GitIn(p, "symbolic-ref", "--short", "HEAD"); got != "feature/z" {
		t.Fatalf("HEAD %s", got)
	}
	if g := cfg(r, "branch.feature/z.gh-merge-base"); g != "main" {
		t.Fatalf("record changed: %q", g)
	}
}

func TestSetBaseKeepsAfterMerge(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "release")
	r.Git("branch", "feature/s", "develop")
	r.Git("config", "branch.feature/s.description", "PR: develop · 머지 뒤: release")
	if err := SetBase(ctx, Runner{Dir: r.Dir}, "feature/s", "release"); err != nil {
		t.Fatal(err)
	}
	if g, d := cfg(r, "branch.feature/s.gh-merge-base"), cfg(r, "branch.feature/s.description"); g != "release" || d != "PR: release · 머지 뒤: release" {
		t.Fatalf("records %q %q", g, d)
	}
	// without a description, write only the PR line
	r.Git("branch", "feature/t", "develop")
	if err := SetBase(ctx, Runner{Dir: r.Dir}, "feature/t", "main"); err != nil {
		t.Fatal(err)
	}
	if d := cfg(r, "branch.feature/t.description"); d != "PR: main" {
		t.Fatalf("desc %q", d)
	}
}

func TestCheckName(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	s := mustLoad(t, r.Dir)
	run := Runner{Dir: r.Dir}
	for name, want := range map[string]string{
		"":            "Enter a name",
		"a b":         "Names can't contain spaces",
		"bad..name":   "git doesn't accept this name",
		"develop":     "This branch already exists",
		"feature/new": "",
	} {
		if got := CheckName(ctx, run, s, name); got != want {
			t.Errorf("%q: got %q want %q", name, got, want)
		}
	}
}
