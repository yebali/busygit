package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// tagPrefix starts m.sel while a tag is selected. A branch name can't contain ':', so the two never collide.
const tagPrefix = "tag:"

const whyTagView = "On tags · [ ] goes back to branches"

func tagID(name string) string { return tagPrefix + name }

// tagSel is the selected tag, nil while a branch is selected.
func (m *Model) tagSel() *git.Tag {
	if name, ok := strings.CutPrefix(m.sel, tagPrefix); ok {
		return m.d.Snap.Tag(name)
	}
	return nil
}

// selRef is the commit and label of a selection with no local branch: a branch only on origin, or a tag. "" for anything else.
func (m *Model) selRef() (hash, label string) {
	if o := m.originSel(); o != nil {
		return o.Tip, "origin/" + o.Name
	}
	if t := m.tagSel(); t != nil {
		return t.Hash, t.Name
	}
	return "", ""
}

// tagsAt is the tags on commit h, newest first.
func (m *Model) tagsAt(h string) []*git.Tag {
	if m.tagIdx == nil {
		m.tagIdx = map[string][]*git.Tag{}
		for _, t := range m.d.Snap.Tags {
			m.tagIdx[t.Hash] = append(m.tagIdx[t.Hash], t)
		}
	}
	return m.tagIdx[h]
}

// switchView turns the Branches pane between branches and tags. Each view keeps its own selection.
func (m *Model) switchView() {
	m.tagView = !m.tagView
	m.sel, m.otherSel = m.otherSel, m.sel
	if m.treeIndex(m.treeRows()) < 0 {
		m.sel = m.defaultSel()
	}
	m.selChanged = true
	m.tFollow, m.srcBranch = true, true
}

// tagLine draws one tag row: ◆ name, its age, then the commit's subject as far as it fits.
func (m *Model) tagLine(t *git.Tag, w int) string {
	sel := tagID(t.Name) == m.sel
	mark, s := " ", fg(cFg)
	if sel {
		mark, s = fg(cKey).r("▌"), s.bold()
	}
	line := mark + fg(cKey).r("◆") + " " + m.highlight(t.Name, s) + " " + fg(cMut).r(m.age(t.Date))
	if c := m.commit(t.Hash); c != nil {
		line += "  " + fg(cDim).r(c.Subject)
	}
	line = fit(line, w)
	if sel {
		line = paint(line, cSel)
	}
	return line
}

// viewTitle is the Branches pane title: the shown view in bold, the other one dimmed with its count.
// ox and ow are where the other view's name sits in the title, for clicking it.
func (m *Model) viewTitle() (title string, ox, ow int) {
	other := fmt.Sprintf("Tags · %d", len(m.d.Snap.Tags))
	if m.tagView {
		other = fmt.Sprintf("Branches · %d", len(m.d.Snap.Branches))
		return fg(cDim).r(other) + "  " + fg(cFg).bold().r("Tags"), 0, ansi.StringWidth(other)
	}
	shown := fg(cFg).bold().r("Branches") + m.titleSpin()
	return shown + "  " + fg(cDim).r(other), ansi.StringWidth(shown) + 2, ansi.StringWidth(other)
}
