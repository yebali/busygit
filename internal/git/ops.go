package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// These are operations that change the repository. On failure they return the *Error holding git's own message as is.

// Fetch re-reads only the origin positions.
func Fetch(ctx context.Context, r Runner) error {
	_, err := r.Out(ctx, "fetch", "--prune", "origin")
	return err
}

// Stage adds files to the index as they are now: changes, new files and deletions alike (git add -A, only the given paths, read literally).
// A staged rename passes only its new path (git knows the old one nowhere any more); an unstaged one, shown as a rename before the reread, passes both so it stays one.
func Stage(ctx context.Context, r Runner, fs []FileChange) error {
	args := []string{"--literal-pathspecs", "add", "-A", "--"}
	for _, f := range fs {
		if args = append(args, f.Path); f.From != "" && !f.Staged {
			args = append(args, f.From)
		}
	}
	_, err := r.Out(ctx, args...)
	return err
}

// Unstage takes files out of the index, back to HEAD, leaving the worktree as it is.
// Only staged files belong here: git refuses paths it does not know.
// shortcut: needs HEAD, like Discard (a repo with no commits fails with git's message).
func Unstage(ctx context.Context, r Runner, fs []FileChange) error {
	return restore(ctx, r, fs, "--staged")
}

// restore runs git restore with flags on fs, read literally; a rename brings its old path back too.
func restore(ctx context.Context, r Runner, fs []FileChange, flags ...string) error {
	args := append(append([]string{"--literal-pathspecs", "restore"}, flags...), "--")
	for _, f := range fs {
		if args = append(args, f.Path); f.From != "" {
			args = append(args, f.From)
		}
	}
	_, err := r.Out(ctx, args...)
	return err
}

// Discard puts files back to HEAD: staged and unstaged changes are undone, untracked files are deleted.
// Only the given paths are touched, read literally (a '*' in a name is not a pattern).
// shortcut: needs HEAD (fails in a repo with no commits) and leaves the folders of deleted new files behind, which git does not show; handle both if anyone hits them.
func Discard(ctx context.Context, r Runner, fs []FileChange) error {
	var tracked []FileChange
	var untracked []string
	for _, f := range fs {
		if f.Untracked {
			untracked = append(untracked, f.Path)
		} else {
			tracked = append(tracked, f)
		}
	}
	if len(tracked) > 0 {
		if err := restore(ctx, r, tracked, "--source=HEAD", "--staged", "--worktree"); err != nil {
			return err
		}
	}
	if len(untracked) > 0 {
		_, err := r.Out(ctx, append([]string{"--literal-pathspecs", "clean", "-f", "--"}, untracked...)...)
		return err
	}
	return nil
}

func hasUpstream(ctx context.Context, r Runner, b string) bool {
	_, err := r.Out(ctx, "rev-parse", "--abbrev-ref", "--verify", "-q", b+"@{u}")
	return err == nil
}

// FastForward pulls a checked-out branch: merge --ff-only its upstream (origin/<name> without one) in its worktree. It never reaches origin.
func FastForward(ctx context.Context, b *Branch) error {
	wt := Runner{Dir: b.WT.Path}
	up := "@{u}"
	if !hasUpstream(ctx, wt, b.Name) {
		up = "origin/" + b.Name
	}
	_, err := wt.Out(ctx, "merge", "--ff-only", up)
	return err
}

// Pull fast-forwards a branch that is not checked out: fetch origin b:b through r (the main folder's runner, see WithAccount).
func Pull(ctx context.Context, r Runner, b *Branch) error {
	_, err := r.Out(ctx, "fetch", "origin", b.Name+":"+b.Name)
	return err
}

// ResetToOrigin moves b to origin/<name>, dropping the commits origin does not have. Checked out, it runs reset --keep in its worktree:
// uncommitted changes stay, and git stops if they would be overwritten. Not checked out, it runs update-ref through r (the main folder's runner).
// Either way it stops if b moved away from b.Tip, so it never drops a commit the caller did not show. The old tip stays in the branch's reflog.
func ResetToOrigin(ctx context.Context, r Runner, b *Branch) error {
	ref, src := "refs/heads/"+b.Name, "refs/remotes/origin/"+b.Name
	if b.WT == nil {
		_, err := r.Out(ctx, "update-ref", "-m", "busygit: reset to origin/"+b.Name, ref, src, b.Tip)
		return err
	}
	wt := Runner{Dir: b.WT.Path}
	tip, err := wt.Out(ctx, "rev-parse", "--verify", "-q", ref)
	if err != nil {
		return err
	}
	if tip != b.Tip {
		return fmt.Errorf("%s moved since it was read · try again", b.Name)
	}
	_, err = wt.Out(ctx, "reset", "--keep", src)
	return err
}

// Push uses -u the first time, and --force-with-lease if force. r is the main folder's runner (see WithAccount).
func Push(ctx context.Context, r Runner, b *Branch, force bool) error {
	args := []string{"push"}
	if force {
		args = append(args, "--force-with-lease")
	}
	if !hasUpstream(ctx, r, b.Name) {
		args = append(args, "-u")
	}
	_, err := r.Out(ctx, append(args, "origin", b.Name)...)
	return err
}

// Switch switches branches in the dir worktree.
func Switch(ctx context.Context, dir, branch string) error {
	_, err := Runner{Dir: dir}.Out(ctx, "switch", branch)
	return err
}

// record writes the new branch's base to gh-merge-base and the description (PR: <base>).
func record(ctx context.Context, r Runner, name, base string) error {
	if _, err := r.Out(ctx, "config", "branch."+name+".gh-merge-base", base); err != nil {
		return err
	}
	_, err := r.Out(ctx, "config", "branch."+name+".description", "PR: "+base)
	return err
}

// CheckoutOrigin creates the local branch name tracking origin/name and switches the dir worktree to it.
func CheckoutOrigin(ctx context.Context, dir, name string) error {
	_, err := Runner{Dir: dir}.Out(ctx, "switch", "-c", name, "--track", "origin/"+name)
	return err
}

// WorktreeOrigin creates a worktree at path on a new local branch name tracking origin/name.
func WorktreeOrigin(ctx context.Context, r Runner, path, name string) error {
	_, err := r.Out(ctx, "worktree", "add", "--track", "-b", name, path, "origin/"+name)
	return err
}

// CreateBranch creates a branch from base and records it.
func CreateBranch(ctx context.Context, r Runner, name, base string) error {
	if _, err := r.Out(ctx, "branch", name, base); err != nil {
		return err
	}
	return record(ctx, r, name, base)
}

// AddWorktree creates a worktree at path: on a new branch from base if name is set, otherwise on the base branch itself.
func AddWorktree(ctx context.Context, r Runner, path, name, base string) error {
	if name == "" {
		_, err := r.Out(ctx, "worktree", "add", path, base)
		return err
	}
	if _, err := r.Out(ctx, "worktree", "add", "-b", name, path, base); err != nil {
		return err
	}
	return record(ctx, r, name, base)
}

// SetBase changes gh-merge-base and edits only the 'PR: …' part of the description (a trailing part like ' · after merge: …' is kept).
func SetBase(ctx context.Context, r Runner, branch, base string) error {
	if _, err := r.Out(ctx, "config", "branch."+branch+".gh-merge-base", base); err != nil {
		return err
	}
	old, _ := r.Out(ctx, "config", "--get", "branch."+branch+".description") // "" if unset
	desc := "PR: " + base
	if rest, ok := strings.CutPrefix(old, "PR: "); ok {
		if _, tail, ok := strings.Cut(rest, " · "); ok {
			desc += " · " + tail
		}
	} else if old != "" {
		desc += " · " + old
	}
	_, err := r.Out(ctx, "config", "branch."+branch+".description", desc)
	return err
}

// WorktreePath is the new worktree's location: next to the repository, <repo name>-<branch name with everything up to the first '/' removed, remaining '/' as '-'>.
func WorktreePath(top, branch string) string {
	if _, rest, ok := strings.Cut(branch, "/"); ok {
		branch = rest
	}
	return filepath.Join(filepath.Dir(top), filepath.Base(top)+"-"+strings.ReplaceAll(branch, "/", "-"))
}

// CheckName says why a new branch name is not acceptable. "" if it is fine.
func CheckName(ctx context.Context, r Runner, s *Snapshot, name string) string {
	switch {
	case name == "":
		return "Enter a name"
	case strings.IndexFunc(name, unicode.IsSpace) >= 0:
		return "Names can't contain spaces"
	}
	if _, err := r.Out(ctx, "check-ref-format", "--branch", name); err != nil {
		return "git doesn't accept this name"
	}
	if s.Get(name) != nil {
		return "This branch already exists"
	}
	return ""
}

// Scope is the extent of deletion: wider the further down.
type Scope int

const (
	ScopeWorktree Scope = iota
	ScopeLocal
	ScopeRemote
)

type DeletePlan struct {
	Branch   string
	Scope    Scope
	Force    bool     // not merged → -D
	Children []string // children whose base is to be moved
	NewBase  string   // the deleted branch's base
	Against  string   // ref used to judge merged (re-checked at delete time)
}

// PlanDelete reads the base and children before deleting, because branch -d also deletes the branch.<name>.* records.
func PlanDelete(s *Snapshot, rels map[string]Rel, b *Branch, sc Scope) DeletePlan {
	r := rels[b.Name]
	p := DeletePlan{Branch: b.Name, Scope: sc, NewBase: b.Base, Against: r.Against}
	p.Force = r.Kind != KindMerged && r.Kind != KindBehind && r.Kind != KindSame
	if sc >= ScopeLocal && b.Base != "" {
		for _, c := range s.Branches {
			if !c.Root && c.Base == b.Name {
				p.Children = append(p.Children, c.Name)
			}
		}
	}
	return p
}

// Delete removes the worktree → local → children's records → remote in that order, and stops at the first failure.
// The children's records are separate from the deleted branch's own records, so they are rewritten after the deletion succeeds.
// Only the remote step reaches origin, so only it runs under WithAccount (known, used and origin are as there); the local steps must not run again for another account.
func Delete(ctx context.Context, s *Snapshot, p DeletePlan, known map[string]string) (used, origin string, err error) {
	r := Runner{Dir: s.Top}
	if b := s.Get(p.Branch); b != nil && b.WT != nil {
		if _, err := r.Out(ctx, "worktree", "remove", b.WT.Path); err != nil {
			return "", "", err
		}
	}
	if p.Scope >= ScopeLocal {
		// -d only checks whether the branch is merged into HEAD/upstream. If a fresh check shows it is contained in base, delete with -D.
		flag := "-d"
		if p.Force || (p.Against != "" && isAncestor(ctx, r, p.Branch, p.Against)) {
			flag = "-D"
		}
		if _, err := r.Out(ctx, "branch", flag, p.Branch); err != nil {
			return "", "", err
		}
		for _, c := range p.Children {
			if err := SetBase(ctx, r, c, p.NewBase); err != nil {
				return "", "", err
			}
		}
	}
	if p.Scope == ScopeRemote {
		return WithAccount(ctx, s.Top, known, func(r Runner) error { return DeleteRemoteBranch(ctx, r, p.Branch) })
	}
	return "", "", nil
}

func DeleteRemoteBranch(ctx context.Context, r Runner, name string) error {
	_, err := r.Out(ctx, "push", "origin", "--delete", "refs/heads/"+name)
	return err
}

func isAncestor(ctx context.Context, r Runner, a, b string) bool {
	_, err := r.Out(ctx, "merge-base", "--is-ancestor", "refs/heads/"+a, b)
	return err == nil
}

// Conflict is a rebase or merge that stopped on a conflict and was rolled back.
type Conflict struct {
	Stop  string // the commit it stopped at, "d8d6c74 subject" (rebase only)
	Files []string
}

func (c *Conflict) Error() string { return "conflict: " + strings.Join(c.Files, ", ") }

func conflictFiles(ctx context.Context, r Runner) []string {
	out, _ := r.Out(ctx, "diff", "--name-only", "--diff-filter=U")
	return lines(out)
}

// Rebase moves the current branch of the dir worktree. With ff, merge --ff-only <onto>; if from is empty, rebase <onto>,
// otherwise rebase --onto <onto> <from>. On success, if record is set, the base record is updated.
// On conflict, it reads the files and the stopped commit, rolls back with rebase --abort, and returns a *Conflict (the record is left as is).
func Rebase(ctx context.Context, dir string, here *Branch, onto, from string, ff bool, record string) error {
	r := Runner{Dir: dir}
	args := []string{"rebase", onto}
	switch {
	case ff:
		args = []string{"merge", "--ff-only", onto}
	case from != "":
		args = []string{"rebase", "--onto", onto, from}
	}
	if _, err := r.Out(ctx, args...); err != nil {
		if c := rebaseStopped(ctx, r); c != nil {
			if _, aerr := r.Out(ctx, "rebase", "--abort"); aerr != nil {
				return aerr
			}
			if len(c.Files) > 0 {
				return c
			}
		}
		return err
	}
	if record != "" {
		return SetBase(ctx, r, here.Name, record)
	}
	return nil
}

// rebaseStopped reads the stopped commit and conflict files if a rebase is stopped. Returns nil if it is not stopped.
func rebaseStopped(ctx context.Context, r Runner) *Conflict {
	dirOf := func(name string) string {
		p, _ := r.Out(ctx, "rev-parse", "--path-format=absolute", "--git-path", name)
		return p
	}
	rm := dirOf("rebase-merge")
	_, e1 := os.Stat(rm)
	_, e2 := os.Stat(dirOf("rebase-apply"))
	if e1 != nil && e2 != nil {
		return nil
	}
	c := &Conflict{Files: conflictFiles(ctx, r)}
	sha, err := r.Out(ctx, "rev-parse", "-q", "--verify", "REBASE_HEAD")
	if err != nil {
		b, _ := os.ReadFile(filepath.Join(rm, "stopped-sha"))
		sha = strings.TrimSpace(string(b))
	}
	if sha != "" {
		c.Stop, _ = r.Out(ctx, "log", "-1", "--format=%h %s", sha)
	}
	return c
}

type MergeHow int

const (
	MergeCommit MergeHow = iota
	MergeFF
	MergeSquash
	MergePick
)

// Merge merges src into the current branch (here) of the dir worktree. On conflict, it rolls back and returns a *Conflict.
func Merge(ctx context.Context, dir, here, src string, how MergeHow) error {
	r := Runner{Dir: dir}
	var err error
	abort := []string{"merge", "--abort"}
	switch how {
	case MergeCommit:
		_, err = r.Out(ctx, "merge", "--no-ff", "--no-edit", src)
	case MergeFF:
		_, err = r.Out(ctx, "merge", "--ff-only", src)
	case MergeSquash:
		abort = []string{"reset", "--merge"}
		if _, err = r.Out(ctx, "merge", "--squash", src); err == nil {
			_, err = r.Out(ctx, "commit", "-m", "Squash "+src)
		}
	case MergePick:
		abort = []string{"cherry-pick", "--abort"}
		_, err = r.Out(ctx, "cherry-pick", here+".."+src)
	}
	if err == nil {
		return nil
	}
	files := conflictFiles(ctx, r)
	if len(files) > 0 || midway(ctx, r, how) {
		if _, aerr := r.Out(ctx, abort...); aerr != nil {
			return aerr
		}
	}
	if len(files) > 0 {
		return &Conflict{Files: files}
	}
	return err
}

// midway reports whether a failed merge left an intermediate state (a cherry-pick stopped at an empty commit, a squash that could not commit, etc.).
func midway(ctx context.Context, r Runner, how MergeHow) bool {
	switch how {
	case MergeCommit:
		_, err := r.Out(ctx, "rev-parse", "-q", "--verify", "MERGE_HEAD")
		return err == nil
	case MergePick: // if it stops at a merge commit, only the sequencer is left, without CHERRY_PICK_HEAD
		if _, err := r.Out(ctx, "rev-parse", "-q", "--verify", "CHERRY_PICK_HEAD"); err == nil {
			return true
		}
		p, _ := r.Out(ctx, "rev-parse", "--path-format=absolute", "--git-path", "sequencer")
		_, err := os.Stat(p)
		return p != "" && err == nil
	case MergeSquash:
		_, err := r.Out(ctx, "diff", "--cached", "--quiet")
		return err != nil
	}
	return false
}
