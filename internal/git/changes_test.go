package git

import (
	"context"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

type fc struct {
	Path     string
	Status   byte
	Add, Del int
}

func TestDiffOnlyShowsTheSelectedLiteralPath(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("base")
	const name = "한글 [ab].txt"
	const neighbor = "한글 a.txt"
	r.Write(r.Dir, name, "selected\n")
	r.Write(r.Dir, neighbor, "neighbor\n")
	r.Git("add", "-A")
	run := Runner{Dir: r.Dir}
	f := FileChange{Path: name}
	check := func(d FileDiff, err error) {
		t.Helper()
		if err != nil || d.Total != 1 || len(d.Lines) != 2 || d.Lines[1].Text != "selected" {
			t.Fatalf("selected file diff: %+v, %v", d, err)
		}
	}
	check(WorktreeDiff(ctx, run, f))
	r.GitAt(r.Dir, "commit", "-qm", "add both files")
	check(CommitDiff(ctx, run, "HEAD", f))
}

func brief(fs []FileChange) []fc {
	var out []fc
	for _, f := range fs {
		out = append(out, fc{f.Path, f.Status, f.Add, f.Del})
	}
	return out
}

func eqFC(a, b []fc) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCommitFilesNumstat(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.CommitFile("a.txt", "1\n2\n3\n", "c1")
	r.Write(r.Dir, "a.txt", "1\nX\n3\n4\n")
	r.Git("add", "a.txt")
	h := r.CommitFile("b.txt", "x\ny\nz\n", "c2")
	fs, err := CommitFiles(context.Background(), Runner{Dir: r.Dir}, h)
	if err != nil {
		t.Fatal(err)
	}
	if want := []fc{{"a.txt", 'M', 2, 1}, {"b.txt", 'A', 3, 0}}; !eqFC(brief(fs), want) {
		t.Fatalf("got %+v want %+v", brief(fs), want)
	}
}

func TestCommitFilesMergeFirstParent(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("switch", "-q", "-c", "feat")
	r.CommitFile("c.txt", "c\n", "add c")
	r.Git("switch", "-q", "main")
	r.Commit("c2")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "-m", "merge feat", "feat")
	h := r.Git("rev-parse", "HEAD")
	fs, err := CommitFiles(context.Background(), Runner{Dir: r.Dir}, h)
	if err != nil {
		t.Fatal(err)
	}
	if want := []fc{{"c.txt", 'A', 1, 0}}; !eqFC(brief(fs), want) {
		t.Fatalf("got %+v", brief(fs))
	}
}

func TestCommitFilesRename(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.CommitFile("old", strings.Repeat("line\n", 20), "c1")
	r.Git("mv", "old", "new")
	r.GitAt(r.Dir, "commit", "-q", "-m", "mv")
	h := r.Git("rev-parse", "HEAD")
	fs, err := CommitFiles(context.Background(), Runner{Dir: r.Dir}, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0].Status != 'R' || fs[0].From != "old" || fs[0].Path != "new" {
		t.Fatalf("got %+v", fs)
	}
}

func TestCommitFilesRootCommit(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	h := r.CommitFile("a.txt", "1\n2\n", "c1")
	fs, err := CommitFiles(context.Background(), Runner{Dir: r.Dir}, h)
	if err != nil {
		t.Fatal(err)
	}
	if want := []fc{{"a.txt", 'A', 2, 0}}; !eqFC(brief(fs), want) {
		t.Fatalf("got %+v", brief(fs))
	}
	d, err := CommitDiff(context.Background(), Runner{Dir: r.Dir}, h, fs[0])
	if err != nil || d.Total != 2 {
		t.Fatalf("diff=%+v err=%v", d, err)
	}
}

var png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01"

func TestCommitFilesBinary(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("c1")
	h := r.CommitFile("img.png", png, "img")
	ctx := context.Background()
	fs, err := CommitFiles(ctx, Runner{Dir: r.Dir}, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || !fs[0].Binary {
		t.Fatalf("got %+v", fs)
	}
	d, err := CommitDiff(ctx, Runner{Dir: r.Dir}, h, fs[0])
	if err != nil || !d.Binary {
		t.Fatalf("diff=%+v err=%v", d, err)
	}
}

func TestWorktreeFiles(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.CommitFile("s.txt", "1\n", "c1")
	r.CommitFile("u.txt", "1\n", "c2")
	r.Write(r.Dir, "s.txt", "1\n2\n")
	r.Git("add", "s.txt")
	r.Write(r.Dir, "u.txt", "2\n")
	r.Write(r.Dir, "n/new.txt", "a\nb\nc\n")
	ctx := context.Background()
	fs, err := WorktreeFiles(ctx, Runner{Dir: r.Dir})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileChange{}
	for _, f := range fs {
		got[f.Path] = f
	}
	if s := got["s.txt"]; !s.Staged || s.Untracked || s.Status != 'M' || s.Add != 1 {
		t.Fatalf("s.txt %+v", s)
	}
	if u := got["u.txt"]; u.Staged || u.Untracked || u.Status != 'M' || u.Add != 1 || u.Del != 1 {
		t.Fatalf("u.txt %+v", u)
	}
	n := got["n/new.txt"]
	if !n.Untracked || n.Status != 'A' || n.Add != 3 {
		t.Fatalf("new %+v", n)
	}
	d, err := WorktreeDiff(ctx, Runner{Dir: r.Dir}, n)
	if err != nil || d.Total != 3 || d.Lines[0].Kind != '+' || d.Lines[0].New != 1 {
		t.Fatalf("new diff %+v err=%v", d, err)
	}
	d, err = WorktreeDiff(ctx, Runner{Dir: r.Dir}, got["u.txt"])
	if err != nil || d.Total != 2 {
		t.Fatalf("u diff %+v err=%v", d, err)
	}
}

func TestParseDiffNumbers(t *testing.T) {
	t.Parallel()
	d := ParseDiff("diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -43,4 +43,12 @@ func f() {\n ctx\n ctx2\n+add\n-del\n\\ No newline at end of file\n")
	if d.Lines[0].Kind != '@' {
		t.Fatalf("first %+v", d.Lines[0])
	}
	if l := d.Lines[1]; l.Kind != ' ' || l.Old != 43 || l.New != 43 {
		t.Fatalf("ctx %+v", l)
	}
	if l := d.Lines[3]; l.Kind != '+' || l.Old != 0 || l.New != 45 {
		t.Fatalf("add %+v", l)
	}
	if l := d.Lines[4]; l.Kind != '-' || l.Old != 45 || l.New != 0 {
		t.Fatalf("del %+v", l)
	}
	if len(d.Lines) != 5 || d.Total != 2 {
		t.Fatalf("lines=%d total=%d", len(d.Lines), d.Total)
	}
}

func TestParseDiffCut(t *testing.T) {
	t.Parallel()
	p := "@@ -0,0 +1,1500 @@\n" + strings.Repeat("+x\n", 1500)
	d := ParseDiff(p)
	n := 0
	for _, l := range d.Lines {
		if l.Kind == '+' {
			n++
		}
	}
	if !d.Cut || d.Total != 1500 || n != DiffLimit {
		t.Fatalf("cut=%v total=%d plus=%d", d.Cut, d.Total, n)
	}
}
