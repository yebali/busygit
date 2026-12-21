package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/state"
)

func treeNames(m *Model) []string {
	var out []string
	for _, r := range m.treeRows() {
		if r.B != nil {
			out = append(out, r.B.Name)
		}
	}
	return out
}

func TestTreeRowTags(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m)
	if strings.Contains(out, "● feature/cart") {
		t.Error("a branch in another worktree is marked by [W] only, not also by a dot")
	}
	text := branchPane(m)
	// 행에는 변경 파일 수, 원격 차이, 기준보다 뒤처졌을 때의 기준과 뒤처진 수만 남는다.
	for _, s := range []string{"feature/cart [W]", "±3 develop    ↓2", "develop   ↓39", "feature/signup ✗", "bugfix/stock-count ↓1"} {
		if !strings.Contains(text, s) {
			t.Errorf("missing %q:\n%s", s, text)
		}
	}
	for _, s := range []string{"+3", "guessed", "merged", "no commits", "#12", "remote gone", "release  +1"} {
		if strings.Contains(text, s) {
			t.Errorf("removed text %q:\n%s", s, text)
		}
	}
	for _, s := range []string{"to pull 1", "= origin", "⊙"} { // 이전 원격 표시
		if strings.Contains(out, s) {
			t.Errorf("old origin text %q", s)
		}
	}
}

// TestTreeOriginSymbols 에서는 너비와 관계없이 원격 없음과 원격 삭제를 기호로만 표시한다.
func TestTreeOriginSymbols(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = ""
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	line := func(name string, w int) string { return ansi.Strip(m.treeLine(d.Snap.Get(name), w)) }
	if l := line("feature/old-report", 60); !strings.Contains(l, "feature/old-report ∅") || strings.Contains(l, "no remote") {
		t.Errorf("wide %q", l)
	}
	if l := line("feature/old-report", 20); !strings.Contains(l, " ∅") || strings.Contains(l, "no remote") {
		t.Errorf("narrow %q", l)
	}
	if l := line("feature/signup", 24); !strings.Contains(l, " ✗") {
		t.Errorf("narrow gone %q", l)
	}
	if l := line("feature/signup", 60); !strings.Contains(l, "feature/signup ✗") || strings.Contains(l, "remote gone") {
		t.Errorf("wide gone %q", l)
	}
}

// TestTreeBehindColumn 에서는 오른쪽 열에 기준보다 뒤처졌을 때만 기준 이름과 뒤처진 수를 표시한다.
func TestTreeBehindColumn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, branch string
		w            int
		has, hasNot  []string
	}{
		{"behind shows base and count", "feature/old-report", 60, []string{"develop   ↓39"}, []string{"+4"}},
		{"ahead only leaves it blank", "bugfix/stock-count", 60, nil, []string{"release", "+1"}},
		{"root leaves it blank", "develop", 60, nil, []string{"↓"}},
		{"narrow drops the base name", "feature/old-report", 34, []string{"↓39"}, []string{"develop"}},
		{"too narrow drops the column", "feature/old-report", 28, nil, []string{"↓39"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := fakeWith(fakeData(), 160, 50)
			drive(t, m)
			l := ansi.Strip(m.treeLine(m.d.Snap.Get(tt.branch), tt.w))
			for _, s := range tt.has {
				if !strings.Contains(l, s) {
					t.Errorf("treeLine(%s, %d) = %q, want %q in it", tt.branch, tt.w, l, s)
				}
			}
			for _, s := range tt.hasNot {
				if strings.Contains(l, s) {
					t.Errorf("treeLine(%s, %d) = %q, want no %q", tt.branch, tt.w, l, s)
				}
			}
		})
	}
}

// TestTreeDirtyColumnKeepsName 에서는 변경 수는 이름을 줄이지 않도록 오른쪽 열에 둔다.
func TestTreeDirtyColumnKeepsName(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/cart").Origin = ""
	d.Ori["feature/cart"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	l := ansi.Strip(m.treeLine(d.Snap.Get("feature/cart"), 38)) // 이름과 꼬리표가 꼭 맞게 들어가는 너비
	if !strings.Contains(l, " feature/cart [W] ∅ ") || !strings.Contains(l, "±3") || strings.Contains(l, "changed") || strings.Contains(l, "no remote") {
		t.Errorf("dirty row %q", l)
	}
	if l := ansi.Strip(m.treeLine(d.Snap.Get("feature/signup"), 38)); strings.Contains(l, "±") {
		t.Errorf("clean row %q", l)
	}
}

// TestTreeFlatOrder 에서는 루트도 다른 브랜치처럼 진행 상태와 최신 커밋 순으로 정렬한다.
func TestTreeFlatOrder(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	n := treeNames(m)
	if want := []string{"bugfix/stock-count", "feature/cart", "feature/old-report", "develop", "main", "release", "feature/signup"}; !slices.Equal(n, want) {
		t.Fatalf("order %v", n)
	}
	out := strings.Join(strings.Split(drive(t, m), "\n")[m.p.Tree.Y:m.p.Tree.Y+m.p.Tree.H], "\n") // 폴더 창의 ▸는 제외한다.
	if strings.Contains(out, "▾") || strings.Contains(out, "▸") || strings.Contains(out, "└") {
		t.Fatalf("tree guides still drawn:\n%s", out)
	}
}

// TestTreeEnterOpensFilesOrGraph 에서는 Enter로 현재 브랜치의 변경은 파일 창에, 다른 작업 트리의 변경은 별도 트리에 연다. 변경이 없으면 그래프로 간다.
func TestTreeEnterOpensFilesOrGraph(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false)
	drive(t, m, key("enter"))
	if m.focus != FocusDTree || !m.srcBranch {
		t.Fatalf("dirty branch: focus %v src %v", m.focus, m.srcBranch)
	}
	drive(t, m, key("left"))
	if m.focus != FocusTree {
		t.Fatalf("left from files: focus %v", m.focus)
	}
	hereDirty(m)
	m.choose("develop")
	if drive(t, m, key("enter")); m.focus != FocusFiles {
		t.Fatalf("dirty ✓ branch: focus %v", m.focus)
	}
	drive(t, m, key("2"))
	m.choose("feature/old-report")
	drive(t, m, key("enter"))
	if m.focus != FocusGraph || m.gCursor != hx("o4") {
		t.Fatalf("clean branch: focus %v cursor %q", m.focus, m.gCursor)
	}
}

func TestTreeLongKoreanNameFits(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Name = "feature/아주-긴-한글-브랜치-이름-테스트"
	d.Rels["feature/아주-긴-한글-브랜치-이름-테스트"] = d.Rels["feature/old-report"]
	m := fakeWith(d, 160, 50)
	m.sizes = state.Sizes{Left: 30.0 / 160}
	m.relayout()
	lines := m.renderTree(m.p.Tree)
	joined := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "…") || !strings.Contains(joined, "이름-테스트") {
		t.Fatalf("no ellipsis:\n%s", joined)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 30 {
			t.Fatalf("line %d width %d: %q", i, w, ansi.Strip(l))
		}
	}
}

func TestTreeHasNoSelectedBranchBand(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50))
	if strings.Contains(out, "selected branch") || strings.Contains(out, "[space]") {
		t.Fatalf("band still drawn:\n%s", out)
	}
}

func TestRebaseBlockedOnRootToast(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50), key("r"))
	if !strings.Contains(out, "✓ is a root branch · press space first") {
		t.Fatalf("no why toast:\n%s", out)
	}
}

func TestWhyDetachedHead(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Here = ""
	m := fakeWith(d, 160, 50)
	b := d.Snap.Get("feature/cart")
	for _, k := range []string{"r", "m"} {
		if got := m.Why(k, b); got != "No current branch" {
			t.Errorf("%s: %q", k, got)
		}
	}
	if out := drive(t, m); strings.Contains(out, "✓") && strings.Contains(out, "✓ develop") {
		t.Fatal("detached head should show no ✓ branch")
	}
}

func TestWhyBusyWorktree(t *testing.T) {
	t.Parallel()
	d := fakeData()
	b := d.Snap.Get("feature/cart")
	b.WT.Busy = true
	m := fakeWith(d, 160, 50)
	if got := m.Why("p", b); got != "A rebase is in progress in another tool" {
		t.Fatalf("%q", got)
	}
	if out := drive(t, m); !strings.Contains(out, "rebasing") {
		t.Fatal("busy tag missing")
	}
}

func TestTreeArrowsMoveSelection(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m, key("down"))
	if m.sel != "main" {
		t.Fatalf("down → %s", m.sel)
	}
	drive(t, m, key("up"))
	if m.sel != "develop" {
		t.Fatalf("up → %s", m.sel)
	}
	drive(t, m, key("up"), key("up"), key("up"), key("up"), key("up"))
	if m.sel != "bugfix/stock-count" {
		t.Fatalf("up past the top: %s", m.sel)
	}
}
