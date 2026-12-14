package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// TestClassifyIndirectMerge 에서는 I-1 다른 사람이 PR에 커밋을 추가해 로컬 끝 커밋이 병합의 두 번째 부모와 달라도 병합으로 판단한다.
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

// TestLoadBusyRebaseOtherWorktree 에서는 I-4 다른 작업 트리가 리베이스 중이면 HEAD가 분리돼도 해당 브랜치에 작업 트리와 진행 상태를 연결한다.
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

// TestMergePickSequencerRollsBack 에서는 I-5 병합 커밋에서 재배치가 멈추면 앞서 쌓은 커밋도 되돌린다.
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

// TestDeleteFailureKeepsChildren 에서는 I-6 삭제에 실패하면 자식의 기록을 바꾸지 않는다.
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

// TestRunnerEnv 에서는 I-9 Git은 터미널에서 비밀번호를 묻지 않는다. authErr가 접근 거부를 알아보도록 로케일과 무관하게 영어 메시지를 쓴다.
func TestRunnerEnv(t *testing.T) {
	t.Parallel()
	env := Runner{}.cmd(ctx, "version").Env
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"} {
		if !slices.Contains(env, want) {
			t.Fatalf("%s missing", want)
		}
	}
}

// TestDiffIgnoresUserDiffConfig 에서는 M1 diff.external과 color.ui=always 설정에서도 변경 내용을 읽는다.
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
