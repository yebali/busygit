package git

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
)

// Sig 는 외부 변경을 감지한다. Refs가 바뀌면 이력까지, Rest만 바뀌면 상태만 다시 읽는다.
type Sig struct{ Refs, Rest, Files string }

// ReadSig 는 참조, 현재 작업 트리의 HEAD와 변경 파일, 작업 트리 목록을 읽는다.
func ReadSig(ctx context.Context, dir string) (Sig, error) {
	r := Runner{Dir: dir}
	refs, err := r.Out(ctx, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads", "refs/remotes/origin", "refs/tags")
	if err != nil {
		return Sig{}, err
	}
	st, err := r.Out(ctx, "status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind", "--untracked-files=all")
	if err != nil {
		return Sig{}, err
	}
	wt, err := r.Out(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return Sig{}, err
	}
	return Sig{Refs: refs, Rest: st + "\x00" + wt, Files: r.fileStamps(ctx, st)}, nil
}

// fileStamps 는 Git 상태 코드가 그대로인 재편집도 파일 내용을 읽지 않고 감지한다.
func (r Runner) fileStamps(ctx context.Context, status string) string {
	files := worktreeChanges([]byte(status))
	if len(files) == 0 {
		return ""
	}
	dir := r.Dir
	// 하위 폴더에서 실행해도 porcelain 경로는 작업 트리 루트를 기준으로 한다.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		top, err := r.Out(ctx, "rev-parse", "--show-toplevel")
		if err != nil {
			return ""
		}
		dir = filepath.FromSlash(top)
	}
	stamps := make([]byte, 0, 24*len(files))
	for _, f := range files {
		if ctx.Err() != nil {
			return ""
		}
		if info, err := os.Lstat(filepath.Join(dir, f.Path)); err == nil {
			stamps = strconv.AppendInt(stamps, info.ModTime().UnixNano(), 10)
			stamps = append(stamps, '/')
			stamps = strconv.AppendInt(stamps, info.Size(), 10)
		}
		stamps = append(stamps, 0)
	}
	return string(stamps)
}
