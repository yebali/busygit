//go:build unix

package git

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// When origin refuses the delete, the remote step goes again as another gh account while the local steps run once:
// running all of Delete again would fail on the branch that is already gone.
func TestDeleteRemoteRetriesAsOtherAccount(t *testing.T) {
	r := mainDevelop(t)
	r.Git("branch", "feature/r", "develop")
	r.Git("push", "-q", "origin", "feature/r")
	s, p := planFor(t, r.Dir, "feature/r", ScopeRemote)

	// origin looks like https (so accounts apply) but pushes go to the bare repo, whose hook only lets the second account in
	r.Git("config", "remote.origin.pushurl", r.Origin)
	r.Git("config", "remote.origin.url", "https://example.com/o/r.git")
	hook := "#!/bin/sh\n[ \"$BUSYGIT_GH_USER\" = second ] || { echo 'remote: Permission to o/r.git denied to first.' >&2; exit 1; }\n"
	if err := os.WriteFile(filepath.Join(r.Origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	oa, ot := ghAccounts, ghToken
	t.Cleanup(func() { ghAccounts, ghToken = oa, ot })
	ghAccounts = func(context.Context, string) []string { return []string{"first", "second"} }
	ghToken = func(_ context.Context, _, l string) (string, error) { return "token-" + l, nil }

	used, origin, err := Delete(ctx, s, p, nil)
	if err != nil || used != "second" || origin != "https://example.com/o/r.git" {
		t.Fatalf("used %q origin %q err %v", used, origin, err)
	}
}
