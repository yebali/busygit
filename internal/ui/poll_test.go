package ui

import (
	"strings"
	"testing"
	"time"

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

//nolint:paralleltest // 패키지 전역 imeIn과 imeOut을 교체한다.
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
	m.bgFetchAt = m.now() // 자동 가져오기는 TestAutoFetch에서 따로 검증한다.
	gen := m.gen
	m.d.Log = append(m.d.Log, git.Commit{Hash: hx("sentinel"), Subject: "sentinel"}) // 이력을 다시 읽으면 사라진다.
	m.logChanged()
	drive(t, m, pollTick{})
	if m.gen != gen {
		t.Fatalf("reloaded without change: gen %d → %d", gen, m.gen)
	}
	// 파일만 바뀌면 상태만 갱신하고 이력은 유지한다.
	r.Write(r.Dir, "new.txt", "n\n")
	drive(t, m, pollTick{})
	if m.gen != gen+1 || m.d.Snap.HereBranch().WT.Dirty != 1 {
		t.Fatalf("dirty change not picked up: gen %d dirty %d", m.gen, m.d.Snap.HereBranch().WT.Dirty)
	}
	if m.commit(hx("sentinel")) == nil {
		t.Fatal("log re-read for a dirty-only change")
	}
	// 참조가 바뀌면 이력도 갱신한다.
	h := r.CommitFile("c.txt", "c\n", "c2")
	out := drive(t, m, pollTick{})
	if m.gen != gen+2 || !strings.Contains(out, h[:7]) {
		t.Fatalf("ref change not picked up: gen %d\n%s", m.gen, out)
	}
}

func TestPollWhileBlurredOnlyChecksLocalChanges(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	m.focused = false
	m.d.Snap.FetchedAt = time.Time{}
	r.Write(r.Dir, "new.txt", "n\n")
	drive(t, m, pollTick{})
	if m.d.Snap.HereBranch().WT.Dirty != 1 || !m.bgFetchAt.IsZero() {
		t.Fatalf("blurred poll: dirty %d, last fetch %v", m.d.Snap.HereBranch().WT.Dirty, m.bgFetchAt)
	}
}

func TestPollRefreshesRepeatedEdits(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "firstEdit\n")
	m := repoModel(t, r, r.Dir)
	if out := drive(t, m, key("3")); !strings.Contains(out, "firstEdit") {
		t.Fatal("initial diff missing")
	}
	snap := m.d.Snap
	m.bgFetchAt = m.now()
	r.Write(r.Dir, "f1.txt", "secondEdit\n")
	out := drive(t, m, pollTick{})
	if m.d.Snap != snap || !strings.Contains(out, "secondEdit") || strings.Contains(out, "firstEdit") {
		t.Fatalf("expected the new diff without reloading the snapshot (reloaded %v)", snap != m.d.Snap)
	}
}

func TestChangeDuringCheckIsRetriedAfterBusyOperation(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	_, cmd := m.Update(repoChanged{})
	first := cmd()
	r.Git("branch", "feature/second")
	m.busyOp = "checkout"
	drive(t, m, repoChanged{}, first, repoChanged{})
	if !m.recheck || m.checking || m.d.Snap.Get("feature/second") != nil {
		t.Fatal("should wait for the busy operation to finish")
	}
	m.busyOp = ""
	drive(t, m)
	if m.recheck || m.checking || m.d.Snap.Get("feature/second") == nil {
		t.Fatal("pending change was lost")
	}
}
