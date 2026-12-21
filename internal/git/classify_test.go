package git

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
)

// classifyRepo 는 develop의 d1에서 behind, ahead, merged를 나누고 d2와 merged를 합친 병합 #7을 추가한다. same은 develop에서, stack은 ahead에서 만든다.
func classifyRepo(t *testing.T) *gittest.Repo {
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.Commit("d1")
	r.Git("push", "-q", "origin", "develop")
	r.Git("branch", "feature/behind")
	r.Git("switch", "-q", "-c", "feature/ahead")
	r.Commit("a1")
	r.Commit("a2")
	r.Git("switch", "-q", "-c", "feature/merged", "develop")
	r.Commit("m1")
	r.Git("switch", "-q", "develop")
	r.Commit("d2")
	r.GitAt(r.Dir, "merge", "-q", "--no-ff", "feature/merged", "-m", "Merge pull request #7 from feature/merged")
	r.Git("push", "-q", "origin", "develop")
	r.Git("branch", "feature/same")
	r.Git("switch", "-q", "-c", "feature/stack", "feature/ahead")
	r.Commit("s1")
	r.Git("config", "branch.feature/stack.gh-merge-base", "feature/ahead")
	r.Git("switch", "-q", "main")
	return r
}

func classify(t *testing.T, dir string) (*Snapshot, map[string]Rel, map[string]OriRel) {
	t.Helper()
	s := mustLoad(t, dir)
	rel, ori, err := Classify(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	return s, rel, ori
}

func TestClassifyKinds(t *testing.T) {
	t.Parallel()
	r := classifyRepo(t)
	_, rel, _ := classify(t, r.Dir)
	if got := rel["feature/same"]; got.Kind != KindSame {
		t.Errorf("same=%+v", got)
	}
	if got := rel["feature/behind"]; got.Kind != KindBehind || got.Behind != 3 || got.Ahead != 0 {
		t.Errorf("behind=%+v", got)
	}
	if got := rel["feature/ahead"]; got.Kind != KindAhead || got.Ahead != 2 || got.Behind != 3 || got.Against != "origin/develop" {
		t.Errorf("ahead=%+v", got)
	}
	// 병합으로 기준에 들어간 브랜치도 자기 커밋이 없으므로 뒤처짐이다. 뒤처진 커밋은 d2와 병합 커밋이다.
	if got, want := rel["feature/merged"], (Rel{Kind: KindBehind, Against: "origin/develop", Behind: 2}); got != want {
		t.Errorf("merged=%+v, want %+v", got, want)
	}
	checkStackAndRoot(t, rel)
}

func TestClassifyRootAgainstOrigin(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "x1")
	r.GitIn(c, "push", "-q", "origin", "develop")
	r.Git("fetch", "-q", "origin")
	_, rel, _ := classify(t, r.Dir)
	if got := rel["develop"]; got.Kind != KindRoot || got.Behind != 1 || got.Ahead != 0 {
		t.Fatalf("develop=%+v", got)
	}
}

func TestClassifyNoOriginUsesLocalRoot(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Git("remote", "remove", "origin")
	r.Commit("c1")
	r.Git("switch", "-q", "-c", "develop")
	r.Git("switch", "-q", "-c", "feature/x")
	r.Commit("x1")
	_, rel, ori := classify(t, r.Dir)
	if got := rel["feature/x"]; got.Against != "develop" || got.Kind != KindAhead || got.Ahead != 1 {
		t.Fatalf("x=%+v", got)
	}
	if ori["feature/x"].Kind != OriNone {
		t.Fatalf("ori=%+v", ori["feature/x"])
	}
}

func TestEstimateBase(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "release")
	r.Git("switch", "-q", "-c", "develop")
	r.Commit("d1")
	for _, n := range []string{"hotfix/x", "bugfix/y", "z"} {
		r.Git("switch", "-q", "-c", n, "main")
		r.Commit(n)
	}
	r.Git("switch", "-q", "-c", "feature/q", "develop")
	r.Commit("q1")
	s := mustLoad(t, r.Dir)
	for n, want := range map[string]string{"hotfix/x": "main", "bugfix/y": "release", "z": "develop", "feature/q": "develop"} {
		if b := s.Get(n); b.Base != want || b.Recorded {
			t.Errorf("%s base=%q recorded=%v want %q", n, b.Base, b.Recorded, want)
		}
	}
}

func TestRecordPointsToDeletedBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("switch", "-q", "develop")
	r.Commit("d1")
	r.Git("switch", "-q", "-c", "feature/p")
	r.Commit("p1")
	r.Git("switch", "-q", "-c", "feature/c")
	r.Commit("c1x")
	r.Git("config", "branch.feature/c.gh-merge-base", "feature/p")
	r.Git("switch", "-q", "main")
	r.Git("branch", "-q", "-D", "feature/p")
	if b := mustLoad(t, r.Dir).Get("feature/c"); b.Base != "develop" || b.Recorded {
		t.Fatalf("c=%+v", b)
	}
}

func TestOriRelKinds(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	c := r.Clone()
	mk := func(n string) {
		r.Git("switch", "-q", "-c", n, "develop")
		r.Commit(n + "0")
	}
	for _, n := range []string{"feature/s", "feature/i", "feature/o", "feature/d"} {
		mk(n)
		r.Git("push", "-q", "origin", n)
	}
	mk("feature/n")
	mk("feature/g")
	r.Git("push", "-q", "-u", "origin", "feature/g")
	r.Git("push", "-q", "origin", "--delete", "feature/g")
	r.GitIn(c, "fetch", "-q")
	for _, n := range []string{"feature/i", "feature/d"} {
		r.GitIn(c, "switch", "-q", n)
		r.CommitIn(c, n+"-remote")
		r.GitIn(c, "push", "-q", "origin", n)
	}
	for _, n := range []string{"feature/o", "feature/d"} {
		r.Git("switch", "-q", n)
		r.Commit(n + "-local")
	}
	r.Git("switch", "-q", "main")
	r.Git("fetch", "-q", "origin")
	_, _, ori := classify(t, r.Dir)
	want := map[string]OriRel{
		"feature/s": {Kind: OriSame},
		"feature/i": {Kind: OriIn, Behind: 1},
		"feature/o": {Kind: OriOut, Ahead: 1},
		"feature/d": {Kind: OriDiv, Ahead: 1, Behind: 1},
		"feature/n": {Kind: OriNone},
		"feature/g": {Kind: OriGone},
	}
	for n, w := range want {
		if ori[n] != w {
			t.Errorf("%s=%+v want %+v", n, ori[n], w)
		}
	}
}

func TestOrderedGroups(t *testing.T) {
	t.Parallel()
	r := classifyRepo(t)
	r.Git("worktree", "add", "-q", "-b", "feature/behind-wt", filepath.Join(r.Root, "work-bw"), "develop~1")
	s, rel, _ := classify(t, r.Dir)
	var names []string
	for _, b := range Ordered(s.Branches, rel) {
		names = append(names, b.Name)
	}
	at := func(n string) int { return slices.Index(names, n) }
	// 자기 커밋이 없는 브랜치는 맨 아래에서 최신 커밋 순으로 놓인다. merged의 m1이 behind의 d1보다 나중이다.
	if len(names) != len(s.Branches) || !slices.Equal(names[len(names)-2:], []string{"feature/merged", "feature/behind"}) {
		t.Fatalf("order=%v", names)
	}
	// 루트와 작업 트리가 있는 브랜치는 뒤처져도 진행 중으로 분류한다.
	for _, n := range []string{"develop", "feature/ahead", "feature/same", "feature/stack", "feature/behind-wt"} {
		if at(n) < 0 || at(n) > at("feature/merged") {
			t.Fatalf("%s should be in the working group: %v", n, names)
		}
	}
}

func checkStackAndRoot(t *testing.T, rel map[string]Rel) {
	t.Helper()
	if got := rel["feature/stack"]; got.Kind != KindAhead || got.Against != "feature/ahead" || got.Ahead != 1 || got.Behind != 0 {
		t.Errorf("stack=%+v", got)
	}
	if got := rel["develop"]; got.Kind != KindRoot || got.Against != "origin/develop" || got.Ahead != 0 || got.Behind != 0 {
		t.Errorf("develop=%+v", got)
	}
}

// pushRemoteOnly 는 develop에 커밋 하나를 더한 feature/remote-only를 origin에만 남기고 main으로 돌아간다.
func pushRemoteOnly(r *gittest.Repo) {
	r.Git("switch", "-q", "-c", "feature/remote-only", "develop")
	r.Commit("o1")
	r.Git("push", "-q", "origin", "feature/remote-only")
	r.Git("switch", "-q", "main")
	r.Git("branch", "-q", "-D", "feature/remote-only")
}

func TestBatchCounts(t *testing.T) {
	t.Parallel()
	r := classifyRepo(t)
	pushRemoteOnly(r)
	run := Runner{Dir: r.Dir}
	tip := func(ref string) string { return r.Git("rev-parse", ref) }
	dev, ahead := tip("origin/develop"), tip("feature/ahead")
	tests := []struct {
		name    string
		bases   []string
		a, b    string
		batched bool   // Git을 다시 실행하지 않고 미리 읽은 값으로 답하는지
		want    [2]int // a에만, b에만
	}{
		{"diverged from base", []string{dev}, dev, ahead, true, [2]int{3, 2}},
		{"stacked on a local branch", []string{dev, ahead}, ahead, tip("feature/stack"), true, [2]int{0, 1}},
		{"ref only on origin", []string{dev}, dev, tip("origin/feature/remote-only"), true, [2]int{0, 1}},
		{"duplicate and empty bases", []string{"", dev, dev}, dev, ahead, true, [2]int{3, 2}},
		{"pair outside the batch", []string{ahead}, dev, ahead, false, [2]int{3, 2}},
		{"no bases", nil, dev, ahead, false, [2]int{3, 2}},
		{"unknown base falls back", []string{strings.Repeat("0", 40)}, dev, ahead, false, [2]int{3, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pc := batchCounts(ctx, run, tt.bases)
			if _, ok := pc[[2]string{tt.a, tt.b}]; ok != tt.batched {
				t.Errorf("batchCounts(%d bases) holds the pair = %v, want %v", len(tt.bases), ok, tt.batched)
			}
			x, y, err := pc.counts(ctx, run, tt.a, tt.b)
			if err != nil {
				t.Fatal(err)
			}
			if got := [2]int{x, y}; got != tt.want {
				t.Errorf("counts(%.7s...%.7s) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

var parseAheadBehindTests = []struct {
	name  string
	out   string
	bases []string
	want  pairCounts
}{
	{"two bases", "h1 2 3 0 1\nh2 0 0 4 5", []string{"b1", "b2"}, pairCounts{
		{"b1", "h1"}: {3, 2}, {"b2", "h1"}: {1, 0}, {"b1", "h2"}: {0, 0}, {"b2", "h2"}: {5, 4},
	}},
	{"field count does not match bases", "h1 2 3 4", []string{"b1"}, pairCounts{}},
	{"one bad pair keeps the other", "h1 x 3 1 2", []string{"b1", "b2"}, pairCounts{{"b2", "h1"}: {2, 1}}},
}

func TestParseAheadBehind(t *testing.T) {
	t.Parallel()
	for _, tt := range parseAheadBehindTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := parseAheadBehind(tt.out, tt.bases); !maps.Equal(got, tt.want) {
				t.Errorf("parseAheadBehind(%q, %v) = %v, want %v", tt.out, tt.bases, got, tt.want)
			}
		})
	}
}

func FuzzParseAheadBehind(f *testing.F) {
	for _, tt := range parseAheadBehindTests {
		f.Add(tt.out, len(tt.bases))
	}
	f.Fuzz(func(t *testing.T, out string, n int) {
		bases := []string{"b0", "b1", "b2", "b3"}[:(n%5+5)%5]
		pc := parseAheadBehind(out, bases)
		if limit := len(lines(out)) * len(bases); len(pc) > limit {
			t.Fatalf("parseAheadBehind(%q, %d bases) = %d pairs, want at most %d", out, len(bases), len(pc), limit)
		}
		for k, v := range pc {
			if !slices.Contains(bases, k[0]) {
				t.Fatalf("parseAheadBehind(%q, %v) holds %v = %v", out, bases, k, v)
			}
		}
	})
}

// TestLoadBatchesEveryComparison 는 Load가 한 번에 읽은 비교가 기준 추정과 Classify의 비교를 모두 담는지 확인한다.
// 빠진 비교도 rev-list로 맞게 계산되므로, 이 테스트만이 일괄 비교에서 빠지는 것을 잡는다.
func TestLoadBatchesEveryComparison(t *testing.T) {
	t.Parallel()
	r := classifyRepo(t)
	pushRemoteOnly(r)
	r.Git("push", "-q", "origin", "feature/ahead")
	r.Git("switch", "-q", "feature/ahead")
	r.Commit("a3")
	r.Git("switch", "-q", "main")
	s := mustLoad(t, r.Dir)
	need := map[string][2]string{}
	for _, b := range s.All() {
		switch {
		case b.Root:
			need[b.Name+" against origin"] = [2]string{b.Origin, b.Tip}
		case againstTip(s, b) != b.Tip:
			need[b.Name+" against base"] = [2]string{againstTip(s, b), b.Tip}
		}
		if !b.Root && !b.Recorded {
			for _, n := range RootNames {
				if root := s.Get(n); root != nil {
					need[b.Name+" guessing "+n] = [2]string{root.Tip, b.Tip}
				}
			}
		}
		if b.Origin != "" && b.Origin != b.Tip {
			need[b.Name+" against its origin"] = [2]string{b.Origin, b.Tip}
		}
	}
	if _, ok := need["feature/ahead against its origin"]; !ok {
		t.Fatal("fixture has no branch that diverged from its origin")
	}
	for what, pair := range need {
		if _, ok := s.pc[pair]; !ok {
			t.Errorf("Load batch misses %s (%.7s...%.7s)", what, pair[0], pair[1])
		}
	}
}
