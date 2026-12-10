package git

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

func readAll(t *testing.T, dir string) []Commit {
	t.Helper()
	l, err := StartLog(ctx, Runner{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cs, done, err := l.Next(1 << 20)
	if err != nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
	return cs
}

func hashes(cs []Commit) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Hash)
	}
	return out
}

func TestReadLogDateOrder(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	c1 := r.Commit("c1")
	r.Git("switch", "-q", "-c", "x")
	x1 := r.Commit("x1")
	r.Git("switch", "-q", "main")
	m1 := r.Commit("m1")
	r.Git("switch", "-q", "x")
	x2 := r.Commit("x2")
	r.Git("switch", "-q", "main")
	m2 := r.Commit("m2")
	cs := readAll(t, r.Dir)
	if got, want := hashes(cs), []string{m2, x2, m1, x1, c1}; !slices.Equal(got, want) {
		t.Fatalf("order=%v want %v", got, want)
	}
	if cs[0].Subject != "m2" || cs[0].Author != "t" || len(cs[0].Parents) != 1 || cs[0].Parents[0] != m1 || cs[0].When.IsZero() {
		t.Fatalf("commit=%+v", cs[0])
	}
	if len(cs[4].Parents) != 0 {
		t.Fatalf("root parents=%v", cs[4].Parents)
	}
}

func TestReadLogBatches(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	for _, m := range []string{"a", "b", "c", "d", "e"} {
		r.Commit(m)
	}
	l, err := StartLog(ctx, Runner{Dir: r.Dir})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cs, done, err := l.Next(2)
	if len(cs) != 2 || done || err != nil {
		t.Fatalf("first: n=%d done=%v err=%v", len(cs), done, err)
	}
	cs, done, err = l.Next(100)
	if len(cs) != 3 || !done || err != nil {
		t.Fatalf("rest: n=%d done=%v err=%v", len(cs), done, err)
	}
}

func TestReadLogIncludesOriginOnly(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "-c", "feature/remote")
	h := r.CommitIn(c, "remote only")
	r.GitIn(c, "push", "-q", "origin", "feature/remote")
	r.Git("fetch", "-q", "origin")
	if !slices.Contains(hashes(readAll(t, r.Dir)), h) {
		t.Fatal("origin-only commit missing")
	}
}

func TestReadLogEmptyRepo(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	if cs := readAll(t, r.Dir); len(cs) != 0 {
		t.Fatalf("cs=%v", cs)
	}
}

func TestWithWIP(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-a")
	r.Git("worktree", "add", "-q", "-b", "feature/a", wt, "develop")
	tip := r.CommitIn(wt, "a1")
	r.Write(wt, "new.txt", "x\n")
	s := mustLoad(t, r.Dir)
	cs := WithWIP(readAll(t, r.Dir), s)
	i := slices.IndexFunc(cs, func(c Commit) bool { return c.Hash == tip })
	if i < 1 {
		t.Fatalf("tip at %d", i)
	}
	w := cs[i-1]
	if w.Hash != "~feature/a" || w.WIP != "feature/a" || len(w.Parents) != 1 || w.Parents[0] != tip || w.Subject != "Uncommitted changes · 1 file" {
		t.Fatalf("wip=%+v", w)
	}
	if again := WithWIP(cs, s); len(again) != len(cs) {
		t.Fatalf("WithWIP twice: %d vs %d", len(again), len(cs))
	}
}
