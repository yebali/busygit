package git

import (
	"testing"
)

func TestPullFastForwardCheckedOut(t *testing.T) {
	r := mainDevelop(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")
	r.Git("switch", "-q", "develop")
	r.Git("fetch", "-q", "origin")
	s := mustLoad(t, r.Dir)
	if err := FastForward(ctx, s.Get("develop")); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Git("rev-parse", "develop"), r.Git("rev-parse", "origin/develop"); got != want {
		t.Fatalf("develop %s origin %s", got, want)
	}
}

func TestPullNotCheckedOut(t *testing.T) {
	r := mainDevelop(t)
	r.Git("branch", "feature/x")
	r.Git("push", "-q", "origin", "feature/x")
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "feature/x")
	want := r.CommitIn(c, "x2")
	r.GitIn(c, "push", "-q", "origin", "feature/x")
	s := mustLoad(t, r.Dir)
	if err := Pull(ctx, Runner{Dir: s.Top}, s.Get("feature/x")); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("rev-parse", "feature/x"); got != want {
		t.Fatalf("feature/x %s want %s", got, want)
	}
}

func TestPushSetsUpstream(t *testing.T) {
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
	if _, ok := err.(*Error); !ok {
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
	r := mainDevelop(t)
	r.Git("remote", "set-url", "origin", r.Root+"/nope.git")
	err := Fetch(ctx, Runner{Dir: r.Dir})
	if e, ok := err.(*Error); !ok || e.Stderr == "" {
		t.Fatalf("want *Error with stderr, got %v", err)
	}
}
