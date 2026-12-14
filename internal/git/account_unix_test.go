//go:build unix

package git

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestGHAccountDiscoveryAndToken 에서는 로그인 없이 gh 실행 파일의 JSON과 토큰 출력을 검증한다.
func TestGHAccountDiscoveryAndToken(t *testing.T) {
	dir := t.TempDir()
	const fakeGH = `#!/bin/sh
case "$*" in
  'auth status --hostname example.com --json hosts') printf '%s\n' "$GH_STATUS" ;;
  'auth token --hostname example.com --user first') printf 'test-token\r\n' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fakeGH), 0o700); err != nil { //nolint:gosec // G306 테스트에서 직접 실행할 스크립트라 소유자에게만 실행 권한을 준다.
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("GH_STATUS", `{"hosts":{"example.com":[{"login":"other","state":"success"},{"login":"expired","state":"error"},{"login":"first","state":"success","active":true}],"another.host":[{"login":"wrong","state":"success"}]}}`)
	if got := ghAccounts(ctx, "example.com"); !slices.Equal(got, []string{"first", "other"}) {
		t.Fatalf("eligible accounts, active first: %v", got)
	}
	if got, err := ghToken(ctx, "example.com", "first"); err != nil || got != "test-token" {
		t.Fatalf("token read failed: %v", err)
	}
	if _, err := ghToken(ctx, "example.com", "expired"); err == nil {
		t.Fatal("missing token reported success")
	}
	t.Setenv("GH_STATUS", "{broken")
	if got := ghAccounts(ctx, "example.com"); len(got) != 0 {
		t.Fatalf("invalid status yielded accounts: %v", got)
	}
}
