//go:build unix

package git

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Exercise gh's JSON and token output through the executable boundary, without a login.
func TestGHAccountDiscoveryAndToken(t *testing.T) {
	dir := t.TempDir()
	const fakeGH = `#!/bin/sh
case "$*" in
  'auth status --hostname example.com --json hosts') printf '%s\n' "$GH_STATUS" ;;
  'auth token --hostname example.com --user first') printf 'test-token\r\n' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fakeGH), 0o755); err != nil {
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
