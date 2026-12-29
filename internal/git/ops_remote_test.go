package git

import (
	"errors"
	"testing"
)

func TestDivergenceProtectsBothHistories(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	local := r.CommitFile("local", "local work", "local")
	other := r.Clone()
	r.GitIn(other, "switch", "-q", "develop")
	remote := r.CommitFileIn(other, "remote", "someone else's work", "remote")
	r.GitIn(other, "push", "-q", "origin", "develop")
	s := mustLoad(t, r.Dir)
	b, runner := s.Get("develop"), Runner{Dir: r.Dir}
	if err := Push(ctx, runner, b, true); err == nil {
		t.Fatal("force-with-lease accepted a stale tracking ref")
	}
	if err := Fetch(ctx, runner); err != nil {
		t.Fatal(err)
	}
	if moved, err := PullFetched(ctx, runner, b); moved || err != nil {
		t.Fatalf("pull fast-forwarded diverged histories: moved %v, err %v", moved, err)
	}
	if r.Git("rev-parse", "HEAD") != local || r.GitIn(r.Origin, "rev-parse", "develop") != remote {
		t.Fatal("a rejected operation moved a branch tip")
	}
	clean(t, r)
}

func TestPullFastForwardCheckedOut(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")
	r.Git("switch", "-q", "develop")
	r.Git("fetch", "-q", "origin")
	s := mustLoad(t, r.Dir)
	if moved, err := PullFetched(ctx, Runner{Dir: r.Dir}, s.Get("develop")); !moved || err != nil {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	if got, want := r.Git("rev-parse", "develop"), r.Git("rev-parse", "origin/develop"); got != want {
		t.Fatalf("develop %s origin %s", got, want)
	}
}

// TestPullFetchedNotCheckedOut 에서는 가져온 뒤 체크아웃하지 않은 브랜치를 원격에 다시 접속하지 않고 빨리 감는다.
func TestPullFetchedNotCheckedOut(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "feature/x")
	r.Git("push", "-q", "origin", "feature/x")
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "feature/x")
	want := r.CommitIn(c, "x2")
	r.GitIn(c, "push", "-q", "origin", "feature/x")
	s := mustLoad(t, r.Dir)
	runner := Runner{Dir: s.Top}
	if err := Fetch(ctx, runner); err != nil {
		t.Fatal(err)
	}
	if moved, err := PullFetched(ctx, runner, s.Get("feature/x")); !moved || err != nil {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	if got := r.Git("rev-parse", "feature/x"); got != want {
		t.Fatalf("feature/x %s want %s", got, want)
	}
}

// TestPullFetchedLeavesOthers 에서는 이미 같거나 로컬에만 있는 커밋이 있으면 브랜치를 옮기지 않는다.
func TestPullFetchedLeavesOthers(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	runner := Runner{Dir: r.Dir}
	if moved, err := PullFetched(ctx, runner, mustLoad(t, r.Dir).Get("develop")); moved || err != nil {
		t.Fatalf("in sync: moved %v, err %v", moved, err)
	}
	r.Git("switch", "-q", "develop")
	local := r.Commit("local only")
	if moved, err := PullFetched(ctx, runner, mustLoad(t, r.Dir).Get("develop")); moved || err != nil {
		t.Fatalf("ahead: moved %v, err %v", moved, err)
	}
	if got := r.Git("rev-parse", "develop"); got != local {
		t.Fatalf("develop moved to %s", got)
	}
	r.Git("switch", "-q", "-c", "feature/never-pushed")
	if _, err := PullFetched(ctx, runner, mustLoad(t, r.Dir).Get("feature/never-pushed")); err == nil {
		t.Fatal("pulled a branch origin doesn't have")
	}
}

func TestPushSetsUpstream(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/new")
	r.Commit("n1")
	s := mustLoad(t, r.Dir)
	if err := Push(ctx, Runner{Dir: s.Top}, s.Get("feature/new"), false); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("config", "branch.feature/new.remote"); got != "origin" {
		t.Fatalf("remote %q", got)
	}
}

func TestPushForceWithLease(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/f")
	r.Commit("f1")
	r.Git("push", "-q", "-u", "origin", "feature/f")
	r.GitAt(r.Dir, "commit", "-q", "--amend", "-m", "f1 again")
	s := mustLoad(t, r.Dir)
	err := Push(ctx, Runner{Dir: s.Top}, s.Get("feature/f"), false)
	if err == nil {
		t.Fatal("plain push of amended commit should fail")
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *Error, got %T", err)
	}
	if err := Push(ctx, Runner{Dir: s.Top}, s.Get("feature/f"), true); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Git("rev-parse", "origin/feature/f"), r.Git("rev-parse", "feature/f"); got != want {
		t.Fatalf("origin %s local %s", got, want)
	}
}

func TestFetchError(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("remote", "set-url", "origin", r.Root+"/nope.git")
	err := Fetch(ctx, Runner{Dir: r.Dir})
	var e *Error
	if !errors.As(err, &e) || e.Stderr == "" {
		t.Fatalf("want *Error with stderr, got %v", err)
	}
}
