package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

func init() { runs["d"] = (*Model).openDelete }

// openDelete 는 d로 삭제 범위를 고른다. 아래로 갈수록 범위가 넓어진다.
func (m *Model) openDelete(b *git.Branch) tea.Cmd {
	var scopes []git.Scope
	var items []ListItem
	if b.WT != nil {
		scopes = append(scopes, git.ScopeWorktree)
		items = append(items, ListItem{Label: "Worktree only", Desc: "Keeps the branch · " + home(b.WT.Path)})
	}
	scopes = append(scopes, git.ScopeLocal)
	items = append(items, ListItem{Label: "Local branch too", Desc: "Also deletes its worktree, if any"})
	if b.Origin != "" {
		scopes = append(scopes, git.ScopeRemote)
		items = append(items, ListItem{Label: "Remote branch too", Desc: "Also deletes origin/" + b.Name})
	}
	s, r := m.d.Snap, m.d.Rels[b.Name]
	var top []string
	if r.Kind == git.KindAhead && r.Ahead > 0 {
		top = append(top, fg(cBehind).r(fmt.Sprintf("%s not in %s", count(r.Ahead, "commit"), b.Base)))
	}
	plans := make([]git.DeletePlan, len(scopes))
	for i, sc := range scopes {
		plans[i] = git.PlanDelete(s, m.d.Rels, b, sc)
	}
	// 자기 커밋이 없어 -d로 지워지는 브랜치는 잃는 커밋이 없으므로 브랜치까지 지우는 범위를 먼저 고른다.
	want := git.ScopeLocal
	if b.WT != nil && plans[0].Force {
		want = git.ScopeWorktree
	}
	foot := func(i int) []string {
		p := plans[i]
		var out []string
		if n := len(p.Children); n > 0 {
			out = append(out, fg(cMut).r(fmt.Sprintf("Moves %s (%s) under %s", count(n, "child branch"), strings.Join(p.Children, ", "), p.NewBase)))
		}
		if p.Force && p.Scope >= git.ScopeLocal {
			out = append(out, fg(cBehind).r("Not merged, so it's deleted with -D"))
		}
		return out
	}
	m.list("Delete "+b.Name+" · how far?", top, items, slices.Index(scopes, want), foot, "Delete", func(m *Model, i int) tea.Cmd {
		return m.deleteBranch(s, plans[i])
	})
	return nil
}

func (m *Model) deleteOrigin(b *git.Branch) {
	ref := "origin/" + b.Name
	at := m.treeIndex(m.treeRows())
	body := []string{"Delete the remote branch " + ref + "?"}
	if rel := m.d.Rels[b.Name]; rel.Ahead > 0 && b.Base != "" {
		body = append(body, count(rel.Ahead, "commit")+" not in "+b.Base)
	}
	m.confirm("Delete remote branch", body, "Delete", func(m *Model) tea.Cmd {
		return m.remoteOp(b.Name, "Deleting "+ref, "Deleted "+ref, func(ctx context.Context, r git.Runner) error {
			return git.DeleteRemoteBranch(ctx, r, b.Name)
		}, func(m *Model) string {
			m.activity.row = originGroup
			m.pickNear(at)
			return "Deleted " + ref
		})
	})
}

// pickNear 는 연속 삭제를 위해 삭제한 행 위치나 바로 위의 브랜치를 선택한다.
func (m *Model) pickNear(i int) {
	rows := m.treeRows()
	for j := min(i, len(rows)-1); j >= 0; j-- {
		if rows[j].B != nil {
			m.choose(rows[j].B.Name)
			return
		}
	}
}

func (m *Model) deleteBranch(s *git.Snapshot, p git.DeletePlan) tea.Cmd {
	at := m.treeIndex(m.treeRows())
	target := p.Branch
	switch p.Scope {
	case git.ScopeWorktree:
		target = "worktree for " + p.Branch
	case git.ScopeRemote:
		target = p.Branch + " and origin/" + p.Branch
	}
	if p.Scope == git.ScopeRemote && m.bgFetch { // 다른 원격 작업과 동일하게 처리한다.
		return m.toast(ToastTip, fetchBusy)
	}
	return m.accountOp(p.Branch, "Deleting "+target, "Deleted "+target, func(ctx context.Context, known map[string]string) (string, string, error) {
		return git.Delete(ctx, s, p, known)
	}, func(m *Model) string {
		msg := "Deleted " + p.Branch
		if p.Scope == git.ScopeWorktree {
			msg = "Deleted the " + p.Branch + " worktree · the branch is kept"
		} else {
			m.pickNear(at)
		}
		if n := len(p.Children); n > 0 {
			msg += fmt.Sprintf(" · moved %s under %s", count(n, "child branch"), p.NewBase)
		}
		return msg
	})
}
