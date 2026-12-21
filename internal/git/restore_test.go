package git

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// deletedParent 는 parentChild의 feature/p에 upstream과 여러 줄 설명을 더하고, 이름이 겹치는 feature/p.v2에도 기준을 기록한 뒤
// feature/p를 지우고 되살릴 정보를 반환한다.
func deletedParent(t *testing.T) (*gittest.Repo, Deleted) {
	t.Helper()
	r := parentChild(t)
	r.Git("push", "-q", "-u", "origin", "feature/p")
	r.Git("config", "branch.feature/p.description", "PR: develop\n\nnotes")
	r.Git("branch", "feature/p.v2", "develop")
	r.Git("config", "branch.feature/p.v2.gh-merge-base", "develop")
	s, p := planFor(t, r.Dir, "feature/p", ScopeLocal)
	d, _, _, err := Delete(ctx, s, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r, d
}

// TestDeleteReturnsRestoreData 에서는 지운 브랜치의 끝 커밋과 그 브랜치의 설정만 반환한다.
func TestDeleteReturnsRestoreData(t *testing.T) {
	t.Parallel()
	r, d := deletedParent(t)
	if want := r.Git("rev-parse", "origin/feature/p"); d.Tip != want {
		t.Errorf("Tip = %s, want %s", d.Tip, want)
	}
	keys := make([]string, len(d.Config))
	for i, kv := range d.Config {
		keys[i] = kv[0]
	}
	slices.Sort(keys)
	// feature/p.v2의 설정은 섞이지 않는다.
	want := []string{"branch.feature/p.description", "branch.feature/p.gh-merge-base", "branch.feature/p.merge", "branch.feature/p.remote"}
	if !slices.Equal(keys, want) {
		t.Errorf("Config keys = %v, want %v", keys, want)
	}
}

func TestRestore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		after     func(r *gittest.Repo) // 지운 뒤 되살리기 전에 일어난 일
		wantChild string                // feature/c의 gh-merge-base
	}{
		{"moves the child back", func(*gittest.Repo) {}, "feature/p"},
		{"child rebased elsewhere since", func(r *gittest.Repo) { r.Git("config", "branch.feature/c.gh-merge-base", "main") }, "main"},
		{"child deleted since", func(r *gittest.Repo) { r.Git("branch", "-q", "-D", "feature/c") }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, d := deletedParent(t)
			tt.after(r)
			if err := Restore(ctx, mustLoad(t, r.Dir), d); err != nil {
				t.Fatal(err)
			}
			if got := r.Git("config", "--default", "", "--get", "branch.feature/c.gh-merge-base"); got != tt.wantChild {
				t.Errorf("feature/c gh-merge-base = %q, want %q", got, tt.wantChild)
			}
			if got := r.Git("rev-parse", "feature/p"); got != d.Tip {
				t.Errorf("feature/p = %s, want %s", got, d.Tip)
			}
			for key, want := range map[string]string{
				"branch.feature/p.gh-merge-base": "develop",
				"branch.feature/p.description":   "PR: develop\n\nnotes",
				"branch.feature/p.remote":        "origin",
				"branch.feature/p.merge":         "refs/heads/feature/p",
			} {
				if got := cfg(r, key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}

// TestDeleteKeepsRestoreDataAfterLaterFailure 에서는 로컬 브랜치를 지운 뒤 원격 삭제가 실패해도 되살릴 정보를 오류와 함께 반환한다.
func TestDeleteKeepsRestoreDataAfterLaterFailure(t *testing.T) {
	t.Parallel()
	r := parentChild(t)
	r.Git("push", "-q", "origin", "feature/p")
	tip := r.Git("rev-parse", "feature/p")
	s, p := planFor(t, r.Dir, "feature/p", ScopeRemote)
	r.Git("remote", "set-url", "origin", filepath.Join(r.Root, "missing"))
	d, _, _, err := Delete(ctx, s, p, nil)
	if err == nil || !strings.Contains(err.Error(), "after deleting branch feature/p") {
		t.Fatalf("Delete() error = %v, want the remote failure after deleting feature/p", err)
	}
	if r.Git("branch", "--list", "feature/p") != "" || d.Tip != tip || d.Branch != "feature/p" {
		t.Fatalf("Delete() = %+v with feature/p %q, want it deleted and Tip %s", d, r.Git("branch", "--list", "feature/p"), tip)
	}
}

// TestDeleteKeepsNothingWhenBranchStays 에서는 로컬 브랜치가 남으면 되살릴 정보를 반환하지 않는다.
func TestDeleteKeepsNothingWhenBranchStays(t *testing.T) {
	t.Parallel()
	r := parentChild(t)
	r.Git("worktree", "add", "-q", filepath.Join(r.Root, "wt-p"), "feature/p")
	s, p := planFor(t, r.Dir, "feature/p", ScopeWorktree)
	if d, _, _, err := Delete(ctx, s, p, nil); err != nil || d.Tip != "" {
		t.Fatalf("Delete(worktree only) = %+v, %v, want nothing to restore", d, err)
	}
}

// TestRestoreNameTaken 에서는 같은 이름의 브랜치가 다시 생겼으면 아무것도 바꾸지 않고 실패한다.
func TestRestoreNameTaken(t *testing.T) {
	t.Parallel()
	r, d := deletedParent(t)
	r.Git("branch", "feature/p", "develop")
	if err := Restore(ctx, mustLoad(t, r.Dir), d); err == nil {
		t.Fatal("Restore() over an existing branch = nil, want error")
	}
	if got := r.Git("config", "--default", "", "--get", "branch.feature/p.gh-merge-base"); got != "" {
		t.Errorf("existing feature/p gh-merge-base = %q, want none", got)
	}
	if got := cfg(r, "branch.feature/c.gh-merge-base"); got != "develop" {
		t.Errorf("feature/c gh-merge-base = %q, want develop", got)
	}
}

func TestBranchConfig(t *testing.T) {
	t.Parallel()
	kv := [][2]string{{"branch.a.remote", "origin"}, {"branch.a.b.remote", "up"}, {"branch.ab.remote", "x"}, {"branch.a.", "y"}, {"branch.a.merge", "refs/heads/a"}}
	tests := []struct {
		name, branch string
		want         [][2]string
	}{
		{"only this branch", "a", [][2]string{{"branch.a.remote", "origin"}, {"branch.a.merge", "refs/heads/a"}}},
		{"dotted name", "a.b", [][2]string{{"branch.a.b.remote", "up"}}},
		{"no entries", "c", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := branchConfig(kv, tt.branch); !slices.Equal(got, tt.want) {
				t.Errorf("branchConfig(%q) = %q, want %q", tt.branch, got, tt.want)
			}
		})
	}
}
