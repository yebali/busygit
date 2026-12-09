package ui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// pullDrop is how many of the commits a reset drops the dialog names one by one; the rest are counted.
const pullDrop = 3

// pullWay is one way openPull offers to take origin/<name>.
type pullWay struct {
	item               ListItem
	cmd                string   // the git command shown under the list
	notes              []string // the lines under the command
	doing, done, toast string
	verb               string // for a conflict: "Do the <verb> yourself"
	run                func(context.Context, git.Runner) error
}

// openPull is p on a branch with commits origin does not have (diverged, or a root that is only ahead): pick how to take origin/<name>.
// Every way fetches first, like the plain pull. Rebase and merge run in the branch's worktree and are undone on a conflict;
// reset drops the branch's own commits. The selection starts on rebase even when it can't run, so p enter never drops commits.
func (m *Model) openPull(b *git.Branch) tea.Cmd {
	o, src := m.d.Ori[b.Name], "origin/"+b.Name
	mine, _ := m.diverge(b.Tip, b.Origin) // the commits the graph marks ↑, newest first
	merges := false
	for _, h := range mine {
		if c := m.commit(h); c != nil && len(c.Parents) > 1 {
			merges = true
		}
	}
	n := count(o.Ahead, "local commit")

	// What a reset drops, built once here: foot runs on every frame.
	head := mine[:min(len(mine), pullDrop)]
	var drops []string
	for _, h := range head {
		subj := ""
		if c := m.commit(h); c != nil {
			subj = c.Subject
		}
		drops = append(drops, fg(cBehind).r(ansi.Truncate("! Drops "+short(h)+" "+subj, 64, "…")))
	}
	switch rest := o.Ahead - len(head); {
	case rest > 0 && len(head) == 0: // outside the loaded history
		drops = append(drops, fg(cBehind).r("! Drops "+n))
	case rest > 0:
		drops = append(drops, fg(cBehind).r(fmt.Sprintf("  and %d more", rest)))
	}
	reset := "git reset --keep " + src
	if b.WT != nil {
		drops = append(drops, fg(cMut).r("Uncommitted changes are kept · git stops if they'd be overwritten"))
	} else {
		reset = "git update-ref refs/heads/" + b.Name + " " + src
	}
	drops = append(drops, fg(cMut).r("The old tip "+short(b.Tip)+" stays in the reflog"))
	undone := []string{fg(cMut).r("On a conflict it's undone right away and the conflicting files are listed")}

	ways := []pullWay{{
		item: ListItem{Label: "Rebase", Desc: "Replays " + n + " on top of " + src}, cmd: "git rebase " + src, notes: undone,
		doing: "Rebasing " + b.Name + " onto " + src, done: "Rebased " + b.Name + " onto " + src, verb: "rebase",
		run: func(ctx context.Context, _ git.Runner) error {
			return git.Rebase(ctx, b.WT.Path, b, src, "", false, "")
		},
	}, {
		item: ListItem{Label: "Merge", Desc: "Adds a merge commit joining " + src}, cmd: "git merge --no-ff " + src, notes: undone,
		doing: "Merging " + src + " into " + b.Name, done: "Merged " + src + " into " + b.Name, verb: "merge",
		run: func(ctx context.Context, _ git.Runner) error {
			return git.Merge(ctx, b.WT.Path, b.Name, src, git.MergeCommit)
		},
	}, {
		item: ListItem{Label: "Reset to origin", Desc: "Drops " + n + " and matches " + src}, cmd: reset, notes: drops,
		doing: "Resetting " + b.Name + " to " + src, done: "Reset " + b.Name + " to " + src, verb: "reset",
		toast: "Reset " + b.Name + " to " + src + " · was at " + short(b.Tip),
		run:   func(ctx context.Context, r git.Runner) error { return git.ResetToOrigin(ctx, r, b) },
	}}
	// Rebase and merge run in the branch's worktree, so they need one, clean.
	var why string
	switch {
	case o.Kind == git.OriOut:
		why = "Nothing to pull · push with P, or pick Reset to origin"
	case b.WT == nil:
		why = "Not checked out · check it out with space first"
	case dirty(b) > 0:
		why = uncommitted(dirty(b)) + " · commit first"
	}
	ways[0].item.Why, ways[1].item.Why = why, why
	if why == "" && merges {
		ways[0].item.Why = "Not possible: the local commits include merge commits"
	}
	items := make([]ListItem, len(ways))
	for i, w := range ways {
		items[i] = w.item
	}

	name := fg(cFg).bold().r(b.Name)
	if m.isHere(b) {
		name = fg(cWt).bold().r("✓ " + b.Name)
	}
	up, dn := oriArrows(o)
	theirs := fg(cMut).r(" · nothing new")
	if o.Behind > 0 {
		theirs = fg(cMut).r(" · ") + dn + fg(cMut).r(" to pull")
	}
	top := []string{
		fg(cMut).r("local   ") + name + fg(cMut).r(" · ") + up + fg(cMut).r(" not on origin"),
		fg(cMut).r("origin  ") + fg(cFg).bold().r(src) + theirs,
	}
	if !b.Root && o.Kind == git.OriDiv {
		top = append(top, "", fg(cMut).r("Rebased it yourself? Push with P instead (--force-with-lease)"))
	}
	foot := func(i int) []string {
		return append([]string{"", fg(cMut).r("git fetch && " + ways[i].cmd)}, ways[i].notes...)
	}
	m.list("Pull · how?", top, items, 0, foot, "Pull", func(m *Model, i int) tea.Cmd {
		w := ways[i]
		return m.remoteOp(b.Name, w.doing, w.done, func(ctx context.Context, r git.Runner) error {
			if err := git.Fetch(ctx, r); err != nil { // like the plain pull: take what origin got since the last fetch
				return err
			}
			return conflictLines(w.run(ctx, r), w.doing+" hit a conflict, so it was undone", w.verb)
		}, func(m *Model) string {
			m.choose(b.Name)
			if w.toast != "" {
				return w.toast
			}
			return w.done
		})
	})
	return nil
}
