package git

import (
	"context"
	"fmt"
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
	r.Write(r.Dir, "keep.txt", "edited\n")   // 수정됐지만 유지할 파일
	r.Write(r.Dir, "f1.txt", "edited\n")     // 수정된 파일
	r.Write(r.Dir, "staged.txt", "edited\n") // 스테이징한 변경
	r.Write(r.Dir, "added.txt", "new\n")     // 스테이징한 새 파일
	r.Git("add", "staged.txt", "added.txt")
	r.Git("rm", "-q", "gone.txt")          // 삭제된 파일
	r.Git("mv", "old.txt", "renamed.txt")  // 이름을 바꾼 파일
	r.Write(r.Dir, "sub/new.txt", "new\n") // 새 폴더의 미추적 파일
	r.Write(r.Dir, "a[X]b.txt", "new\n")   // Git이 패턴으로 해석할 수 있는 미추적 파일명
	r.Write(r.Dir, "aXb.txt", "new\n")     // 패턴에 일치하지만 유지할 미추적 파일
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

// TestStageUnstagedRenameRow 에서는 이름 변경을 스테이징에서 빼도 다시 읽기 전까지는 한 행이다. 이 행을 다시 스테이징하면 이름 변경 전체가 복원된다.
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
	row.Staged = false // 다시 읽기 전 화면에 표시된 상태
	if err := Stage(ctx, run, []FileChange{row}); err != nil {
		t.Fatal(err)
	}
	if got := r.Git("status", "--porcelain"); got != "R  old.txt -> renamed.txt" {
		t.Fatalf("status %q", got)
	}
}

// TestManyFiles 에서는 경로를 모두 합친 길이가 Windows의 명령줄 제한인 32,767자를 넘어도 모든 파일을 처리하는지 확인한다.
func TestManyFiles(t *testing.T) {
	t.Parallel()
	const n = 110
	r := mainDevelop(t)
	for i := range n {
		r.Write(r.Dir, fmt.Sprintf("%sFile%04d.java", longDir, i), "x\n")
	}
	run := Runner{Dir: r.Dir}
	fs, err := WorktreeFiles(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name       string
		do         func(context.Context, Runner, []FileChange) error
		left       int
		wantStaged bool
	}{
		{"Stage", Stage, n, true},
		{"Unstage", Unstage, n, false},
		{"Discard", Discard, 0, false},
	} {
		if err := step.do(ctx, run, fs); err != nil {
			t.Fatalf("%s(%d files) = %v, want nil", step.name, len(fs), err)
		}
		if fs, err = WorktreeFiles(ctx, run); err != nil {
			t.Fatal(err)
		}
		if len(fs) != step.left || slices.ContainsFunc(fs, func(f FileChange) bool { return f.Staged != step.wantStaged }) {
			t.Fatalf("after %s: %d files, want %d with Staged=%v", step.name, len(fs), step.left, step.wantStaged)
		}
	}
}
