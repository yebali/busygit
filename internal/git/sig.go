package git

import "context"

// Sig 는 외부 변경을 감지한다. Refs가 바뀌면 이력까지, Rest만 바뀌면 상태만 다시 읽는다.
type Sig struct{ Refs, Rest string }

// ReadSig 는 Git을 세 번 호출해 참조, 현재 작업 트리의 HEAD와 변경 파일, 작업 트리 목록을 읽는다.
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
	return Sig{Refs: refs, Rest: st + "\x00" + wt}, nil
}
