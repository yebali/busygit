package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

func TestPollTracksExternalTagChanges(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	first := r.Git("rev-parse", "HEAD")
	second := r.Commit("next")
	m := repoModel(t, r, r.Dir)
	m.bgFetchAt = m.now()
	drive(t, m, key("]"))
	const name = "v1.0"
	r.Git("tag", "-a", name, "-m", "release", first)
	out := drive(t, m, pollTick{})
	if tag := m.d.Snap.Tag(name); tag == nil || tag.Hash != first || !strings.Contains(out, name) {
		t.Fatalf("created annotated tag missing or points to wrong commit: %+v", tag)
	}
	r.Git("tag", "-f", name, second)
	drive(t, m, pollTick{})
	if tag := m.d.Snap.Tag(name); tag == nil || tag.Hash != second {
		t.Fatalf("moved tag: %+v", tag)
	}
	r.Git("tag", "-d", name)
	if out := drive(t, m, pollTick{}); m.d.Snap.Tag(name) != nil || strings.Contains(out, name) {
		t.Fatal("deleted tag is still visible")
	}
}

func TestFocusTriggersReload(t *testing.T) {
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	beforeIn, beforeOut := imeIn, imeOut
	t.Cleanup(func() { imeIn, imeOut = beforeIn, beforeOut })
	var events []string
	imeIn = func() { events = append(events, "ascii") }
	imeOut = func() { events = append(events, "restore") }
	drive(t, m, tea.BlurMsg{})
	other := r.Clone()
	h := r.CommitFileIn(other, "x.txt", "x\n", "남이 올린 커밋")
	r.GitIn(other, "push", "-q", "origin", "main")
	r.Git("fetch", "-q", "origin")
	if out := drive(t, m); strings.Contains(out, h[:7]) {
		t.Fatal("commit visible before focus")
	}
	out := drive(t, m, tea.FocusMsg{})
	if got := strings.Join(events, ","); got != "restore,ascii" {
		t.Errorf("IME hooks on blur and focus: %s", got)
	}
	if !strings.Contains(out, h[:7]) {
		t.Fatalf("fetched commit %s not shown after focus:\n%s", h[:7], out)
	}
}

func TestPollSkipsWhenUnchanged(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	m.bgFetchAt = m.now() // no background fetch in this test (TestAutoFetch covers it)
	gen := m.gen
	m.d.Log = append(m.d.Log, git.Commit{Hash: hx("sentinel"), Subject: "sentinel"}) // rereading history makes it disappear
	m.logChanged()
	drive(t, m, pollTick{})
	if m.gen != gen {
		t.Fatalf("reloaded without change: gen %d → %d", gen, m.gen)
	}
	// if only files changed, reread just the status and leave history as is
	r.Write(r.Dir, "new.txt", "n\n")
	drive(t, m, pollTick{})
	if m.gen != gen+1 || m.d.Snap.HereBranch().WT.Dirty != 1 {
		t.Fatalf("dirty change not picked up: gen %d dirty %d", m.gen, m.d.Snap.HereBranch().WT.Dirty)
	}
	if m.commit(hx("sentinel")) == nil {
		t.Fatal("log re-read for a dirty-only change")
	}
	// if a ref tip changes, history is reread too
	h := r.CommitFile("c.txt", "c\n", "c2")
	out := drive(t, m, pollTick{})
	if m.gen != gen+2 || !strings.Contains(out, h[:7]) {
		t.Fatalf("ref change not picked up: gen %d\n%s", m.gen, out)
	}
	// no check when not focused
	r.Write(r.Dir, "new2.txt", "n\n")
	drive(t, m, tea.BlurMsg{}, pollTick{})
	if m.gen != gen+2 {
		t.Fatal("polled while blurred")
	}
}
