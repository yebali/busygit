package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

func init() {
	runs["r"] = (*Model).openRebase
	runs["m"] = (*Model).openMerge
}

// lines is a multi-line error (applyOp shows it split per line).
type lines []string

func (l lines) Error() string { return strings.Join(l, "\n") }

// conflictLines turns an operation rolled back due to a conflict into the lines to show. Other errors are left as is.
func conflictLines(err error, head, verb string) error {
	var c *git.Conflict
	if !errors.As(err, &c) {
		return err
	}
	out := lines{head}
	if c.Stop != "" {
		out = append(out, "Stopped at "+c.Stop)
	}
	return append(out, "Conflicting files: "+strings.Join(c.Files, ", "), "Do the "+verb+" yourself in your editor")
}

// openRebase is r: moves the current branch (✓) onto the cursor branch. If the cursor is on the current branch, onto the latest of its base.
func (m *Model) openRebase(b *git.Branch) tea.Cmd {
	h := m.here()
	rel := m.d.Rels[h.Name]
	to := b.Name
	if m.isHere(b) {
		to = h.Base
	}
	same := to == h.Base
	ff := same && rel.Kind == git.KindBehind
	onto, from, record := to, rel.Against, to
	if b.Root && b.Origin != "" { // onto a root, onto the latest origin/<root>
		onto = "origin/" + b.Name
	}
	if same {
		onto, from, record = rel.Against, "", ""
	}
	at := "  " + fg(cMut).r("· current base")
	if !same {
		at = ""
	}
	what := fmt.Sprintf("Moves this branch's %s onto the tip of %s", count(rel.Ahead, "commit"), to)
	if rel.Ahead == 0 {
		what = fmt.Sprintf("No commits of its own, so it just moves to the tip of %s", to)
	}
	body := []string{
		fg(cMut).r("branch  ") + fg(cWt).bold().r("✓ "+h.Name),
		fg(cMut).r("onto    ") + fg(cFg).bold().r(to) + at,
		"",
		fg(cMut).r(what),
	}
	if !same {
		body = append(body, fg(cMut).r("Sets gh-merge-base to "+to))
	}
	here, dir := h, m.dir
	m.confirm("Rebase", body, "Rebase", func(m *Model) tea.Cmd {
		return m.runBranch(here.Name, "Rebasing "+here.Name+" onto "+to, "Rebased "+here.Name+" onto "+to, func(ctx context.Context) error {
			err := git.Rebase(ctx, dir, here, onto, from, ff, record)
			return conflictLines(err, "Rebasing "+here.Name+" onto "+to+" hit a conflict, so it was undone", "rebase")
		}, func(m *Model) tea.Cmd {
			m.choose(here.Name)
			if ff {
				return m.toast(ToastOK, "Moved to the tip of "+to)
			}
			return m.toast(ToastOK, "Rebased ✓ "+here.Name+" onto "+to)
		})
	})
	return nil
}

// only is the number of commits reachable from a but not from b within the loaded history, and whether any of them is a merge commit.
func (m *Model) only(a, b string) (n int, merges bool) {
	ra, rb := m.reachOf(a), m.reachOf(b)
	for h := range ra {
		if !rb[h] {
			n++
			if c := m.commit(h); c != nil && len(c.Parents) > 1 {
				merges = true
			}
		}
	}
	return n, merges
}

// openMerge is m: picks how to merge the cursor branch (or its latest base if the cursor is on the current branch) into the current branch (✓).
func (m *Model) openMerge(b *git.Branch) tea.Cmd {
	h := m.here()
	src, tip := b.Name, b.Tip
	if m.isHere(b) {
		src, tip = m.d.Rels[h.Name].Against, m.baseTip(h)
	}
	n, merges := m.only(tip, h.Tip)
	mine, _ := m.only(h.Tip, tip)
	type how struct {
		h   git.MergeHow
		cmd string
	}
	hows := []how{
		{git.MergeCommit, "git merge --no-ff " + src},
		{git.MergeFF, "git merge --ff-only " + src},
		{git.MergeSquash, "git merge --squash " + src + " && git commit"},
		{git.MergePick, "git cherry-pick " + h.Name + ".." + src},
	}
	items := []ListItem{
		{Label: "Merge commit", Desc: fmt.Sprintf("Keeps the %s and adds a merge commit", count(n, "commit"))},
		{Label: "Fast-forward", Desc: "Just moves ✓ to the tip of " + src + " · no new commit"},
		{Label: "Squash", Desc: fmt.Sprintf("Squashes the %s into one on top of ✓", count(n, "commit"))},
		{Label: "Cherry-pick", Desc: fmt.Sprintf("Replays the %s on top of ✓ with new hashes, in one line", count(n, "commit"))},
	}
	if mine > 0 {
		items[1].Why = fmt.Sprintf("Not possible: ✓ has %s of its own", count(mine, "commit"))
	}
	if merges {
		items[3].Why = "Not possible: it contains merge commits"
	}
	top := []string{
		fg(cMut).r("merge  ") + fg(cFg).bold().r(src) + fg(cMut).r(" · "+count(n, "commit")),
		fg(cMut).r("into   ") + fg(cWt).bold().r("✓ "+h.Name),
	}
	foot := func(i int) []string {
		out := []string{"", fg(cMut).r(hows[i].cmd)}
		if hows[i].h == git.MergeSquash || hows[i].h == git.MergePick {
			out = append(out, fg(cBehind).r("! New hashes, so "+src+" won't show as merged · delete it with d when done"))
		}
		return append(out, fg(cMut).r("On a conflict it's undone right away and the conflicting files are listed"))
	}
	here, dir := h.Name, m.dir
	m.list("Merge · how?", top, items, 0, foot, "Merge", func(m *Model, i int) tea.Cmd {
		w := hows[i].h
		action, result := "Merging", "Merged"
		switch w {
		case git.MergeFF:
			action, result = "Fast-forwarding", "Fast-forwarded"
		case git.MergeSquash:
			action, result = "Squashing", "Squashed"
		case git.MergePick:
			action, result = "Cherry-picking", "Cherry-picked"
		}
		target := src + " into " + here
		if w == git.MergeFF {
			target = here + " to " + src
		}
		return m.runBranch(here, action+" "+target, result+" "+target, func(ctx context.Context) error {
			err := git.Merge(ctx, dir, here, src, w)
			return conflictLines(err, "Merging "+src+" into ✓ "+here+" hit a conflict, so it was undone", "merge")
		}, func(m *Model) tea.Cmd {
			m.choose(here)
			msg := "Merged " + src + " into ✓ " + here
			switch w {
			case git.MergeFF:
				msg = fmt.Sprintf("Fast-forwarded ✓ %s to the tip of %s · %s", here, src, count(n, "commit"))
			case git.MergeSquash:
				msg = fmt.Sprintf("Squashed %s from %s into one · delete the branch with d when done", count(n, "commit"), src)
			case git.MergePick:
				msg = fmt.Sprintf("Replayed %s from %s on top of ✓ %s · delete the branch with d when done", count(n, "commit"), src, here)
			}
			return m.toast(ToastOK, msg)
		})
	})
	return nil
}
