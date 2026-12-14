package git

import (
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// divergedDevelop 은 로컬과 원격 develop에 각각 커밋을 추가하고 원격을 가져온 상태다.
func divergedDevelop(t *testing.T) (r *gittest.Repo, local, remote string) {
	r = mainDevelop(t)
	r.Git("switch", "-q", "develop")
	local = r.CommitFile("local.txt", "local\n", "local")
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	remote = r.CommitFileIn(c, "remote.txt", "remote\n", "remote")
	r.GitIn(c, "push", "-q", "origin", "develop")
	r.Git("fetch", "-q", "origin")
	return r, local, remote
}

func TestResetToOriginCheckedOutKeepsUncommitted(t *testing.T) {
	t.Parallel()
	r, local, remote := divergedDevelop(t)
	r.Write(r.Dir, "f1.txt", "edited\n") // 초기화해도 유지할 파일
	s := mustLoad(t, r.Dir)
	if err := ResetToOrigin(ctx, Runner{Dir: s.Top}, s.Get("develop")); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("rev-parse", "develop"); got != remote {
		t.Fatalf("develop at %s, want origin's %s", got, remote)
	}
	if st := r.Git("status", "--porcelain"); st != " M f1.txt" {
		t.Fatalf("status %q", st)
	}
	if got := r.Git("rev-parse", "develop@{1}"); got != local {
		t.Fatalf("reflog has %s, want the old tip %s", got, local)
	}
}

// TestResetToOriginKeepRefusesOverwrite 에서는 미커밋 파일을 덮어써야 하면 reset --keep은 아무것도 바꾸지 않는다.
func TestResetToOriginKeepRefusesOverwrite(t *testing.T) {
	t.Parallel()
	r, local, _ := divergedDevelop(t)
	r.Write(r.Dir, "local.txt", "edited\n")
	s := mustLoad(t, r.Dir)
	if err := ResetToOrigin(ctx, Runner{Dir: s.Top}, s.Get("develop")); err == nil {
		t.Fatal("reset went over an uncommitted change")
	}
	if r.Git("rev-parse", "HEAD") != local || r.Git("status", "--porcelain") != " M local.txt" {
		t.Fatal("a refused reset moved the branch or the files")
	}
}

// TestResetToOriginCheckedOutMoved 에서는 브랜치를 읽은 뒤 생긴 커밋을 삭제하지 않는다.
func TestResetToOriginCheckedOutMoved(t *testing.T) {
	t.Parallel()
	r, _, _ := divergedDevelop(t)
	s := mustLoad(t, r.Dir)
	newer := r.Commit("made after the read")
	if err := ResetToOrigin(ctx, Runner{Dir: s.Top}, s.Get("develop")); err == nil {
		t.Fatal("reset dropped a commit it was not shown")
	}
	if r.Git("rev-parse", "HEAD") != newer {
		t.Fatal("HEAD moved")
	}
}

func TestResetToOriginNotCheckedOut(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/x")
	r.Git("push", "-q", "origin", "feature/x")
	local := r.Commit("x local")
	r.Git("switch", "-q", "main")
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "feature/x")
	remote := r.CommitIn(c, "x remote")
	r.GitIn(c, "push", "-q", "origin", "feature/x")
	r.Git("fetch", "-q", "origin")
	s := mustLoad(t, r.Dir)
	b := s.Get("feature/x")

	stale := *b
	stale.Tip = r.Git("rev-parse", "main")
	if err := ResetToOrigin(ctx, Runner{Dir: s.Top}, &stale); err == nil {
		t.Fatal("update-ref ignored the old value")
	}
	if r.Git("rev-parse", "feature/x") != local {
		t.Fatal("a refused reset moved the branch")
	}

	if err := ResetToOrigin(ctx, Runner{Dir: s.Top}, b); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("rev-parse", "feature/x"); got != remote {
		t.Fatalf("feature/x at %s, want origin's %s", got, remote)
	}
	if got := r.Git("rev-parse", "feature/x@{1}"); got != local {
		t.Fatalf("reflog has %s, want the old tip %s", got, local)
	}
	clean(t, r)
}
