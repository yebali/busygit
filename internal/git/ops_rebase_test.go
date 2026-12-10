package git

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// conflictRepo is a repository where develop and feature/a edited the same line of a.txt differently. feature/a is checked out.
func conflictRepo(t *testing.T) *gittest.Repo {
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.CommitFile("a.txt", "base\n", "a0")
	r.Git("switch", "-q", "-c", "feature/a")
	r.CommitFile("a.txt", "mine\n", "a1")
	r.Git("switch", "-q", "develop")
	r.CommitFile("a.txt", "theirs\n", "d1")
	r.Git("switch", "-q", "feature/a")
	r.Git("config", "branch.feature/a.gh-merge-base", "develop")
	return r
}

func clean(t *testing.T, r *gittest.Repo) {
	t.Helper()
	if st := r.Git("status", "--porcelain"); st != "" {
		t.Fatalf("not clean:\n%s", st)
	}
}

func TestRebaseConflictRollsBack(t *testing.T) {
	t.Parallel()
	r := conflictRepo(t)
	before := r.Git("rev-parse", "HEAD")
	err := Rebase(ctx, r.Dir, &Branch{Name: "feature/a"}, "develop", "", false, "release")
	var c *Conflict
	if !errors.As(err, &c) {
		t.Fatalf("want *Conflict, got %v", err)
	}
	if !slices.Equal(c.Files, []string{"a.txt"}) || !strings.HasSuffix(c.Stop, " a1") || c.Error() != "conflict: a.txt" {
		t.Fatalf("conflict %+v %q", c, c.Error())
	}
	if got := r.Git("rev-parse", "HEAD"); got != before {
		t.Fatalf("HEAD moved %s", got)
	}
	if _, err := os.Stat(r.Git("rev-parse", "--path-format=absolute", "--git-path", "rebase-merge")); !os.IsNotExist(err) {
		t.Fatalf("rebase still in progress: %v", err)
	}
	clean(t, r)
	if g := cfg(r, "branch.feature/a.gh-merge-base"); g != "develop" {
		t.Fatalf("record changed %q", g)
	}
}

func TestRebaseOntoOtherRecords(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "release")
	r.Git("switch", "-q", "develop")
	r.CommitFile("d.txt", "d\n", "d1")
	r.Git("switch", "-q", "-c", "feature/b")
	r.CommitFile("b.txt", "b\n", "b1")
	r.CommitFile("b2.txt", "b\n", "b2")
	if err := Rebase(ctx, r.Dir, &Branch{Name: "feature/b"}, "release", "develop", false, "release"); err != nil {
		t.Fatal(err)
	}
	if n := r.Git("rev-list", "--count", "release..feature/b"); n != "2" {
		t.Fatalf("carried %s commits", n)
	}
	if g := cfg(r, "branch.feature/b.gh-merge-base"); g != "release" {
		t.Fatalf("record %q", g)
	}
}

func TestRebaseFastForwardWhenBehind(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "feature/f", "develop")
	r.Git("switch", "-q", "develop")
	r.CommitFile("d.txt", "d\n", "d1")
	r.Git("switch", "-q", "feature/f")
	if err := Rebase(ctx, r.Dir, &Branch{Name: "feature/f"}, "develop", "", true, ""); err != nil {
		t.Fatal(err)
	}
	if r.Git("rev-parse", "HEAD") != r.Git("rev-parse", "develop") {
		t.Fatal("not fast-forwarded")
	}
}

// mergeRepo creates feature/s (2 commits) branched from develop. With diverge, it adds one more commit to develop as well. develop is checked out.
func mergeRepo(t *testing.T, diverge bool) *gittest.Repo {
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/s", "develop")
	r.CommitFile("s1.txt", "1\n", "s1")
	r.CommitFile("s2.txt", "2\n", "s2")
	r.Git("switch", "-q", "develop")
	if diverge {
		r.CommitFile("d.txt", "d\n", "d1")
	}
	return r
}

func TestMergeHows(t *testing.T) {
	t.Parallel()
	t.Run("commit", func(t *testing.T) {
		r := mergeRepo(t, true)
		if err := Merge(ctx, r.Dir, "develop", "feature/s", MergeCommit); err != nil {
			t.Fatal(err)
		}
		if ps := strings.Fields(r.Git("rev-list", "--parents", "-n1", "HEAD")); len(ps) != 3 {
			t.Fatalf("parents %v", ps)
		}
	})
	t.Run("ff", func(t *testing.T) {
		r := mergeRepo(t, false)
		if err := Merge(ctx, r.Dir, "develop", "feature/s", MergeFF); err != nil {
			t.Fatal(err)
		}
		if r.Git("rev-parse", "HEAD") != r.Git("rev-parse", "feature/s") {
			t.Fatal("not at src")
		}
	})
	t.Run("squash", func(t *testing.T) {
		r := mergeRepo(t, true)
		if err := Merge(ctx, r.Dir, "develop", "feature/s", MergeSquash); err != nil {
			t.Fatal(err)
		}
		if s := r.Git("log", "-1", "--format=%s"); s != "Squash feature/s" {
			t.Fatalf("subject %q", s)
		}
		if ps := strings.Fields(r.Git("rev-list", "--parents", "-n1", "HEAD")); len(ps) != 2 {
			t.Fatalf("parents %v", ps)
		}
		clean(t, r)
	})
	t.Run("pick", func(t *testing.T) {
		r := mergeRepo(t, true)
		before := r.Git("rev-parse", "HEAD")
		if err := Merge(ctx, r.Dir, "develop", "feature/s", MergePick); err != nil {
			t.Fatal(err)
		}
		if n := r.Git("rev-list", "--count", before+"..HEAD"); n != "2" {
			t.Fatalf("picked %s", n)
		}
		if ps := strings.Fields(r.Git("rev-list", "--parents", "-n1", "HEAD")); len(ps) != 2 {
			t.Fatalf("parents %v", ps)
		}
	})
}

func TestMergeConflictRollsBack(t *testing.T) {
	t.Parallel()
	for _, how := range []MergeHow{MergeCommit, MergeSquash, MergePick} {
		r := conflictRepo(t)
		r.Git("switch", "-q", "develop")
		before := r.Git("rev-parse", "HEAD")
		err := Merge(ctx, r.Dir, "develop", "feature/a", how)
		var c *Conflict
		if !errors.As(err, &c) || !slices.Equal(c.Files, []string{"a.txt"}) {
			t.Fatalf("how %d: want conflict on a.txt, got %v", how, err)
		}
		if got := r.Git("rev-parse", "HEAD"); got != before {
			t.Fatalf("how %d: HEAD moved", how)
		}
		for _, ref := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD"} {
			if _, err := r.Try(r.Dir, "rev-parse", "-q", "--verify", ref); err == nil {
				t.Fatalf("how %d: %s left", how, ref)
			}
		}
		clean(t, r)
	}
}

// Even if restacking stops at an empty commit (no conflict files), no intermediate state is left behind.
func TestMergePickEmptyRollsBack(t *testing.T) {
	t.Parallel()
	r := mergeRepo(t, false)
	r.CommitFile("s1.txt", "1\n", "same change on develop")
	before := r.Git("rev-parse", "HEAD")
	if err := Merge(ctx, r.Dir, "develop", "feature/s", MergePick); err == nil {
		t.Fatal("want error")
	}
	if _, err := r.Try(r.Dir, "rev-parse", "-q", "--verify", "CHERRY_PICK_HEAD"); err == nil {
		t.Fatal("cherry-pick left in progress")
	}
	if r.Git("rev-parse", "HEAD") != before {
		t.Fatal("HEAD moved")
	}
	clean(t, r)
}
