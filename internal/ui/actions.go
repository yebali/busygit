package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// Action is one operation available on the selected branch. If Why is set, pressing the key shows that reason as a toast.
type Action struct {
	Key, Label, Why string
	Run             func(*Model) tea.Cmd
}

// runs holds the run function per key. Each action's file fills it in its init.
var runs = map[string]func(*Model, *git.Branch) tea.Cmd{}

func (m *Model) here() *git.Branch { return m.d.Snap.HereBranch() }

func dirty(b *git.Branch) int {
	if b == nil || b.WT == nil {
		return 0
	}
	return b.WT.Dirty
}

// uncommitted is the text for the number of uncommitted changed files: "3 uncommitted files".
func uncommitted(n int) string { return count(n, "uncommitted file") }

func busy(b *git.Branch) bool { return b != nil && b.WT != nil && b.WT.Busy }

func (m *Model) isHere(b *git.Branch) bool { return b != nil && b.Name == m.d.Snap.Here }

func (m *Model) isMerged(b *git.Branch) bool {
	return !b.Root && b.WT == nil && m.d.Rels[b.Name].Kind == git.KindMerged
}

// shortBase calls a non-root base just 'base' so the text fits on one line.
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

// baseCands are the branches other than b, its descendants, and merged branches.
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

// contains reports whether target is reachable from tip within the loaded history. Older history that is not loaded is unknown (false).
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
	// Diverged, p asks how to pull (openPull). A root only ahead does too, for its reset: commits on a root are usually a slip.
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

// whyCheckout looks only at the current worktree's changes, even when there is no current branch (detached HEAD).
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

// hereWT is the worktree busygit is currently in.
func (m *Model) hereWT() *git.Worktree {
	for _, w := range m.d.Snap.Worktrees {
		if sameDir(w.Path, m.d.Snap.Dir) {
			return w
		}
	}
	return nil
}

// baseTip is the tip of h's comparison target (Against): origin/<root> if base is the root.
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

// Why is the reason the key's action cannot be done on b ("" if it can).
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

// Actions are the operations on the selected branch: space, (p), r, m, b, w, d, P, (B), (y).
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

// runAction performs the key's action on the selected branch. If blocked, it shows the reason as a toast.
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
	// actions not in Actions (p, B, y) also show why they cannot be done when pressed
	if why := m.Why(key, b); why != "" {
		return m.toast(ToastTip, why), true
	}
	return nil, false
}
