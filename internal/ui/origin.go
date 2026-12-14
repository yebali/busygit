package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

const whyOriginOnly = "Only on origin · press space to check it out first"

// originSel 은 원격에만 있는 브랜치를 선택했을 때 해당 브랜치를 반환한다.
func (m *Model) originSel() *git.Branch { return m.d.Snap.GetOriginOnly(m.sel) }

// hasOrigin 은 원격 브랜치가 있는지 확인한다. 없으면 원격 전용 그룹도 숨긴다.
func (m *Model) hasOrigin() bool {
	if len(m.d.Snap.OriginOnly) > 0 {
		return true
	}
	return slices.ContainsFunc(m.d.Snap.Branches, func(b *git.Branch) bool { return b.Origin != "" })
}

// originOpen 은 제목 행에서 Enter로 접힘을 전환한다. 검색 중이거나 원격 브랜치를 선택한 동안은 펼쳐 둔다.
func (m *Model) originOpen() bool {
	return !m.originFold || m.originSel() != nil || m.search != nil && strings.TrimSpace(m.search.q) != ""
}

// foldOrigin 은 원격 전용 그룹을 접거나 펼친다. 접으면 내부 선택을 제목으로 옮긴다.
func (m *Model) foldOrigin() {
	m.originFold = !m.originFold
	if m.originFold && m.originSel() != nil {
		m.choose(originGroup)
	}
	m.tFollow = true
}

// age 는 경과 시간에서 ago를 뺀 짧은 표기다.
func (m *Model) age(t time.Time) string { return strings.TrimSuffix(ago(m.now(), t), " ago") }

// originTags 는 병합 여부나 커밋 없음과 경과 시간을 표시하고 공간이 충분하면 작성자도 표시한다.
func (m *Model) originTags(b *git.Branch) []tag {
	var t []tag
	switch m.d.Rels[b.Name].Kind {
	case git.KindMerged:
		t = append(t, tag{s: fg(cMut).r("merged"), must: true})
	case git.KindBehind:
		t = append(t, tag{s: fg(cBehind).r("no commits"), must: true})
	}
	age := fg(cMut).r(m.age(b.Date))
	long := age
	if c := m.commit(b.Tip); c != nil && strings.TrimSpace(c.Author) != "" {
		long = fg(cDim).r(strings.Fields(c.Author)[0]+" · ") + age
	}
	return append(t, tag{long, true, age})
}

// groupLine 은 원격 전용 그룹의 제목 행이다. 접으면 최신 브랜치를, 비어 있으면 none을 표시한다.
func (m *Model) groupLine(w int) string {
	sel, n := m.sel == originGroup, len(m.d.Snap.OriginOnly)
	line := " "
	if sel {
		line = fg(cKey).r("▌")
	}
	if row, symbol := m.rowMark(); row == originGroup && symbol != "" {
		line += symbol
	} else {
		line += " "
	}
	switch n {
	case 0:
		line += "  " + fg(cDim).bold().r("origin only") + fg(cDim).r(" · none")
	default:
		arrow := "▾"
		if !m.originOpen() {
			arrow = "▸"
		}
		line += fg(cMut).r(arrow) + " " + fg(cMut).bold().r("origin only") + fg(cDim).r(fmt.Sprintf(" · %d", n))
		if !m.originOpen() {
			o := slices.MaxFunc(m.d.Snap.OriginOnly, func(x, y *git.Branch) int { return x.Date.Compare(y.Date) })
			line += fg(cDim).r(" · newest ") + m.nameText(o, false) + " " + fg(cMut).r(m.age(o.Date))
		}
	}
	line += " "
	line = fit(line+fg(cLine).r(strings.Repeat("─", max(w-ansi.StringWidth(line), 0))), w)
	if sel {
		line = paint(line, cSel)
	}
	return line
}

// originAction 은 원격 전용 그룹의 제목이나 브랜치에서 누른 작업 키를 처리한다.
func (m *Model) originAction(key string) (tea.Cmd, bool) {
	if runs[key] == nil {
		return nil, false
	}
	if m.tagView {
		return m.toast(ToastTip, whyTagView), true
	}
	if m.sel == originGroup && key == "space" {
		m.foldOrigin()
		return nil, true
	}
	o := m.originSel()
	switch {
	case o == nil:
		return nil, false
	case key == "d":
		if why := m.whyDelete(o); why != "" {
			return m.toast(ToastTip, why), true
		}
		m.deleteOrigin(o)
		return nil, true
	case key == "space":
		m.checkoutOrigin(o)
		return nil, true
	}
	return m.toast(ToastTip, whyOriginOnly), true
}

// checkoutOrigin 은 현재 폴더와 새 작업 트리 중 체크아웃할 곳을 묻는다. 둘 다 원격을 추적하는 로컬 브랜치를 만들고 기준은 추정한다.
func (m *Model) checkoutOrigin(o *git.Branch) {
	name, s := o.Name, m.d.Snap
	path := git.WorktreePath(s.Top, name)
	here := ListItem{Label: "Here", Desc: "Switches " + home(s.Dir) + " to it", Why: m.whyCheckout(o)}
	sel := 0
	if here.Why != "" {
		sel = 1
	}
	top := fg(cMut).r("Only on origin")
	switch r := m.d.Rels[name]; {
	case r.Kind == git.KindMerged:
		top += fg(cMut).r(" · already merged into " + o.Base)
	case r.Kind == git.KindAhead && o.Base != "":
		top += fg(cMut).r(" · ") + fg(cAhead).r(count(r.Ahead, "commit")) + fg(cMut).r(" not in "+o.Base)
	}
	foot := func(int) []string { return []string{fg(cMut).r("Tracks origin/" + name)} }
	items := []ListItem{here, {Label: "New worktree", Desc: home(path), Why: folderErr(path)}}
	m.list("Check out "+name, []string{top}, items, sel, foot, "Check out", func(m *Model, i int) tea.Cmd {
		if i == 0 {
			dir := m.dir
			return m.runBranch(name, "Checking out "+name, "Checked out "+name, func(ctx context.Context) error { return git.CheckoutOrigin(ctx, dir, name) }, func(m *Model) tea.Cmd {
				return tea.Batch(m.afterSwitch(name), m.toast(ToastOK, "Checked out "+name+" · tracking origin/"+name))
			})
		}
		r := git.Runner{Dir: s.Top}
		return m.runBranch(name, "Creating worktree for "+name, "Created worktree for "+name, func(ctx context.Context) error { return git.WorktreeOrigin(ctx, r, path, name) },
			created(name, "Created a worktree at "+home(path)+" · tracking origin/"+name))
	})
}
