package ui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// pullDrop 은 초기화로 사라질 커밋 중 이름을 표시할 개수다. 나머지는 수만 표시한다.
const pullDrop = 3

// pullWay 는 openPull에서 제시하는 원격 변경 반영 방식이다.
type pullWay struct {
	item               ListItem
	cmd                string   // 목록 아래에 표시할 Git 명령
	notes              []string // 명령 아래의 설명
	doing, done, toast string
	verb               string // 충돌 시 직접 수행할 동작명
	run                func(context.Context, git.Runner) error
}

// openPull 은 원격과 갈라졌거나 앞선 루트에서 가져오기 방식을 묻는다. 모두 먼저 원격을 갱신한다.
// 리베이스와 병합은 충돌 시 되돌린다. 초기화로 커밋을 잃지 않게 리베이스가 비활성이어도 처음에는 그 항목을 선택한다.
func (m *Model) openPull(b *git.Branch) tea.Cmd {
	o, src := m.d.Ori[b.Name], "origin/"+b.Name
	mine, _ := m.diverge(b.Tip, b.Origin) // 그래프에 ↑로 표시한 커밋을 최신순으로 정렬
	merges := m.hasMerge(mine)
	n := count(o.Ahead, "local commit")
	reset, drops := m.resetNotes(b, mine, o.Ahead, src, n)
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
	// 리베이스와 병합에는 해당 브랜치의 깨끗한 작업 트리가 필요하다.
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
			if err := git.Fetch(ctx, r); err != nil { // 일반 가져오기처럼 마지막 갱신 후의 원격 변경도 받는다.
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

func (m *Model) resetNotes(b *git.Branch, mine []string, ahead int, src, n string) (string, []string) {

	// 하단은 매번 그리므로 초기화로 사라질 목록은 여기서 한 번만 계산한다.
	head := mine[:min(len(mine), pullDrop)]
	var drops []string
	for _, h := range head {
		subj := ""
		if c := m.commit(h); c != nil {
			subj = c.Subject
		}
		drops = append(drops, fg(cBehind).r(ansi.Truncate("! Drops "+short(h)+" "+subj, 64, "…")))
	}
	switch rest := ahead - len(head); {
	case rest > 0 && len(head) == 0: // 읽은 이력 밖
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
	return reset, drops
}

func (m *Model) hasMerge(hashes []string) bool {
	for _, h := range hashes {
		if c := m.commit(h); c != nil && len(c.Parents) > 1 {
			return true
		}
	}
	return false
}
