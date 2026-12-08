package git

import "context"

// Sig is a signature for cheaply noticing outside changes. If Refs changes, history is re-read as well; if only Rest changes, only status is re-read.
type Sig struct{ Refs, Rest string }

// ReadSig reads the ref tips, the HEAD and changed files of the dir worktree, and the worktree list (three git calls).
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
