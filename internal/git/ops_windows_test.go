package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// TestDeleteWorktreeWithJunction 에서는 pnpm처럼 정션을 쓰는 작업 트리의 폴더를 남기지 않고, 정션이 가리키는 폴더는 건드리지 않는지 확인한다.
func TestDeleteWorktreeWithJunction(t *testing.T) {
	t.Parallel()
	r, wt := depsWorktree(t, "feature/w")
	store := filepath.Join(r.Root, "store")
	r.Write(store, "keep.txt", "keep\n")
	r.Write(wt, "node_modules/own.txt", "x\n")
	link := filepath.Join(wt, "node_modules", "pkg")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, store).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v\n%s", err, out)
	}
	s, p := planFor(t, r.Dir, "feature/w", ScopeWorktree)
	if _, _, _, err := Delete(ctx, s, p, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree folder left: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(store, "keep.txt")); err != nil || string(b) != "keep\n" {
		t.Errorf("keep.txt outside the worktree = %q, %v, want it kept", b, err)
	}
}

// TestDeleteWorktreeInUse 에서는 다른 프로그램이 연 파일 때문에 폴더가 남으면 성공으로 알리지 않는지 확인한다.
func TestDeleteWorktreeInUse(t *testing.T) {
	t.Parallel()
	r, wt := depsWorktree(t, "feature/w")
	r.Write(wt, "node_modules/held.txt", "x\n")
	f, err := os.Open(filepath.Join(wt, "node_modules", "held.txt")) // Windows에서는 연 파일을 지울 수 없다.
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	s, p := planFor(t, r.Dir, "feature/w", ScopeLocal)
	_, _, _, err = Delete(ctx, s, p, nil)
	if err == nil || !strings.Contains(err.Error(), wt) {
		t.Fatalf("Delete() = %v, want an error naming the folder left at %s", err, wt)
	}
	if r.Git("branch", "--list", "feature/w") == "" {
		t.Error("the branch is gone after the worktree step failed")
	}
}

// TestSSHFailsInsteadOfPrompting 에서는 Windows OpenSSH가 숨은 콘솔에서 답을 기다리지 않도록 하는 환경을 원격 작업에 넘기는지 확인한다.
func TestSSHFailsInsteadOfPrompting(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Git("remote", "set-url", "origin", "ssh://git@example.invalid/x.git")
	r.Git("config", "core.sshCommand", `echo "ask=$SSH_ASKPASS_REQUIRE" >&2; exit 1 #`)
	_, _, err := WithAccount(ctx, r.Dir, nil, func(r Runner) error { return Fetch(ctx, r) })
	if err == nil || !strings.Contains(err.Error(), "ask=force") {
		t.Fatalf("fetch over ssh = %v, want SSH_ASKPASS_REQUIRE=force", err)
	}
}
