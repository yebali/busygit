package git

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

func TestReadSigTracksSameSizeEditsFromSubdirectory(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("first")
	const path = "src/a b.txt"
	read := func(content string, mtime time.Time) Sig {
		t.Helper()
		r.Write(r.Dir, path, content)
		if err := os.Chtimes(filepath.Join(r.Dir, path), mtime, mtime); err != nil {
			t.Fatal(err)
		}
		s, err := ReadSig(ctx, filepath.Join(r.Dir, "src"))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := read("abc", time.Unix(1000000000, 0))
	next := read("def", time.Unix(1000000010, 0))
	if first.Refs != next.Refs || first.Rest != next.Rest || first.Files == next.Files {
		t.Fatal("only file metadata should change")
	}
}
