package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// mainDevelop 은 c1이 있는 main과 develop을 만들고 둘 다 푸시한다.
func mainDevelop(t *testing.T) *gittest.Repo {
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "develop")
	r.Git("push", "-q", "origin", "main", "develop")
	return r
}

func mustLoad(t *testing.T, dir string) *Snapshot {
	t.Helper()
	s, err := Load(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLoadReadsBranchesWorktreesRecords(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-a")
	r.Git("worktree", "add", "-q", "-b", "feature/a", wt, "develop")
	r.Write(wt, "new.txt", "x\n")
	r.Git("config", "branch.feature/a.gh-merge-base", "develop")
	r.Git("config", "branch.feature/a.description", "PR: develop")

	s := mustLoad(t, r.Dir)
	if s.Here != "main" || s.Name != "work" || s.Top != r.Dir || s.Dir != r.Dir {
		t.Fatalf("here=%q name=%q top=%q dir=%q", s.Here, s.Name, s.Top, s.Dir)
	}
	d := s.Get("develop")
	if d == nil || !d.Root || d.Origin == "" || d.Origin != d.Tip {
		t.Fatalf("develop=%+v", d)
	}
	checkLinkedBranch(t, s, wt)
	if s.HereBranch() != s.Get("main") || !s.Get("main").WT.Main {
		t.Fatalf("here branch=%+v", s.HereBranch())
	}
}

func TestLoadGoneUpstream(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/b")
	r.Commit("b1")
	r.Git("push", "-q", "-u", "origin", "feature/b")
	r.Git("switch", "-q", "main")
	r.Git("push", "-q", "origin", "--delete", "feature/b")
	b := mustLoad(t, r.Dir).Get("feature/b")
	if !b.Gone || b.Origin != "" {
		t.Fatalf("b=%+v", b)
	}
}

func TestLoadDetachedHead(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "--detach")
	s := mustLoad(t, r.Dir)
	if s.Here != "" || s.HereBranch() != nil {
		t.Fatalf("here=%q", s.Here)
	}
}

func TestLoadNotRepo(t *testing.T) {
	t.Parallel()
	gittest.New(t) // 환경만 고정한다.
	if _, err := Load(ctx, t.TempDir()); !errors.Is(err, ErrNotRepo) {
		t.Fatalf("err=%v", err)
	}
}

func TestLoadBusyWorktree(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.CommitFile("a.txt", "1\n", "a1")
	r.Git("switch", "-q", "-c", "x")
	r.CommitFile("a.txt", "x\n", "ax")
	r.Git("switch", "-q", "main")
	r.CommitFile("a.txt", "m\n", "am")
	if _, err := r.Try(r.Dir, "merge", "x"); err == nil {
		t.Fatal("merge should conflict")
	}
	if w := mustLoad(t, r.Dir).Get("main").WT; !w.Busy {
		t.Fatalf("wt=%+v", w)
	}
}

func TestLoadSkipsPrunableWorktree(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-gone")
	r.Git("worktree", "add", "-q", "-b", "feature/gone", wt)
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	s := mustLoad(t, r.Dir)
	if b := s.Get("feature/gone"); b == nil || b.WT != nil {
		t.Fatalf("b=%+v", b)
	}
	if len(s.Worktrees) != 1 {
		t.Fatalf("worktrees=%d", len(s.Worktrees))
	}
}

func TestLoadNoOriginOneRoot(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Git("remote", "remove", "origin")
	r.Commit("c1")
	s := mustLoad(t, r.Dir)
	if m := s.Get("main"); m == nil || m.Origin != "" || !m.Root || len(s.Branches) != 1 {
		t.Fatalf("branches=%+v", s.Branches)
	}
}

func TestLoadEmptyRepo(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	s := mustLoad(t, r.Dir)
	if len(s.Branches) != 0 || s.HereBranch() != nil {
		t.Fatalf("s=%+v", s)
	}
}

func checkLinkedBranch(t *testing.T, s *Snapshot, wt string) {
	t.Helper()
	a := s.Get("feature/a")
	if a == nil || a.WT == nil || a.WT.Path != wt || a.WT.Dirty != 1 || a.WT.Main {
		t.Fatalf("feature/a=%+v wt=%+v", a, a.WT)
	}
	if a.Base != "develop" || !a.Recorded || a.Desc != "PR: develop" || a.Origin != "" || a.Root {
		t.Fatalf("feature/a=%+v", a)
	}
}
