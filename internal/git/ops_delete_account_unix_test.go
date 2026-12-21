//go:build unix

package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestDeleteRemoteRetriesAsOtherAccount 에서는 원격 삭제가 거부되면 원격 단계만 다른 계정으로 재시도한다. 로컬 삭제를 반복하면 이미 지운 브랜치에서 실패한다.
//
//nolint:paralleltest // ghAccounts와 ghToken을 교체한다.
func TestDeleteRemoteRetriesAsOtherAccount(t *testing.T) {
	r := mainDevelop(t)
	r.Git("branch", "feature/r", "develop")
	r.Git("push", "-q", "origin", "feature/r")
	s, p := planFor(t, r.Dir, "feature/r", ScopeRemote)

	// 인증은 HTTPS로 판단하되 실제 푸시는 두 번째 계정만 허용하는 로컬 저장소로 보낸다.
	r.Git("config", "remote.origin.pushurl", r.Origin)
	r.Git("config", "remote.origin.url", "https://example.com/o/r.git")
	hook := "#!/bin/sh\n[ \"$BUSYGIT_GH_USER\" = second ] || { echo 'remote: Permission to o/r.git denied to first.' >&2; exit 1; }\n"
	if err := os.WriteFile(filepath.Join(r.Origin, "hooks", "pre-receive"), []byte(hook), 0o700); err != nil { //nolint:gosec // G306 테스트에서 직접 실행할 스크립트라 소유자에게만 실행 권한을 준다.
		t.Fatal(err)
	}
	oa, ot := ghAccounts, ghToken
	t.Cleanup(func() { ghAccounts, ghToken = oa, ot })
	ghAccounts = func(context.Context, string) []string { return []string{"first", "second"} }
	ghToken = func(_ context.Context, _, l string) (string, error) { return "token-" + l, nil }

	_, used, origin, err := Delete(ctx, s, p, nil)
	if err != nil || used != "second" || origin != "https://example.com/o/r.git" {
		t.Fatalf("used %q origin %q err %v", used, origin, err)
	}
}
