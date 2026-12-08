package git

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RootNames are the root branches. They are also laid out in this order in the tree.
var RootNames = []string{"main", "release", "develop"}

var ErrNotRepo = errors.New("not a git repository")

func IsRoot(name string) bool {
	for _, n := range RootNames {
		if n == name {
			return true
		}
	}
	return false
}

type Worktree struct {
	Path, Branch string
	Main         bool // the repository's main folder
	Dirty        int  // number of files with uncommitted changes (including new files)
	Busy         bool // a rebase or merge is in progress in another tool
}

// Tag is a tag and the commit it points at (an annotated tag is peeled to its commit).
type Tag struct {
	Name, Hash string
	Date       time.Time // an annotated tag's own date, else its commit's
}

type Branch struct {
	Name, Tip string
	Date      time.Time // commit time of the tip commit
	Root      bool
	Origin    string // hash of origin/<Name>, "" if none
	Gone      bool   // upstream is [gone]: deleted on the remote
	Base      string // parent branch, "" for a root
	Recorded  bool   // follows the gh-merge-base record (if false, it is 'guessed')
	Desc      string // branch.<n>.description
	WT        *Worktree
	// OriginOnly: there is no local branch, only origin/<Name> (Tip and Origin are both its commit).
	OriginOnly bool
}

type Snapshot struct {
	Top        string // the repository's main folder (main worktree)
	Dir        string // the worktree busygit is currently in
	Here       string // the branch of Dir, "" if HEAD is detached
	Name       string // repository name
	Branches   []*Branch
	OriginOnly []*Branch // branches that exist only on origin
	Tags       []*Tag    // newest first
	Worktrees  []*Worktree
	FetchedAt  time.Time
}

func (s *Snapshot) Get(name string) *Branch { return find(s.Branches, name) }

// GetOriginOnly is the branch that exists only as origin/<name>, nil if there is none.
func (s *Snapshot) GetOriginOnly(name string) *Branch { return find(s.OriginOnly, name) }

// Tag is the tag called name, nil if there is none.
func (s *Snapshot) Tag(name string) *Tag {
	if i := slices.IndexFunc(s.Tags, func(t *Tag) bool { return t.Name == name }); i >= 0 {
		return s.Tags[i]
	}
	return nil
}

func find(bs []*Branch, name string) *Branch {
	if i := slices.IndexFunc(bs, func(b *Branch) bool { return b.Name == name }); i >= 0 {
		return bs[i]
	}
	return nil
}

// All is the local branches followed by the ones only on origin.
func (s *Snapshot) All() []*Branch { return append(slices.Clone(s.Branches), s.OriginOnly...) }

func (s *Snapshot) HereBranch() *Branch {
	if s.Here == "" {
		return nil
	}
	return s.Get(s.Here)
}

// Load reads the branches, origin positions, records, and worktrees of the repository dir belongs to.
func Load(ctx context.Context, dir string) (*Snapshot, error) {
	r := Runner{Dir: dir}
	if out, err := r.Out(ctx, "rev-parse", "--is-inside-work-tree"); err != nil || out != "true" {
		return nil, ErrNotRepo
	}
	loc, err := r.Out(ctx, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	top, common, _ := strings.Cut(loc, "\n")
	s := &Snapshot{Dir: filepath.FromSlash(top)}
	if here, err := r.Out(ctx, "symbolic-ref", "-q", "--short", "HEAD"); err == nil {
		s.Here = here
	}
	if err := s.readRefs(ctx, r); err != nil {
		return nil, err
	}
	if err := s.readRecords(ctx, r); err != nil {
		return nil, err
	}
	if err := s.readWorktrees(ctx, r); err != nil {
		return nil, err
	}
	if err := s.resolveBases(ctx, r); err != nil {
		return nil, err
	}
	if s.Top == "" {
		s.Top = s.Dir
	}
	s.Name = filepath.Base(s.Top)
	if fi, err := os.Stat(filepath.Join(common, "FETCH_HEAD")); err == nil {
		s.FetchedAt = fi.ModTime()
	}
	return s, nil
}

func (s *Snapshot) readRefs(ctx context.Context, r Runner) error {
	out, err := r.Out(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(creatordate:unix)%00%(upstream:track)%00%(*objectname)", "refs/heads", "refs/remotes/origin", "refs/tags")
	if err != nil {
		return err
	}
	var remote []*Branch
	for _, line := range lines(out) {
		f := strings.Split(line, "\x00")
		if len(f) < 5 {
			continue
		}
		sec, _ := strconv.ParseInt(f[2], 10, 64)
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			s.Branches = append(s.Branches, &Branch{Name: name, Tip: f[1], Date: time.Unix(sec, 0), Root: IsRoot(name), Gone: f[3] == "[gone]"})
		} else if name, ok := strings.CutPrefix(f[0], "refs/remotes/origin/"); ok && name != "HEAD" {
			remote = append(remote, &Branch{Name: name, Tip: f[1], Origin: f[1], Date: time.Unix(sec, 0), Root: IsRoot(name), OriginOnly: true})
		} else if name, ok := strings.CutPrefix(f[0], "refs/tags/"); ok {
			s.Tags = append(s.Tags, &Tag{Name: name, Hash: cmp.Or(f[4], f[1]), Date: time.Unix(sec, 0)})
		}
	}
	slices.SortStableFunc(s.Tags, func(x, y *Tag) int { return y.Date.Compare(x.Date) })
	for _, o := range remote {
		if b := s.Get(o.Name); b != nil {
			b.Origin = o.Tip
		} else {
			s.OriginOnly = append(s.OriginOnly, o)
		}
	}
	return nil
}

// readRecords reads gh-merge-base and description. If the recorded base branch is gone, it leaves it empty and lets resolveBases guess.
func (s *Snapshot) readRecords(ctx context.Context, r Runner) error {
	out, err := r.raw(ctx, "config", "-z", "--get-regexp", `^branch\..*\.(gh-merge-base|description)$`)
	var ge *Error
	if err != nil && !(errors.As(err, &ge) && ge.Code == 1) { // 1 = no record
		return err
	}
	for _, ent := range strings.Split(string(out), "\x00") {
		k, v, _ := strings.Cut(ent, "\n")
		name, ok := strings.CutPrefix(k, "branch.")
		if !ok {
			continue
		}
		if n, ok := strings.CutSuffix(name, ".gh-merge-base"); ok {
			if b := s.Get(n); b != nil && !b.Root && s.Get(v) != nil {
				b.Base, b.Recorded = v, true
			}
		} else if n, ok := strings.CutSuffix(name, ".description"); ok {
			if b := s.Get(n); b != nil {
				b.Desc = strings.TrimRight(v, "\n")
			}
		}
	}
	return nil
}

func (s *Snapshot) readWorktrees(ctx context.Context, r Runner) error {
	out, err := r.Out(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	first := true
	for _, block := range strings.Split(out, "\n\n") {
		w, skip := &Worktree{Main: first}, false
		for _, l := range lines(block) {
			k, v, _ := strings.Cut(l, " ")
			switch k {
			case "worktree":
				w.Path = filepath.FromSlash(v)
			case "branch":
				w.Branch = strings.TrimPrefix(v, "refs/heads/")
			case "bare", "prunable":
				skip = true
			}
		}
		if first {
			s.Top = w.Path
			first = false
		}
		if !skip && w.Path != "" {
			s.Worktrees = append(s.Worktrees, w)
		}
	}
	if err := each(s.Worktrees, func(w *Worktree) error { return w.inspect(ctx) }); err != nil {
		return err
	}
	for _, w := range s.Worktrees {
		if b := s.Get(w.Branch); b != nil {
			b.WT = w
		}
	}
	return nil
}

func (w *Worktree) inspect(ctx context.Context) error {
	r := Runner{Dir: w.Path}
	st, err := r.raw(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return err
	}
	w.Dirty = len(statusEntries(st))
	gd, err := r.Out(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	for _, f := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if _, err := os.Stat(filepath.Join(gd, f)); err == nil {
			w.Busy = true
		}
		// During a rebase HEAD is detached, so read the name of the branch being moved.
		if hn, err := os.ReadFile(filepath.Join(gd, f, "head-name")); err == nil && w.Branch == "" {
			w.Branch = strings.TrimPrefix(strings.TrimSpace(string(hn)), "refs/heads/")
		}
	}
	return nil
}

// statusEntries splits status --porcelain=v2 -z output into entries. A rename (2) entry puts the old path in Orig.
type statusEntry struct{ Line, Orig string }

func statusEntries(b []byte) []statusEntry {
	toks := strings.Split(string(b), "\x00")
	var out []statusEntry
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "" || t[0] == '#' || t[0] == '!' {
			continue
		}
		e := statusEntry{Line: t}
		if t[0] == '2' && i+1 < len(toks) {
			i++
			e.Orig = toks[i]
		}
		out = append(out, e)
	}
	return out
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
