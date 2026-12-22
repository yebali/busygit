package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

func planFor(t *testing.T, dir, name string, sc Scope) (*Snapshot, DeletePlan) {
	t.Helper()
	s := mustLoad(t, dir)
	rels, _, err := Classify(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	return s, PlanDelete(s, rels, s.Get(name), sc)
}

// parentChild 는 develop 위의 feature/p와 그 위의 feature/c를 만들고 둘의 기준을 기록한다.
func parentChild(t *testing.T) *gittest.Repo {
	t.Helper()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/p", "develop")
	r.CommitFile("p.txt", "p\n", "p1")
	r.Git("switch", "-q", "-c", "feature/c")
	r.CommitFile("c.txt", "c\n", "c1")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/p.gh-merge-base", "develop")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	r.Git("config", "branch.feature/c.description", "PR: feature/p")
	return r
}

func TestDeleteRewritesChildren(t *testing.T) {
	t.Parallel()
	r := parentChild(t)
	s, p := planFor(t, r.Dir, "feature/p", ScopeLocal)
	if len(p.Children) != 1 || p.Children[0] != "feature/c" || p.NewBase != "develop" || !p.Force {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if r.Git("branch", "--list", "feature/p") != "" {
		t.Fatal("branch still there")
	}
	if g, d := cfg(r, "branch.feature/c.gh-merge-base"), cfg(r, "branch.feature/c.description"); g != "develop" || d != "PR: develop" {
		t.Fatalf("child records %q %q", g, d)
	}
}

func TestDeleteWorktreeOnly(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "work-w")
	r.Git("worktree", "add", "-q", "-b", "feature/w", wt, "develop")
	s, p := planFor(t, r.Dir, "feature/w", ScopeWorktree)
	if len(p.Children) != 0 {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatalf("worktree folder left: %v", err)
	}
	if r.Git("branch", "--list", "feature/w") == "" {
		t.Fatal("branch should stay")
	}
}

func TestDeleteRemote(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("branch", "feature/r", "develop")
	r.Git("push", "-q", "origin", "feature/r")
	s, p := planFor(t, r.Dir, "feature/r", ScopeRemote)
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if out := r.GitIn(r.Origin, "branch", "--list", "feature/r"); out != "" {
		t.Fatalf("origin still has %q", out)
	}
	if r.Git("branch", "--list", "feature/r") != "" {
		t.Fatal("local branch still there")
	}
}

func TestDeleteUnmergedForces(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/u", "develop")
	r.CommitFile("u.txt", "u\n", "u1")
	r.Git("switch", "-q", "main")
	s, p := planFor(t, r.Dir, "feature/u", ScopeLocal)
	if !p.Force {
		t.Fatalf("plan %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if r.Git("branch", "--list", "feature/u") != "" {
		t.Fatal("branch still there")
	}
}

// TestDeleteMergedIntoBaseNotHead 에서는 HEAD에 없어도 기준에 병합됐다면 삭제할 수 있다.
func TestDeleteMergedIntoBaseNotHead(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "-c", "feature/m", "develop")
	r.CommitFile("m.txt", "m\n", "m1")
	r.Git("switch", "-q", "develop")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "-m", "merge m", "feature/m")
	r.Git("push", "-q", "origin", "develop")
	r.Git("switch", "-q", "main")
	r.Git("config", "branch.feature/m.gh-merge-base", "develop")
	s, p := planFor(t, r.Dir, "feature/m", ScopeLocal)
	if p.Force {
		t.Fatalf("merged branch planned as force: %+v", p)
	}
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
}

// longDir 은 Windows의 기본 경로 제한인 260자를 넘는 폴더 경로다.
var longDir = strings.Repeat(strings.Repeat("d", 50)+"/", 6)

// depsWorktree 는 node_modules를 무시하는 저장소에 branch의 작업 트리를 만들고 그 경로를 함께 반환한다.
func depsWorktree(t *testing.T, branch string) (*gittest.Repo, string) {
	t.Helper()
	r := mainDevelop(t)
	wt := filepath.Join(r.Root, "wt")
	r.Write(r.Dir, ".git/info/exclude", "node_modules/\n")
	r.Git("-c", "core.longpaths=true", "worktree", "add", "-q", "-b", branch, wt)
	return r, wt
}

// TestDeleteLongNames 에서는 경로나 브랜치명이 길어 "Filename too long"이 나던 삭제가 끝까지 진행되는지 확인한다.
func TestDeleteLongNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, branch, ignored string }{
		{"long path in the worktree", "feature/deps", "node_modules/" + longDir + "index.js"},
		{"long branch name", "feature/" + strings.Repeat("n", 200), "node_modules/index.js"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, wt := depsWorktree(t, tc.branch)
			r.Write(wt, tc.ignored, "x\n")
			s, p := planFor(t, r.Dir, tc.branch, ScopeLocal)
			if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
				t.Fatalf("Delete(%s) = %v, want nil", tc.name, err)
			}
			if _, err := os.Stat(wt); !os.IsNotExist(err) {
				t.Errorf("worktree folder left: %v", err)
			}
			if r.Git("-c", "core.longpaths=true", "branch", "--list", tc.branch) != "" {
				t.Error("branch still there")
			}
		})
	}
}

// TestDeleteKeepsRefusedWorktree 에서는 계획을 세운 뒤 생긴 파일 때문에 Git이 거절하면 폴더와 브랜치가 그대로인지 확인한다.
func TestDeleteKeepsRefusedWorktree(t *testing.T) {
	t.Parallel()
	r, wt := depsWorktree(t, "feature/w")
	s, p := planFor(t, r.Dir, "feature/w", ScopeLocal)
	r.Write(wt, "new.txt", "work\n")
	if _, _, _, err := Delete(ctx, s, p, nil); err == nil {
		t.Fatal("Delete() = nil for a worktree with an untracked file, want an error")
	}
	if b, err := os.ReadFile(filepath.Join(wt, "new.txt")); err != nil || string(b) != "work\n" {
		t.Fatalf("new.txt = %q, %v after a refused delete, want it kept", b, err)
	}
	if b := mustLoad(t, r.Dir).Get("feature/w"); b == nil || b.WT == nil {
		t.Fatalf("branch %+v after a refused delete, want it with its worktree", b)
	}
}

// TestDeleteStartFolder 에서는 프로그램을 시작한 작업 트리를 지울 수 있는지 확인한다. Windows는 프로세스의 작업 폴더를 지우지 못한다.
func TestDeleteStartFolder(t *testing.T) { //nolint:paralleltest // 프로세스의 작업 폴더를 바꾼다.
	r, wt := depsWorktree(t, "feature/w")
	r.Write(wt, "node_modules/index.js", "x\n")
	s, p := planFor(t, r.Dir, "feature/w", ScopeLocal)
	t.Chdir(filepath.Join(wt, "node_modules")) // 하위 폴더에서 시작한 경우
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatalf("Delete() from inside the worktree = %v, want nil", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree folder left: %v", err)
	}
}
