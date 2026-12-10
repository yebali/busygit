package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCreateAndPublishBranchFromHelp(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	paste := func(s string) tea.Msg { return tea.PasteMsg{Content: s} }
	drive(t, m, key("?"), paste("Commands"), key("enter"), paste("new branch"), key("enter"))
	if _, ok := m.mod.(*newBox); !ok {
		t.Fatalf("help → palette → new branch opened %T", m.mod)
	}
	const name = "feature/한글"
	drive(t, m, paste(name+"\r\nignored"), key("enter"))
	if m.sel != name || r.Git("config", "branch."+name+".gh-merge-base") != "develop" {
		t.Fatalf("new branch selection or recorded base is wrong: %q", m.sel)
	}
	drive(t, m, key("space"), key("P"))
	if got := r.Git("symbolic-ref", "--short", "HEAD"); got != name {
		t.Fatalf("checked out %q", got)
	}
	if got := r.Git("rev-parse", "--abbrev-ref", "@{u}"); got != "origin/"+name {
		t.Fatalf("upstream: %q", got)
	}
	if r.GitIn(r.Origin, "rev-parse", "refs/heads/"+name) != r.Git("rev-parse", "HEAD") {
		t.Fatal("published tip differs from local HEAD")
	}
}

func TestStageQueueRecoversFromLockedIndex(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "untracked\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	drive(t, m, key("enter"))
	lock := filepath.Join(r.Dir, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, first := m.Update(key("s"))
	m.Update(key("down"))
	m.Update(key("s"))
	if first == nil || len(m.stageQ) != 2 {
		t.Fatalf("expected two pending stage jobs, got %d", len(m.stageQ))
	}
	pump(m, first())
	if _, ok := m.mod.(*errBox); !ok || len(m.stageQ) != 0 || m.busyOp != "" {
		t.Fatalf("after failure: dialog %T, queued %d, busy %q", m.mod, len(m.stageQ), m.busyOp)
	}
	for _, f := range m.wt.files {
		if f.Staged {
			t.Fatalf("screen still shows %q as staged", f.Path)
		}
	}
	if got := r.Git("diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("failed queue changed the index: %q", got)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	drive(t, m, key("esc"), key("a"), key("s"))
	if got := r.Git("diff", "--cached", "--name-only"); got != "f1.txt\nnew.txt" {
		t.Fatalf("retry staged %q", got)
	}
}

func TestSearchWrapsAcrossMatchingBranches(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m, key("/"), tea.PasteMsg{Content: "FEATURE/"})
	hits := m.searchHits()
	if len(hits) < 2 || m.sel != hits[0] {
		t.Fatalf("selection %q, matches %v", m.sel, hits)
	}
	out := drive(t, m, key("up"))
	if m.sel != hits[len(hits)-1] || !strings.Contains(out, "prev·next") {
		t.Fatalf("previous match from start selected %q", m.sel)
	}
	drive(t, m, key("down"), key("enter"))
	if m.sel != hits[0] || m.search != nil {
		t.Fatalf("wrapped selection %q, search %v", m.sel, m.search)
	}
}
