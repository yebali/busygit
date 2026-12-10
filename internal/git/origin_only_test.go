package git

import (
	"path/filepath"
	"testing"
)

// pushedByOthers makes feature/remote exist only on origin (pushed from a clone) next to develop and feature/both, which are also local.
func pushedByOthers(t *testing.T) (*Snapshot, string) {
	r := mainDevelop(t)
	r.Git("branch", "feature/both", "develop")
	r.Git("push", "-q", "origin", "feature/both")
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "-c", "feature/remote", "origin/develop")
	r.CommitIn(c, "remote work")
	r.GitIn(c, "push", "-q", "origin", "feature/remote")
	r.Git("fetch", "-q", "origin")
	r.Git("remote", "set-head", "origin", "main")
	return mustLoad(t, r.Dir), r.Dir
}

func TestLoadOriginOnly(t *testing.T) {
	t.Parallel()
	s, _ := pushedByOthers(t)
	if len(s.OriginOnly) != 1 || s.OriginOnly[0].Name != "feature/remote" {
		var names []string
		for _, b := range s.OriginOnly {
			names = append(names, b.Name)
		}
		t.Fatalf("origin only %v", names)
	}
	o := s.GetOriginOnly("feature/remote")
	if !o.OriginOnly || o.Origin != o.Tip || o.Base != "develop" || o.Recorded || s.Get("feature/remote") != nil {
		t.Fatalf("branch %+v", o)
	}
	rels, oris, err := Classify(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if r := rels["feature/remote"]; r.Kind != KindAhead || r.Ahead != 1 || r.Against != "origin/develop" {
		t.Fatalf("rel %+v", r)
	}
	if oris["feature/remote"].Kind != OriSame {
		t.Fatalf("ori %+v", oris["feature/remote"])
	}
}

func TestCheckoutOriginTracks(t *testing.T) {
	t.Parallel()
	s, dir := pushedByOthers(t)
	if err := CheckoutOrigin(ctx, dir, "feature/remote"); err != nil {
		t.Fatal(err)
	}
	r := Runner{Dir: dir}
	if here, _ := r.Out(ctx, "symbolic-ref", "--short", "HEAD"); here != "feature/remote" {
		t.Fatalf("HEAD %q", here)
	}
	if up, _ := r.Out(ctx, "rev-parse", "--abbrev-ref", "feature/remote@{u}"); up != "origin/feature/remote" {
		t.Fatalf("upstream %q", up)
	}
	if after := mustLoad(t, dir); after.Get("feature/remote") == nil || after.GetOriginOnly("feature/remote") != nil {
		t.Fatalf("still origin only after checkout (before: %d)", len(s.OriginOnly))
	}
}

func TestWorktreeOriginTracks(t *testing.T) {
	t.Parallel()
	s, dir := pushedByOthers(t)
	path := filepath.Join(filepath.Dir(s.Top), "work-remote")
	if err := WorktreeOrigin(ctx, Runner{Dir: s.Top}, path, "feature/remote"); err != nil {
		t.Fatal(err)
	}
	if here, _ := (Runner{Dir: path}).Out(ctx, "symbolic-ref", "--short", "HEAD"); here != "feature/remote" {
		t.Fatalf("worktree HEAD %q", here)
	}
	if up, _ := (Runner{Dir: dir}).Out(ctx, "rev-parse", "--abbrev-ref", "feature/remote@{u}"); up != "origin/feature/remote" {
		t.Fatalf("upstream %q", up)
	}
}
