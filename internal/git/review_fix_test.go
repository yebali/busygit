package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// I-1: if a PR branch is merged after someone else's fix commits were added to it, the local tip is not the merge commit's second parent. It still counts as merged.
func TestClassifyIndirectMerge(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/a", "develop")
	r.CommitFile("a.txt", "a\n", "a1")
	r.Git("switch", "-q", "-c", "tmp")
	r.CommitFile("fix.txt", "f\n", "review fix")
	r.Git("switch", "-q", "develop")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "-m", "Merge pull request #9 from feature/a", "tmp")
	m := r.Git("rev-parse", "HEAD")
	r.Git("push", "-q", "origin", "develop")
	r.Git("branch", "-D", "tmp")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/a.gh-merge-base", "develop")
	_, rel, _ := classify(t, r.Dir)
	if got := rel["feature/a"]; got.Kind != KindMerged || got.MergeHash != m || got.PR != "#9" {
		t.Fatalf("rel %+v (merge %s)", got, m)
	}
}

// I-4: if another worktree is mid-rebase (detached HEAD), that branch gets the worktree and 'rebase in progress' attached.
func TestLoadBusyRebaseOtherWorktree(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.CommitFile("a.txt", "base\n", "a0")
	wt := filepath.Join(r.Root, "work-a")
	r.Git("worktree", "add", "-q", "-b", "feature/a", wt, "develop")
	r.CommitFileIn(wt, "a.txt", "mine\n", "a1")
	r.CommitFile("a.txt", "theirs\n", "d1")
	if _, err := r.Try(wt, "rebase", "develop"); err == nil {
		t.Fatal("rebase should conflict")
	}
	s := mustLoad(t, r.Dir)
	b := s.Get("feature/a")
	if b.WT == nil || !b.WT.Busy || b.WT.Path != wt {
		t.Fatalf("wt %+v", b.WT)
	}
}

// I-5: if the range to restack contains a merge commit and stops midway, even what was stacked earlier is rolled back.
func TestMergePickSequencerRollsBack(t *testing.T) {
	t.Parallel()
	r := mergeRepo(t, true)
	r.Git("switch", "-q", "-c", "side", "feature/s")
	r.CommitFile("side.txt", "x\n", "side")
	r.Git("switch", "-q", "feature/s")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	r.Git("switch", "-q", "develop")
	before := r.Git("rev-parse", "HEAD")
	if err := Merge(ctx, r.Dir, "develop", "feature/s", MergePick); err == nil {
		t.Fatal("want error")
	}
	if r.Git("rev-parse", "HEAD") != before {
		t.Fatal("HEAD moved")
	}
	if _, err := os.Stat(r.Git("rev-parse", "--path-format=absolute", "--git-path", "sequencer")); !os.IsNotExist(err) {
		t.Fatalf("sequencer left: %v", err)
	}
	clean(t, r)
}

// I-6: if deletion fails, the children's records are not changed.
func TestDeleteFailureKeepsChildren(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-p")
	r.Git("worktree", "add", "-q", "-b", "feature/p", wt, "develop")
	r.Git("worktree", "lock", wt)
	r.Git("branch", "feature/c", "feature/p")
	r.Git("config", "branch.feature/p.gh-merge-base", "develop")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	s, p := planFor(t, r.Dir, "feature/p", ScopeLocal)
	if _, _, err := Delete(ctx, s, p, nil); err == nil {
		t.Fatal("locked worktree remove should fail")
	}
	if g := cfg(r, "branch.feature/c.gh-merge-base"); g != "feature/p" {
		t.Fatalf("child record rewritten: %q", g)
	}
}

// I-9: git does not ask for a password on the terminal (it fails instead of covering the screen).
// Its messages stay English whatever the user's locale, so authErr recognizes a refused login.
func TestRunnerEnv(t *testing.T) {
	t.Parallel()
	env := Runner{}.cmd(ctx, "version").Env
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"} {
		if !slices.Contains(env, want) {
			t.Fatalf("%s missing", want)
		}
	}
}

// M1: changes are still read even with user settings (diff.external, color.ui=always).
func TestDiffIgnoresUserDiffConfig(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.CommitFile("a.txt", "1\n", "c1")
	h := r.CommitFile("a.txt", "1\n2\n", "c2")
	r.Git("config", "diff.external", "/bin/echo")
	r.Git("config", "color.ui", "always")
	fs, err := CommitFiles(ctx, Runner{Dir: r.Dir}, h)
	if err != nil || len(fs) != 1 || fs[0].Add != 1 {
		t.Fatalf("files %+v err %v", fs, err)
	}
	d, err := CommitDiff(ctx, Runner{Dir: r.Dir}, h, fs[0])
	if err != nil || d.Total != 1 {
		t.Fatalf("commit diff %+v err %v", d, err)
	}
	r.Write(r.Dir, "a.txt", "1\n2\n3\n")
	d, err = WorktreeDiff(ctx, Runner{Dir: r.Dir}, FileChange{Path: "a.txt", Status: 'M'})
	if err != nil || d.Total != 1 || !strings.HasPrefix(d.Lines[0].Text, "@@") && d.Lines[0].Kind != '@' {
		t.Fatalf("worktree diff %+v err %v", d, err)
	}
}
