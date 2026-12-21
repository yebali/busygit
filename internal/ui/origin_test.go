package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// withOriginOnly 는 테스트 저장소에 원격에만 있는 feature/refund를 추가한다.
func withOriginOnly(d *Data) *Data {
	o := &git.Branch{Name: "feature/refund", Tip: hx("o3"), Origin: hx("o3"), Base: "develop", Date: time.Now().Add(-2 * time.Hour), OriginOnly: true}
	d.Snap.OriginOnly = []*git.Branch{o}
	d.Rels[o.Name] = git.Rel{Kind: git.KindAhead, Against: "origin/develop", Ahead: 2, Behind: 5}
	d.Ori[o.Name] = git.OriRel{Kind: git.OriSame}
	return d
}

func rowIDs(m *Model) []string {
	var out []string
	for _, r := range m.treeRows() {
		out = append(out, r.id())
	}
	return out
}

func TestOriginOnlyGroupUnderLocal(t *testing.T) {
	t.Parallel()
	m := fakeWith(withOriginOnly(fakeData()), 160, 50)
	out := drive(t, m)
	ids := rowIDs(m)
	if n := len(ids); n < 2 || ids[n-2] != originGroup || ids[n-1] != "feature/refund" {
		t.Fatalf("rows %v", ids)
	}
	for _, s := range []string{"▾ origin only · 1", "○ feature/refund kim · 2h", "develop    ↓5", "origin/feature/refund"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	// 좁을 때는 작성자를 먼저 빼고 짧은 시간 표기를 유지한다.
	if l := ansi.Strip(m.treeLine(m.d.Snap.OriginOnly[0], 30)); !strings.Contains(l, "refund 2h") || strings.Contains(l, "kim") {
		t.Errorf("narrow %q", l)
	}
}

func TestOriginOnlyFoldAndSearch(t *testing.T) {
	t.Parallel()
	m := fakeWith(withOriginOnly(fakeData()), 160, 50)
	m.sizes.Left = 0.35 // 접힌 그룹의 요약 줄이 다 들어가는 너비
	drive(t, m)
	m.choose("feature/refund")
	out := drive(t, m, key("up"), key("enter"))
	if m.sel != originGroup || !strings.Contains(out, "▸ origin only · 1 · newest feature/refund 2h") || strings.Contains(out, "○ feature/refund") {
		t.Fatalf("fold: sel %q\n%s", m.sel, out)
	}
	out = drive(t, m, append([]tea.Msg{key("/")}, keys("refund")...)...)
	if m.sel != "feature/refund" || !strings.Contains(out, "○ feature/refund") {
		t.Fatalf("search: sel %q\n%s", m.sel, out)
	}
	// 검색 전 접혀 있던 그룹에서도 검색 종료 후 찾은 행을 유지한다.
	if out = drive(t, m, key("esc")); m.sel != "feature/refund" || !strings.Contains(out, "○ feature/refund") {
		t.Fatalf("after search: sel %q\n%s", m.sel, out)
	}
}

func TestSpaceOnOriginOnlyAsksWhere(t *testing.T) {
	t.Parallel()
	m := fakeWith(withOriginOnly(fakeData()), 160, 50)
	drive(t, m)
	m.choose("feature/refund")
	out := drive(t, m, key("space"))
	for _, s := range []string{"Check out feature/refund", "Here", "New worktree", filepath.Join("code", "shop-api-refund"), "2 commits not in develop", "Tracks origin/feature/refund"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	drive(t, m, key("esc"))
	if out := drive(t, m, key("r")); !strings.Contains(out, whyOriginOnly) {
		t.Errorf("r on an origin-only branch:\n%s", out)
	}
}

func TestDeleteOriginOnlyBranch(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	const name = "feature/refund"
	r.Git("push", "-q", "origin", "HEAD:refs/heads/"+name)
	m := repoModel(t, r, r.Dir)
	m.choose(name)
	out := drive(t, m, key("d"))
	if !strings.Contains(out, "Delete the remote branch origin/feature/refund?") {
		t.Fatal(out)
	}
	drive(t, m, key("esc"))
	if m.mod != nil || m.sel != name || r.Git("ls-remote", "--heads", "origin", name) == "" {
		t.Fatal("cancel did not preserve the selected remote branch")
	}
	out = drive(t, m, key("d"), key("enter"))
	pane := branchPane(m)
	if !strings.Contains(pane, "✓ Deleted") || !strings.Contains(pane, "/refund") || !strings.Contains(out, "Deleted origin/"+name) || m.d.Snap.GetOriginOnly(name) != nil {
		t.Fatalf("remote deletion result:\n%s", out)
	}
	if r.Git("ls-remote", "--heads", "origin", name) != "" || r.Git("branch", "--list", name) != "" {
		t.Fatal("branch still exists after remote deletion")
	}
}
