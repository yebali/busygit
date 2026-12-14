package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

// withTags 는 main의 최신 커밋과 release의 버전 1.4.0 커밋에 태그를 붙인다.
func withTags(d *Data) *Data {
	now := time.Now()
	d.Snap.Tags = []*git.Tag{
		{Name: "v1.4.1", Hash: hx("m2"), Date: now.Add(-2 * time.Hour)},
		{Name: "v1.4.0", Hash: hx("r2"), Date: now.Add(-72 * time.Hour)},
	}
	return d
}

func TestTagsViewSwitchesWithBrackets(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	m.choose("feature/cart")
	if out := drive(t, m); !strings.Contains(out, "Branches  Tags · 2") || !strings.Contains(out, "◆ v1.4.1") { // 창 제목과 커밋의 태그 이름표
		t.Fatalf("branches view:\n%s", out)
	}
	m.focus = FocusGraph
	out := drive(t, m, key("]"))
	if !m.tagView || m.sel != tagID("v1.4.1") || m.focus != FocusTree {
		t.Fatalf("tags view %v sel %q focus %v", m.tagView, m.sel, m.focus)
	}
	for _, s := range []string{"Branches · 7  Tags", "◆ v1.4.1 2h  보안 패치", "◆ v1.4.0 3d  버전 1.4.0", "Changes · m200000 · v1.4.1", "[ ] branches"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q\n%s", s, out)
		}
	}
	if strings.Index(out, "◆ v1.4.1 2h") > strings.Index(out, "◆ v1.4.0 3d") {
		t.Error("newest tag is not first")
	}
	// 태그 보기 뒤의 브랜치에는 브랜치 단축키가 적용되지 않는다.
	if out = drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, whyTagView) {
		t.Fatalf("d in the tags view:\n%s", out)
	}
	// 각 보기는 이전에 선택한 항목으로 돌아온다.
	drive(t, m, key("down"), key("["))
	if m.tagView || m.sel != "feature/cart" {
		t.Fatalf("back to branches: %v %q", m.tagView, m.sel)
	}
	drive(t, m, key("]"))
	if m.sel != tagID("v1.4.0") {
		t.Fatalf("back to tags: %q", m.sel)
	}
}

func TestTagsSearchAndChip(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	drive(t, m, key("]"))
	drive(t, m, append([]tea.Msg{key("/")}, keys("1.4.0")...)...)
	if m.sel != tagID("v1.4.0") {
		t.Fatalf("search: %q", m.sel)
	}
	if out := drive(t, m, keys("x")...); !strings.Contains(out, "No tag matches '1.4.0x'") {
		t.Fatalf("no match:\n%s", out)
	}
	drive(t, m, key("esc"), key("["))
	// 커밋에서 태그 이름표를 선택하면 태그 보기로 돌아온다.
	m.choose(tagID("v1.4.1"))
	if out := drive(t, m); !m.tagView || !strings.Contains(out, "◆ v1.4.1") {
		t.Fatalf("chip: %v", m.tagView)
	}
}

func TestTagsViewEmpty(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, key("]"))
	if m.sel != "" || !strings.Contains(out, "No tags yet") {
		t.Fatalf("sel %q\n%s", m.sel, out)
	}
	if out = drive(t, m, key("5")); !strings.Contains(out, "No tag selected") {
		t.Fatalf("5 with no tag:\n%s", out)
	}
	if drive(t, m, key("[")); m.sel != "develop" {
		t.Fatalf("back: %q", m.sel)
	}
}

// TestTagsTitleClick 에서는 창 제목의 다른 보기 이름을 클릭하면 전환한다.
func TestTagsTitleClick(t *testing.T) {
	t.Parallel()
	m := fakeWith(withTags(fakeData()), 160, 50)
	click := func(s string) { // 제목은 창의 첫 줄이다.
		x := at(t, lineWith(drive(t, m), s), s)
		drive(t, m, tea.MouseClickMsg{X: x + 1, Y: m.p.Tree.Y, Button: tea.MouseLeft})
	}
	if click("Tags · 2"); !m.tagView {
		t.Fatal("click on Tags did not switch")
	}
	if click("Branches · 7"); m.tagView {
		t.Fatal("click on Branches did not switch back")
	}
}

// TestTagsViewKeepsPaneSize 에서는 태그 수와 무관하게 보기 전환 시 브랜치 창 크기를 유지한다.
func TestTagsViewKeepsPaneSize(t *testing.T) {
	t.Parallel()
	for _, d := range []*Data{fakeData(), withTags(fakeData())} {
		m := fakeWith(d, 160, 50)
		drive(t, m)
		tree := m.p.Tree
		if drive(t, m, key("]")); m.p.Tree != tree {
			t.Fatalf("%d tags: %+v → %+v", len(d.Snap.Tags), tree, m.p.Tree)
		}
	}
}
