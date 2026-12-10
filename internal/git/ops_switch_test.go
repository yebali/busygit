package git

import "testing"

func TestSwitchChangesHead(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	if err := Switch(ctx, r.Dir, "develop"); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("symbolic-ref", "--short", "HEAD"); got != "develop" {
		t.Fatalf("HEAD %s", got)
	}
	if err := Switch(ctx, r.Dir, "nope"); err == nil {
		t.Fatal("switch to missing branch should fail")
	}
}
