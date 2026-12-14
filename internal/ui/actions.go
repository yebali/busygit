package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// Action 은 선택한 브랜치에서 실행할 작업이다. Why가 있으면 키를 눌렀을 때 해당 사유를 알린다.
type Action struct {
	Key, Label, Why string
	Run             func(*Model) tea.Cmd
}

// runs 는 키별 실행 함수를 보관하며 각 작업의 init에서 등록한다.
var runs = map[string]func(*Model, *git.Branch) tea.Cmd{}

func (m *Model) here() *git.Branch { return m.d.Snap.HereBranch() }

func dirty(b *git.Branch) int {
	if b == nil || b.WT == nil {
		return 0
	}
	return b.WT.Dirty
}

// uncommitted 는 미커밋 변경 파일 수를 표시할 문구를 반환한다.
func uncommitted(n int) string { return count(n, "uncommitted file") }

func busy(b *git.Branch) bool { return b != nil && b.WT != nil && b.WT.Busy }

func (m *Model) isHere(b *git.Branch) bool { return b != nil && b.Name == m.d.Snap.Here }

func (m *Model) isMerged(b *git.Branch) bool {
	return !b.Root && b.WT == nil && m.d.Rels[b.Name].Kind == git.KindMerged
}

// shortBase 는 한 줄에 맞추기 위해 루트가 아닌 기준을 base로 줄여 표시한다.
func shortBase(b *git.Branch) string {
	if git.IsRoot(b.Base) {
		return b.Base
	}
	return "base"
}

const whyBusy = "A rebase is in progress in another tool"
const whyNoHere = "No current branch"

func (m *Model) upToDate(b *git.Branch) string {
	r := m.d.Rels[b.Name]
	if r.Kind == git.KindSame || (r.Kind == git.KindAhead && r.Behind == 0) {
		return fmt.Sprintf("Already on the latest %s", shortBase(b))
	}
	return ""
}

// baseCands 는 b와 그 후손, 병합된 브랜치를 제외한 기준 후보를 반환한다.
func (m *Model) baseCands(b *git.Branch) []*git.Branch {
	bad := map[string]bool{b.Name: true}
	for grow := true; grow; {
		grow = false
		for _, x := range m.d.Snap.Branches {
			if !bad[x.Name] && bad[x.Base] {
				bad[x.Name], grow = true, true
			}
		}
	}
	var out []*git.Branch
	for _, x := range m.d.Snap.Branches {
		if !bad[x.Name] && !m.isMerged(x) {
			out = append(out, x)
		}
	}
	return out
}

// contains 는 읽은 이력에서 tip으로부터 target에 도달할 수 있는지 확인한다. 읽지 않은 과거는 false다.
func (m *Model) contains(tip, target string) bool {
	if tip == target {
		return true
	}
	if m.reach == nil {
		m.reach = map[string]map[string]bool{}
	}
	set, ok := m.reach[tip]
	if !ok {
		set = map[string]bool{}
		stack := []string{tip}
		for len(stack) > 0 {
			h := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if set[h] {
				continue
			}
			set[h] = true
			if c := m.commit(h); c != nil {
				stack = append(stack, c.Parents...)
			}
		}
		m.reach[tip] = set
	}
	return set[target]
}

func (m *Model) whyRebase(b *git.Branch) string {
	h := m.here()
	switch {
	case h == nil:
		return whyNoHere
	case h.Root:
		return "✓ is a root branch · press space first"
	case busy(h) || busy(b):
		return whyBusy
	case m.d.Rels[h.Name].Kind == git.KindMerged:
		return fmt.Sprintf("The current branch is already merged into %s", shortBase(h))
	case dirty(h) > 0:
		return uncommitted(dirty(h)) + " · commit first"
	}
	to := b.Name
	if m.isHere(b) {
		to = h.Base
	}
	if to == h.Base {
		return m.upToDate(h)
	}
	if m.isMerged(b) {
		return "Already merged"
	}
	for _, x := range m.baseCands(h) {
		if x == b {
			return ""
		}
	}
	return "This branch comes from the current branch"
}

func (m *Model) whyMerge(b *git.Branch) string {
	h := m.here()
	switch {
	case h == nil:
		return whyNoHere
	case m.isHere(b) && h.Root:
		return "This is the current branch · pick a branch to merge"
	case busy(h) || busy(b):
		return whyBusy
	case dirty(h) > 0:
		return uncommitted(dirty(h)) + " · commit first"
	}
	from := b.Tip
	if m.isHere(b) {
		from = m.baseTip(h)
	}
	if from != "" && m.contains(h.Tip, from) {
		if m.isHere(b) {
			return fmt.Sprintf("Already has the latest %s", shortBase(h))
		}
		return "Already in ✓"
	}
	return ""
}

func (m *Model) whyDelete(b *git.Branch) string {
	switch {
	case b.Root:
		return "Root branch"
	case m.isHere(b):
		return "This worktree is open now"
	case b.WT != nil && b.WT.Main:
		return "Used by the main repository folder"
	case busy(b):
		return whyBusy
	case dirty(b) > 0:
		return uncommitted(dirty(b)) + " · commit or stash first"
	}
	return ""
}

func (m *Model) whyPull(b *git.Branch) string {
	switch {
	case busy(b):
		return whyBusy
	case b.Origin == "":
		return "No remote"
	case b.Origin == b.Tip:
		return "Already in sync with origin"
	}
	// 갈라진 브랜치와 원격보다 앞선 루트에서는 p로 방식을 묻는다. 루트의 실수 커밋을 초기화할 수 있다.
	if m.d.Ori[b.Name].Kind == git.OriOut && !b.Root {
		return "Nothing to pull. Push with P"
	}
	return ""
}

func (m *Model) whyPush(b *git.Branch) string {
	switch {
	case busy(b):
		return whyBusy
	case b.Origin == b.Tip:
		return "Nothing to push"
	case m.d.Ori[b.Name].Kind == git.OriIn:
		return "origin is ahead. Pull with p"
	}
	return ""
}

// whyCheckout 은 HEAD가 분리돼도 현재 작업 트리의 변경만 확인한다.
func (m *Model) whyCheckout(b *git.Branch) string {
	n := 0
	if w := m.hereWT(); w != nil {
		n = w.Dirty
	}
	switch {
	case m.isHere(b), b.WT != nil && sameDir(b.WT.Path, m.d.Snap.Dir):
		return "Already the current branch"
	case b.WT == nil && n > 0:
		return uncommitted(n) + ". Commit or stash first"
	}
	return ""
}

// hereWT 는 현재 작업 트리를 반환한다.
func (m *Model) hereWT() *git.Worktree {
	for _, w := range m.d.Snap.Worktrees {
		if sameDir(w.Path, m.d.Snap.Dir) {
			return w
		}
	}
	return nil
}

// baseTip 은 h의 비교 대상 끝 커밋을 반환한다. 기준이 루트이면 origin/<root>를 쓴다.
func (m *Model) baseTip(h *git.Branch) string {
	base := m.d.Snap.Get(h.Base)
	if base == nil {
		return ""
	}
	if m.d.Rels[h.Name].Against == "origin/"+base.Name && base.Origin != "" {
		return base.Origin
	}
	return base.Tip
}

// Why 는 b에서 해당 키를 사용할 수 없는 사유를 반환한다. 사용 가능하면 빈 문자열이다.
func (m *Model) Why(key string, b *git.Branch) string {
	if b == nil {
		return "No branch selected"
	}
	switch key {
	case "space":
		return m.whyCheckout(b)
	case "p":
		return m.whyPull(b)
	case "r":
		return m.whyRebase(b)
	case "m":
		return m.whyMerge(b)
	case "d":
		return m.whyDelete(b)
	case "P":
		return m.whyPush(b)
	case "B":
		if b.Root {
			return "Root branches have no base"
		}
	case "y":
		if b.WT == nil {
			return "No worktree"
		}
	}
	return ""
}

func (m *Model) coLabel(b *git.Branch) string {
	if b.WT != nil && !m.isHere(b) {
		return "Go to worktree"
	}
	return "Check out"
}

func (m *Model) rbLabel(b *git.Branch) string {
	switch {
	case !m.isHere(b):
		return "Rebase ✓ onto this"
	case b.Root:
		return "Rebase"
	}
	return "Rebase onto the latest " + shortBase(b)
}

func (m *Model) mgLabel(b *git.Branch) string {
	switch {
	case !m.isHere(b):
		return "Merge into ✓"
	case b.Root:
		return "Merge"
	}
	return "Merge the latest " + shortBase(b)
}

// Actions 는 선택한 브랜치에서 실행할 작업 목록을 반환한다.
func (m *Model) Actions(b *git.Branch) []Action {
	if b == nil {
		return nil
	}
	act := func(k, label string) Action {
		a := Action{Key: k, Label: label, Why: m.Why(k, b)}
		if run := runs[k]; run != nil {
			a.Run = func(m *Model) tea.Cmd { return run(m, b) }
		}
		return a
	}
	out := []Action{act("space", m.coLabel(b))}
	if b.Root || m.whyPull(b) == "" {
		out = append(out, act("p", "Pull"))
	}
	out = append(out, act("r", m.rbLabel(b)), act("m", m.mgLabel(b)))
	bl := "New branch here"
	if b.Root {
		bl = "New branch from " + b.Name
	}
	dl := "Delete"
	if m.d.Rels[b.Name].Kind == git.KindMerged {
		dl = "Clean up"
	}
	out = append(out, act("b", bl), act("w", "New worktree"), act("d", dl), act("P", "Push"))
	if !b.Root {
		out = append(out, act("B", "Change base"))
	}
	if b.WT != nil {
		out = append(out, act("y", "Copy path"))
	}
	return out
}

// runAction 은 선택한 브랜치에서 키에 해당하는 작업을 실행하거나 차단 사유를 알린다.
func (m *Model) runAction(key string) (tea.Cmd, bool) {
	b := m.selected()
	if b == nil {
		return m.originAction(key)
	}
	for _, a := range m.Actions(b) {
		if a.Key != key {
			continue
		}
		if a.Why != "" {
			return m.toast(ToastTip, a.Why), true
		}
		if a.Run != nil {
			return a.Run(m), true
		}
		return nil, true
	}
	// 목록에 없는 p, B, y도 누르면 차단 사유를 표시한다.
	if why := m.Why(key, b); why != "" {
		return m.toast(ToastTip, why), true
	}
	return nil, false
}
