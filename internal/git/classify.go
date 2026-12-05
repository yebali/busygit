package git

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind is where a branch tip sits relative to the base lane.
type Kind int

const (
	KindRoot   Kind = iota // root: relative to origin
	KindSame               // same as the base tip
	KindBehind             // no commits, below the base's first-parent lane
	KindMerged             // side branch that came in via a merge
	KindAhead              // has commits and diverged
)

type Rel struct {
	Kind          Kind
	Against       string // ref compared against: origin/<root> | <stacked base> | <root> (no origin)
	Ahead, Behind int
	PR            string // Merged: "#424" or the short hash of the merge commit
	MergeHash     string // Merged: the merge that brought this branch in on the base's first-parent lane
}

// OriKind is the relationship between local and origin/<same name>.
type OriKind int

const (
	OriNone OriKind = iota // no remote
	OriGone                // deleted on the remote
	OriSame
	OriIn  // origin is ahead (to pull)
	OriOut // local is ahead (to push)
	OriDiv // diverged
)

type OriRel struct {
	Kind          OriKind
	Ahead, Behind int
}

// Against is the reference to measure ahead/behind/merged against: origin/<root> if the base is a root (the local root if there is no origin), the local base if it is a stacked branch.
func Against(s *Snapshot, b *Branch) string {
	base := s.Get(b.Base)
	if base == nil {
		return ""
	}
	if base.Root && base.Origin != "" {
		return "origin/" + base.Name
	}
	return base.Name
}

func againstTip(s *Snapshot, b *Branch) string {
	base := s.Get(b.Base)
	if base == nil {
		return ""
	}
	if base.Root && base.Origin != "" {
		return base.Origin
	}
	return base.Tip
}

// counts is the number of commits (only in a, only in b) of a...b.
func counts(ctx context.Context, r Runner, a, b string) (int, int, error) {
	out, err := r.Out(ctx, "rev-list", "--left-right", "--count", a+"..."+b)
	if err != nil {
		return 0, 0, err
	}
	l, rt, _ := strings.Cut(out, "\t")
	x, _ := strconv.Atoi(l)
	y, _ := strconv.Atoi(rt)
	return x, y, nil
}

// resolveBases guesses the base of branches that have no record, or whose recorded branch is gone.
func (s *Snapshot) resolveBases(ctx context.Context, r Runner) error {
	var roots []*Branch
	for _, n := range RootNames {
		if b := s.Get(n); b != nil {
			roots = append(roots, b)
		}
	}
	var todo []*Branch
	for _, b := range s.All() {
		if !b.Root && b.Base == "" {
			todo = append(todo, b)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	return each(todo, func(b *Branch) error {
		var tied []string
		best := -1
		for _, root := range roots {
			_, n, err := counts(ctx, r, root.Tip, b.Tip)
			if err != nil {
				return err
			}
			if best < 0 || n < best {
				best, tied = n, []string{root.Name}
			} else if n == best {
				tied = append(tied, root.Name)
			}
		}
		b.Base = pickRoot(tied, b.Name)
		return nil
	})
}

// pickRoot picks among roots at equal distance by prefix, and if still tied, develop (or the first root if there is none).
func pickRoot(tied []string, name string) string {
	if len(tied) == 1 {
		return tied[0]
	}
	for pre, root := range map[string]string{"hotfix/": "main", "bugfix/": "release", "feature/": "develop"} {
		if strings.HasPrefix(name, pre) && slices.Contains(tied, root) {
			return root
		}
	}
	if slices.Contains(tied, "develop") {
		return "develop"
	}
	return tied[0]
}

var prRe = regexp.MustCompile(`#\d+`)

// Classify measures, for each branch, its relationship to its base and to origin.
func Classify(ctx context.Context, s *Snapshot) (map[string]Rel, map[string]OriRel, error) {
	r := Runner{Dir: s.Dir}
	rels, oris := map[string]Rel{}, map[string]OriRel{}
	var mu sync.Mutex
	// shortcut: origin-only branches are classified one by one like local ones (a few git calls each here, plus one rev-list per root in resolveBases); batch them with for-each-ref %(ahead-behind:…) (git 2.41+) if repos with hundreds of origin branches feel slow.
	err := each(s.All(), func(b *Branch) error {
		rel, err := classifyOne(ctx, r, s, b)
		if err != nil {
			return err
		}
		ori, err := originRel(ctx, r, b)
		if err != nil {
			return err
		}
		mu.Lock()
		rels[b.Name], oris[b.Name] = rel, ori
		mu.Unlock()
		return nil
	})
	return rels, oris, err
}

func classifyOne(ctx context.Context, r Runner, s *Snapshot, b *Branch) (Rel, error) {
	if b.Root {
		rel := Rel{Kind: KindRoot}
		if b.Origin != "" {
			rel.Against = "origin/" + b.Name
			var err error
			rel.Behind, rel.Ahead, err = counts(ctx, r, b.Origin, b.Tip)
			return rel, err
		}
		return rel, nil
	}
	at := againstTip(s, b)
	rel := Rel{Against: Against(s, b)}
	if at == "" { // the repository has no root
		rel.Kind = KindAhead
		return rel, nil
	}
	if b.Tip == at {
		rel.Kind = KindSame
		return rel, nil
	}
	var err error
	if rel.Behind, rel.Ahead, err = counts(ctx, r, at, b.Tip); err != nil {
		return rel, err
	}
	if rel.Ahead > 0 {
		rel.Kind = KindAhead
		return rel, nil
	}
	// The tip is in the base history. Among the commits on base's first-parent lane that descend from the tip, if the bottom-most one has the tip as its first parent the branch is on the lane (Behind); otherwise that commit is the merge that brought the tip in.
	out, err := r.Out(ctx, "rev-list", "--first-parent", "--ancestry-path", "--parents", b.Tip+".."+at)
	if err != nil {
		return rel, err
	}
	ls := lines(out)
	if len(ls) == 0 {
		// The tip entered a merge commit on the base lane by a path other than the second parent (merged after commits were added to the PR, etc.).
		// Find the bottom-most first-parent-lane commit that descends from the tip.
		if ls, err = firstParentsContaining(ctx, r, b.Tip, at); err != nil || len(ls) == 0 {
			return rel, err
		}
	}
	f := strings.Fields(ls[len(ls)-1])
	if len(f) > 1 && f[1] == b.Tip {
		rel.Kind = KindBehind
		return rel, nil
	}
	rel.Kind, rel.MergeHash = KindMerged, f[0]
	if b.OriginOnly { // nothing shows the PR of a branch only on origin; skip one git call per stale merged branch
		return rel, nil
	}
	subj, err := r.Out(ctx, "log", "-1", "--format=%s", f[0])
	if err != nil {
		return rel, err
	}
	if rel.PR = prRe.FindString(subj); rel.PR == "" {
		rel.PR = f[0][:7]
	}
	return rel, nil
}

func originRel(ctx context.Context, r Runner, b *Branch) (OriRel, error) {
	switch {
	case b.Origin == "" && b.Gone:
		return OriRel{Kind: OriGone}, nil
	case b.Origin == "":
		return OriRel{Kind: OriNone}, nil
	case b.Origin == b.Tip:
		return OriRel{Kind: OriSame}, nil
	}
	behind, ahead, err := counts(ctx, r, b.Origin, b.Tip)
	o := OriRel{Ahead: ahead, Behind: behind}
	switch {
	case ahead == 0:
		o.Kind = OriIn
	case behind == 0:
		o.Kind = OriOut
	default:
		o.Kind = OriDiv
	}
	return o, err
}

// Ordered lines up branches by a single rule (roots are not grouped separately either):
// in progress (root, worktree, commits ahead, newly created) → behind without commits → merged. Within a group, most recent commit first.
func Ordered(bs []*Branch, rels map[string]Rel) []*Branch {
	out := slices.Clone(bs)
	group := func(b *Branch) int {
		switch k := rels[b.Name].Kind; {
		case k == KindMerged:
			return 2
		case k == KindBehind && b.WT == nil:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(x, y *Branch) int {
		if g := group(x) - group(y); g != 0 {
			return g
		}
		return y.Date.Compare(x.Date)
	})
	return out
}

// firstParentsContaining returns the commits on at's first-parent lane that descend from tip, as "hash parents…" lines, newest first.
func firstParentsContaining(ctx context.Context, r Runner, tip, at string) ([]string, error) {
	fp, err := r.Out(ctx, "rev-list", "--first-parent", "--parents", tip+".."+at)
	if err != nil {
		return nil, err
	}
	anc, err := r.Out(ctx, "rev-list", "--ancestry-path", tip+".."+at)
	if err != nil {
		return nil, err
	}
	desc := map[string]bool{}
	for _, h := range lines(anc) {
		desc[h] = true
	}
	var out []string
	for _, l := range lines(fp) {
		if desc[strings.Fields(l)[0]] {
			out = append(out, l)
		}
	}
	return out, nil
}
