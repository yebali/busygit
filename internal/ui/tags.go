package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// tagPrefix 는 태그를 선택했을 때 m.sel 앞에 붙인다. 브랜치명에 쓸 수 없는 콜론을 포함해 충돌을 막는다.
const tagPrefix = "tag:"

const whyTagView = "On tags · [ ] goes back to branches"

func tagID(name string) string { return tagPrefix + name }

// tagSel 은 선택한 태그를 반환하고 브랜치를 선택했으면 nil을 반환한다.
func (m *Model) tagSel() *git.Tag {
	if name, ok := strings.CutPrefix(m.sel, tagPrefix); ok {
		return m.d.Snap.Tag(name)
	}
	return nil
}

// selRef 는 원격 전용 브랜치나 태그의 커밋과 표시명을 반환한다. 그 외에는 빈 문자열이다.
func (m *Model) selRef() (hash, label string) {
	if o := m.originSel(); o != nil {
		return o.Tip, "origin/" + o.Name
	}
	if t := m.tagSel(); t != nil {
		return t.Hash, t.Name
	}
	return "", ""
}

// tagsAt 은 커밋 h의 태그를 최신순으로 반환한다.
func (m *Model) tagsAt(h string) []*git.Tag {
	if m.tagIdx == nil {
		m.tagIdx = map[string][]*git.Tag{}
		for _, t := range m.d.Snap.Tags {
			m.tagIdx[t.Hash] = append(m.tagIdx[t.Hash], t)
		}
	}
	return m.tagIdx[h]
}

// switchView 는 브랜치와 태그 보기를 전환하며 각 보기의 선택을 유지한다.
func (m *Model) switchView() {
	m.tagView = !m.tagView
	m.sel, m.otherSel = m.otherSel, m.sel
	if m.treeIndex(m.treeRows()) < 0 {
		m.sel = m.defaultSel()
	}
	m.selChanged = true
	m.tFollow, m.srcBranch = true, true
}

// tagLine 은 ◆와 이름, 경과 시간을 그린 뒤 남은 공간에 커밋 제목을 표시한다.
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

// viewTitle 은 현재 보기를 굵게, 다른 보기와 개수는 흐리게 표시한다. ox와 ow는 다른 보기를 클릭할 위치와 너비다.
func (m *Model) viewTitle() (title string, ox, ow int) {
	other := fmt.Sprintf("Tags · %d", len(m.d.Snap.Tags))
	if m.tagView {
		other = fmt.Sprintf("Branches · %d", len(m.d.Snap.Branches))
		return fg(cDim).r(other) + "  " + fg(cFg).bold().r("Tags"), 0, ansi.StringWidth(other)
	}
	shown := fg(cFg).bold().r("Branches")
	return shown + "  " + fg(cDim).r(other), ansi.StringWidth(shown) + 2, ansi.StringWidth(other)
}
