package git

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

type kinds struct {
	r  *gittest.Repo
	mm string
}

// classifyRepo builds a repository for the classification tests:
// develop d1 → feature/behind (no commits)·feature/ahead (a1 a2)·feature/merged (m1), develop gets d2 and merge #7 (=mm),
// then feature/same (develop), feature/stack (s1 on top of feature/ahead, recorded feature/ahead).
func classifyRepo(t *testing.T) kinds {
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.Commit("d1")
	r.Git("push", "-q", "origin", "develop")
	r.Git("branch", "feature/behind")
	r.Git("switch", "-q", "-c", "feature/ahead")
	k := kinds{r: r}
	r.Commit("a1")
	r.Commit("a2")
	r.Git("switch", "-q", "-c", "feature/merged", "develop")
	r.Commit("m1")
	r.Git("switch", "-q", "develop")
	r.Commit("d2")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "feature/merged", "-m", "Merge pull request #7 from feature/merged")
	k.mm = r.Git("rev-parse", "HEAD")
	r.Git("push", "-q", "origin", "develop")
	r.Git("branch", "feature/same")
	r.Git("switch", "-q", "-c", "feature/stack", "feature/ahead")
	r.Commit("s1")
	r.Git("config", "branch.feature/stack.gh-merge-base", "feature/ahead")
	r.Git("switch", "-q", "main")
	return k
}

func classify(t *testing.T, dir string) (*Snapshot, map[string]Rel, map[string]OriRel) {
	t.Helper()
	s := mustLoad(t, dir)
	rel, ori, err := Classify(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	return s, rel, ori
}

func TestClassifyKinds(t *testing.T) {
	t.Parallel()
	k := classifyRepo(t)
	_, rel, _ := classify(t, k.r.Dir)
	if got := rel["feature/same"]; got.Kind != KindSame {
		t.Errorf("same=%+v", got)
	}
	if got := rel["feature/behind"]; got.Kind != KindBehind || got.Behind != 3 || got.Ahead != 0 {
		t.Errorf("behind=%+v", got)
	}
	if got := rel["feature/ahead"]; got.Kind != KindAhead || got.Ahead != 2 || got.Behind != 3 || got.Against != "origin/develop" {
		t.Errorf("ahead=%+v", got)
	}
	if got := rel["feature/merged"]; got.Kind != KindMerged || got.PR != "#7" || got.MergeHash != k.mm {
		t.Errorf("merged=%+v", got)
	}
	if got := rel["feature/stack"]; got.Kind != KindAhead || got.Against != "feature/ahead" || got.Ahead != 1 || got.Behind != 0 {
		t.Errorf("stack=%+v", got)
	}
	if got := rel["develop"]; got.Kind != KindRoot || got.Against != "origin/develop" || got.Ahead != 0 || got.Behind != 0 {
		t.Errorf("develop=%+v", got)
	}
}

func TestClassifyRootAgainstOrigin(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "x1")
	r.GitIn(c, "push", "-q", "origin", "develop")
	r.Git("fetch", "-q", "origin")
	_, rel, _ := classify(t, r.Dir)
	if got := rel["develop"]; got.Kind != KindRoot || got.Behind != 1 || got.Ahead != 0 {
		t.Fatalf("develop=%+v", got)
	}
}

func TestClassifyNoOriginUsesLocalRoot(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Git("remote", "remove", "origin")
	r.Commit("c1")
	r.Git("switch", "-q", "-c", "develop")
	r.Git("switch", "-q", "-c", "feature/x")
	r.Commit("x1")
	_, rel, ori := classify(t, r.Dir)
	if got := rel["feature/x"]; got.Against != "develop" || got.Kind != KindAhead || got.Ahead != 1 {
		t.Fatalf("x=%+v", got)
	}
	if ori["feature/x"].Kind != OriNone {
		t.Fatalf("ori=%+v", ori["feature/x"])
	}
}

func TestEstimateBase(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "release")
	r.Git("switch", "-q", "-c", "develop")
	r.Commit("d1")
	for _, n := range []string{"hotfix/x", "bugfix/y", "z"} {
		r.Git("switch", "-q", "-c", n, "main")
		r.Commit(n)
	}
	r.Git("switch", "-q", "-c", "feature/q", "develop")
	r.Commit("q1")
	s := mustLoad(t, r.Dir)
	for n, want := range map[string]string{"hotfix/x": "main", "bugfix/y": "release", "z": "develop", "feature/q": "develop"} {
		if b := s.Get(n); b.Base != want || b.Recorded {
			t.Errorf("%s base=%q recorded=%v want %q", n, b.Base, b.Recorded, want)
		}
	}
}

func TestRecordPointsToDeletedBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.Commit("d1")
	r.Git("switch", "-q", "-c", "feature/p")
	r.Commit("p1")
	r.Git("switch", "-q", "-c", "feature/c")
	r.Commit("c1x")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	r.Git("switch", "-q", "main")
	r.Git("branch", "-q", "-D", "feature/p")
	if b := mustLoad(t, r.Dir).Get("feature/c"); b.Base != "develop" || b.Recorded {
		t.Fatalf("c=%+v", b)
	}
}

func TestOriRelKinds(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	mk := func(n string) {
		r.Git("switch", "-q", "-c", n, "develop")
		r.Commit(n + "0")
	}
	for _, n := range []string{"feature/s", "feature/i", "feature/o", "feature/d"} {
		mk(n)
		r.Git("push", "-q", "origin", n)
	}
	mk("feature/n")
	mk("feature/g")
	r.Git("push", "-q", "-u", "origin", "feature/g")
	r.Git("push", "-q", "origin", "--delete", "feature/g")
	r.GitIn(c, "fetch", "-q")
	for _, n := range []string{"feature/i", "feature/d"} {
		r.GitIn(c, "switch", "-q", n)
		r.CommitIn(c, n+"-remote")
		r.GitIn(c, "push", "-q", "origin", n)
	}
	for _, n := range []string{"feature/o", "feature/d"} {
		r.Git("switch", "-q", n)
		r.Commit(n + "-local")
	}
	r.Git("switch", "-q", "main")
	r.Git("fetch", "-q", "origin")
	_, _, ori := classify(t, r.Dir)
	want := map[string]OriRel{
		"feature/s": {Kind: OriSame},
		"feature/i": {Kind: OriIn, Behind: 1},
		"feature/o": {Kind: OriOut, Ahead: 1},
		"feature/d": {Kind: OriDiv, Ahead: 1, Behind: 1},
		"feature/n": {Kind: OriNone},
		"feature/g": {Kind: OriGone},
	}
	for n, w := range want {
		if ori[n] != w {
			t.Errorf("%s=%+v want %+v", n, ori[n], w)
		}
	}
}

func TestOrderedGroups(t *testing.T) {
	t.Parallel()
	k := classifyRepo(t)
	k.r.Git("worktree", "add", "-q", "-b", "feature/behind-wt", filepath.Join(k.r.Root, "work-bw"), "develop~1")
	s, rel, _ := classify(t, k.r.Dir)
	var names []string
	for _, b := range Ordered(s.Branches, rel) {
		names = append(names, b.Name)
	}
	at := func(n string) int { return slices.Index(names, n) }
	if len(names) != len(s.Branches) || names[len(names)-1] != "feature/merged" || at("feature/behind") != len(names)-2 {
		t.Fatalf("order=%v", names)
	}
	// roots and branches with a worktree are in the in-progress group even when behind
	for _, n := range []string{"develop", "feature/ahead", "feature/same", "feature/stack", "feature/behind-wt"} {
		if at(n) < 0 || at(n) > at("feature/behind") {
			t.Fatalf("%s should be in the working group: %v", n, names)
		}
	}
}
