package git

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind 는 기준 브랜치의 줄기에 대한 끝 커밋의 위치를 나타낸다.
type Kind int

// KindRoot 는 루트 브랜치를 origin 기준으로 분류할 때 쓴다.
const (
	KindRoot   Kind = iota // 루트는 origin과 비교
	KindSame               // 기준과 끝 커밋이 같음
	KindBehind             // 추가 커밋 없이 기준에 들어 있고 뒤처짐
	KindAhead              // 자체 커밋이 있고 갈라짐
)

// Rel 은 기준 브랜치와의 관계와 앞서거나 뒤처진 커밋 수를 담는다.
type Rel struct {
	Kind          Kind
	Against       string // 비교 대상은 원격 루트, 로컬 상위 브랜치 또는 원격이 없는 로컬 루트
	Ahead, Behind int
}

// OriKind 는 로컬과 같은 이름의 원격 브랜치 간 관계다.
type OriKind int

// OriNone 은 대응하는 원격 브랜치가 없는 상태다.
const (
	OriNone OriKind = iota // 원격 없음
	OriGone                // 원격에서 삭제됨
	OriSame
	OriIn  // 원격이 앞섬
	OriOut // 로컬이 앞섬
	OriDiv // 서로 갈라짐
)

// OriRel 은 같은 이름의 로컬 브랜치와 원격 브랜치 사이의 관계를 담는다.
type OriRel struct {
	Kind          OriKind
	Ahead, Behind int
}

// Against 는 비교할 참조를 반환한다. 루트는 원격을 우선하고 없으면 로컬을 쓰며, 쌓인 브랜치는 로컬 기준을 쓴다.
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

// pairCounts 는 a...b 비교에서 a에만, b에만 있는 커밋 수를 {a, b} 해시 쌍으로 담는다.
type pairCounts map[[2]string][2]int

// batchCounts 는 refs/heads와 refs/remotes/origin의 모든 끝 커밋을 bases의 각 커밋과 Git 한 번으로 비교한다.
// %(ahead-behind)가 없는 Git 2.41 미만이거나 실행이 실패하면 nil을 반환하며, 그때 counts는 비교마다 rev-list를 실행한다.
func batchCounts(ctx context.Context, r Runner, bases []string) pairCounts {
	bases = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(bases))), func(b string) bool { return b == "" })
	if len(bases) == 0 {
		return nil
	}
	var f strings.Builder
	f.WriteString("%(objectname)")
	for _, b := range bases {
		f.WriteString(" %(ahead-behind:" + b + ")")
	}
	out, err := r.Out(ctx, "for-each-ref", "--format="+f.String(), "refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil
	}
	return parseAheadBehind(out, bases)
}

// parseAheadBehind 는 끝 커밋 해시 뒤에 bases 순서대로 "앞섬 뒤처짐"이 이어지는 줄을 읽는다. 형식이 맞지 않는 값은 건너뛴다.
func parseAheadBehind(out string, bases []string) pairCounts {
	pc := pairCounts{}
	for _, l := range lines(out) {
		f := strings.Fields(l)
		if len(f) != 1+2*len(bases) {
			continue
		}
		for i, base := range bases {
			ahead, aerr := strconv.Atoi(f[1+2*i])
			behind, berr := strconv.Atoi(f[2+2*i])
			if aerr != nil || berr != nil {
				continue
			}
			pc[[2]string{base, f[0]}] = [2]int{behind, ahead}
		}
	}
	return pc
}

// counts 는 a와 b에만 있는 커밋 수를 각각 반환한다. 미리 읽은 비교가 없으면 rev-list를 실행한다.
func (pc pairCounts) counts(ctx context.Context, r Runner, a, b string) (int, int, error) {
	if c, ok := pc[[2]string{a, b}]; ok {
		return c[0], c[1], nil
	}
	out, err := r.Out(ctx, "rev-list", "--left-right", "--count", a+"..."+b)
	if err != nil {
		return 0, 0, err
	}
	l, rt, _ := strings.Cut(out, "\t")
	x, _ := strconv.Atoi(l)
	y, _ := strconv.Atoi(rt)
	return x, y, nil
}

// baseTips 는 기준 추정과 Classify가 비교할 상대 커밋을 모은다. 추정 기준은 언제나 루트라서 readRecords 직후에 정할 수 있다.
// 루트의 끝과 origin, origin과 다른 브랜치의 origin, 기록된 기준에서 againstTip이 고르는 커밋이다.
func (s *Snapshot) baseTips() []string {
	var tips []string
	for _, b := range s.Branches {
		if b.Origin != b.Tip {
			tips = append(tips, b.Origin)
		}
		if b.Root {
			tips = append(tips, b.Tip)
		} else if b.Recorded {
			tips = append(tips, againstTip(s, b))
		}
	}
	return tips
}

// resolveBases 는 기록이 없거나 기록된 브랜치가 사라졌을 때 기준을 추정한다.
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
			_, n, err := s.pc.counts(ctx, r, root.Tip, b.Tip)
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

// pickRoot 는 거리가 같으면 접두어로 고르고, 그래도 같으면 develop이나 첫 루트를 택한다.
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

// Classify 는 각 브랜치와 기준 및 원격 브랜치의 관계를 계산한다.
func Classify(ctx context.Context, s *Snapshot) (map[string]Rel, map[string]OriRel, error) {
	r := Runner{Dir: s.Dir}
	rels, oris := map[string]Rel{}, map[string]OriRel{}
	var mu sync.Mutex
	// 앞섬·뒤처짐은 Load가 한 번에 읽어 둔 값을 쓴다. 미리 읽지 못한 비교만 브랜치마다 Git을 실행한다.
	err := each(s.All(), func(b *Branch) error {
		rel, err := classifyOne(ctx, r, s, b)
		if err != nil {
			return err
		}
		ori, err := originRel(ctx, r, s.pc, b)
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
			rel.Behind, rel.Ahead, err = s.pc.counts(ctx, r, b.Origin, b.Tip)
			return rel, err
		}
		return rel, nil
	}
	at := againstTip(s, b)
	rel := Rel{Against: Against(s, b)}
	if at == "" { // 루트가 없는 저장소
		rel.Kind = KindAhead
		return rel, nil
	}
	if b.Tip == at {
		rel.Kind = KindSame
		return rel, nil
	}
	var err error
	if rel.Behind, rel.Ahead, err = s.pc.counts(ctx, r, at, b.Tip); err != nil {
		return rel, err
	}
	rel.Kind = KindBehind
	if rel.Ahead > 0 {
		rel.Kind = KindAhead
	}
	return rel, nil
}

func originRel(ctx context.Context, r Runner, pc pairCounts, b *Branch) (OriRel, error) {
	switch {
	case b.Origin == "" && b.Gone:
		return OriRel{Kind: OriGone}, nil
	case b.Origin == "":
		return OriRel{Kind: OriNone}, nil
	case b.Origin == b.Tip:
		return OriRel{Kind: OriSame}, nil
	}
	behind, ahead, err := pc.counts(ctx, r, b.Origin, b.Tip)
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

// Ordered 는 루트를 따로 묶지 않고 진행 중, 추가 커밋 없이 뒤처짐 순으로 정렬한다. 작업 트리가 있으면 진행 중으로 본다. 각 그룹에서는 최신 커밋이 먼저 온다.
func Ordered(bs []*Branch, rels map[string]Rel) []*Branch {
	out := slices.Clone(bs)
	group := func(b *Branch) int {
		if rels[b.Name].Kind == KindBehind && b.WT == nil {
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
