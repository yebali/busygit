package git

import (
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// TestReadSigSplitsRefsFromRest 에서는 참조 이동은 Refs를, 파일 수정은 Rest만 바꾼다.
func TestReadSigSplitsRefsFromRest(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("c1")
	read := func() Sig {
		t.Helper()
		s, err := ReadSig(ctx, r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a := read()
	r.Write(r.Dir, "f1.txt", "edited\n")
	b := read()
	if b.Refs != a.Refs || b.Rest == a.Rest {
		t.Fatalf("file edit: refs changed %v, rest changed %v", b.Refs != a.Refs, b.Rest != a.Rest)
	}
	r.Git("branch", "develop")
	if c := read(); c.Refs == b.Refs {
		t.Fatal("moved ref did not change Refs")
	}
	if _, err := ReadSig(ctx, t.TempDir()); err == nil {
		t.Fatal("not a repo: want error")
	}
}
