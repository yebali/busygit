package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDiscard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := mainDevelop(t)
	r.CommitFile("keep.txt", "keep\n", "keep")
	r.CommitFile("gone.txt", "gone\n", "gone")
	r.CommitFile("old.txt", "old\n", "old")
	r.CommitFile("staged.txt", "staged\n", "staged")
	r.Write(r.Dir, "keep.txt", "edited\n")   // modified, stays
	r.Write(r.Dir, "f1.txt", "edited\n")     // modified
	r.Write(r.Dir, "staged.txt", "edited\n") // staged change
	r.Write(r.Dir, "added.txt", "new\n")     // staged new file
	r.Git("add", "staged.txt", "added.txt")
	r.Git("rm", "-q", "gone.txt")          // deleted
	r.Git("mv", "old.txt", "renamed.txt")  // renamed
	r.Write(r.Dir, "sub/new.txt", "new\n") // untracked, in a new folder
	r.Write(r.Dir, "a[X]b.txt", "new\n")   // untracked, a name git would read as a pattern
	r.Write(r.Dir, "aXb.txt", "new\n")     // untracked, would match that pattern: stays
	run := Runner{Dir: r.Dir}
	fs, err := WorktreeFiles(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	var pick []FileChange
	for _, f := range fs {
		if f.Path != "keep.txt" && f.Path != "aXb.txt" {
			pick = append(pick, f)
		}
	}
	if len(pick) != 7 {
		t.Fatalf("changes %+v", fs)
	}
	if err := Discard(ctx, run, pick); err != nil {
		t.Fatal(err)
	}
	left, err := WorktreeFiles(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range left {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"keep.txt", "aXb.txt"}) {
		t.Fatalf("left %v", paths)
	}
	for _, p := range []string{"gone.txt", "old.txt"} {
		if _, err := os.Stat(filepath.Join(r.Dir, p)); err != nil {
			t.Errorf("%s not back: %v", p, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(r.Dir, "staged.txt")); string(b) != "staged\n" {
		t.Errorf("staged.txt %q", b)
	}
}

func TestStageUnstage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := mainDevelop(t)
	r.CommitFile("gone.txt", "gone\n", "gone")
	r.CommitFile("old.txt", "old\n", "old")
	r.Write(r.Dir, "f1.txt", "edited\n")
	r.Write(r.Dir, "new.txt", "new\n")
	r.Git("mv", "old.txt", "renamed.txt")
	if err := os.Remove(filepath.Join(r.Dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	run := Runner{Dir: r.Dir}
	status := func() string { return r.Git("status", "--porcelain") }
	fs, err := WorktreeFiles(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if err := Stage(ctx, run, fs); err != nil {
		t.Fatal(err)
	}
	if got, want := status(), "M  f1.txt\nD  gone.txt\nA  new.txt\nR  old.txt -> renamed.txt"; got != want {
		t.Fatalf("staged:\n%s\nwant\n%s", got, want)
	}
	if fs, err = WorktreeFiles(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := Unstage(ctx, run, fs); err != nil {
		t.Fatal(err)
	}
	if got, want := status(), " M f1.txt\n D gone.txt\n D old.txt\n?? new.txt\n?? renamed.txt"; got != want {
		t.Fatalf("unstaged:\n%s\nwant\n%s", got, want)
	}
}

// A rename unstaged a moment ago still shows as one row until the reread; staging that row brings the rename back whole.
func TestStageUnstagedRenameRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := mainDevelop(t)
	r.CommitFile("old.txt", "old\n", "old")
	r.Git("mv", "old.txt", "renamed.txt")
	run := Runner{Dir: r.Dir}
	row := FileChange{Path: "renamed.txt", From: "old.txt", Status: 'R', Staged: true}
	if err := Unstage(ctx, run, []FileChange{row}); err != nil {
		t.Fatal(err)
	}
	row.Staged = false // what the screen shows before the reread
	if err := Stage(ctx, run, []FileChange{row}); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("status", "--porcelain"); got != "R  old.txt -> renamed.txt" {
		t.Fatalf("status %q", got)
	}
}
