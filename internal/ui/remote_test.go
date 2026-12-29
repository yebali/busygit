package ui

import (
	"maps"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/gittest"
	"github.com/yebali/busygit/internal/state"
)

// realModel 은 main과 develop을 원격에 푸시한 테스트 저장소에서 모델을 만든다.
func realModel(t *testing.T) (*Model, *gittest.Repo) {
	t.Helper()
	r := gittest.New(t)
	r.Commit("c1")
	r.Git("branch", "develop")
	r.Git("push", "-q", "origin", "main", "develop")
	m, err := New(r.Dir, "")
	if err != nil {
		t.Fatal(err)
	}
	drive(t, m, tea.WindowSizeMsg{Width: 160, Height: 50})
	return m, r
}

func TestFetchOK(t *testing.T) {
	t.Parallel()
	m, r := realModel(t)
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")
	out := drive(t, m, key("f"))
	if !strings.Contains(out, "Fetched from origin") || !strings.Contains(out, "1 new commit") {
		t.Fatalf("toast missing:\n%s", out)
	}
	if o := m.d.Ori["develop"]; o.Kind != git.OriIn {
		t.Fatalf("develop ori %+v", o)
	}
}

func TestPushDivergedAsksConfirm(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/cart").Origin = hx("c2")
	d.Ori["feature/cart"] = git.OriRel{Kind: git.OriDiv, Ahead: 1, Behind: 1}
	m := fakeWith(d, 160, 50)
	m.choose("feature/cart")
	out := drive(t, m, key("P"))
	if !strings.Contains(out, "Diverged from the remote") || !strings.Contains(out, "Push with --force-with-lease?") || !strings.Contains(out, "enter Push") {
		t.Fatalf("confirm missing:\n%s", out)
	}
	out = drive(t, m, key("esc"))
	if m.mod != nil || m.busyOp != "" || strings.Contains(out, "Diverged from the remote") {
		t.Fatal("esc should close without pushing")
	}
}

func TestBusyBlocksSecondOp(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.busyOp = "Fetching"
	if out := drive(t, m, key("f")); !strings.Contains(out, "Already working on it") {
		t.Fatal("second op should be blocked")
	}
}

// TestRememberAccount 에서는 성공한 gh 계정은 다음 실행에도 원격별로 유지하고 기본 인증이 다시 성공하면 지운다.
func TestRememberAccount(t *testing.T) {
	t.Parallel()
	m, _ := stateModel(t)
	const o = "https://github.com/o/r.git"
	saved := func() map[string]string { return state.LoadMap(accountsPath(m.statePath)) }
	m.rememberAccount(o, "me")
	m.rememberAccount("", "me") // HTTPS가 아니므로 저장할 키가 없다.
	if want := map[string]string{o: "me"}; !maps.Equal(m.accounts, want) || !maps.Equal(saved(), want) {
		t.Fatalf("remembered %v, saved %v", m.accounts, saved())
	}
	m.rememberAccount(o, "")
	if len(m.accounts) != 0 || len(saved()) != 0 {
		t.Fatalf("forgot %v, saved %v", m.accounts, saved())
	}
}

// TestAutoFetch 에서는 초점이 있는 탭은 fetchEvery가 지나면 조용히 가져오고 폴링으로 변경을 갱신한다. 실패는 마지막 가져오기 옆에만 표시하고 같은 간격을 두고 재시도한다.
func TestAutoFetch(t *testing.T) {
	t.Parallel()
	m, r := realModel(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "develop")
	r.CommitIn(c, "from clone")
	r.GitIn(c, "push", "-q", "origin", "develop")

	out := drive(t, m, pollTick{}) // 가져온 적이 없으므로 즉시 실행한다.
	if o := m.d.Ori["develop"]; o.Kind != git.OriIn || m.bgFetch || m.fetchFailed || strings.Contains(out, "Fetched") {
		t.Fatalf("after auto fetch: develop %+v, running %v, failed %v\n%s", o, m.bgFetch, m.fetchFailed, out)
	}
	started := m.bgFetchAt
	now = now.Add(fetchEvery - time.Second)
	if drive(t, m, pollTick{}); m.bgFetchAt != started {
		t.Fatal("fetched again before fetchEvery")
	}

	r.Git("remote", "set-url", "origin", r.Root+"/nope.git")
	now = now.Add(fetchEvery)
	out = drive(t, m, pollTick{})
	if !m.fetchFailed || !strings.Contains(out, "fetch failed") || strings.Contains(out, "Error") {
		t.Fatalf("failure: failed %v\n%s", m.fetchFailed, out)
	}
	failedAt := m.bgFetchAt
	now = now.Add(time.Minute)
	if drive(t, m, pollTick{}); m.bgFetchAt != failedAt {
		t.Fatal("retried a failed fetch before fetchEvery")
	}
}

// TestBackgroundFetchHoldsRemoteOps 에서는 자동 가져오기 중에는 원격 명령이 같은 참조를 놓고 경쟁하지 않도록 기다린다.
func TestBackgroundFetchHoldsRemoteOps(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.bgFetch = true
	if out := drive(t, m, key("f")); !strings.Contains(out, "Already fetching") || m.busyOp != "" {
		t.Fatalf("f during a background fetch:\n%s", out)
	}
	m.remoteOp("main", "Pushing main", "Pushed main", nil, nil)
	if out := drive(t, m); !strings.Contains(out, "Fetching in the background") || m.busyOp != "" {
		t.Fatalf("remote op during a background fetch:\n%s", out)
	}
}

// TestPullFetchesWhenLooksInSync 에서는 마지막으로 가져온 상태로는 원격과 같아 보여도 p가 먼저 가져와 새 커밋을 받는다.
// 체크아웃하지 않은 브랜치도 같고, 받을 것이 없으면 그렇게 알린다.
func TestPullFetchesWhenLooksInSync(t *testing.T) {
	t.Parallel()
	m, r := realModel(t)
	c := r.Clone()
	newMain := r.CommitIn(c, "main not fetched yet")
	r.GitIn(c, "switch", "-q", "develop")
	newDevelop := r.CommitIn(c, "develop not fetched yet")
	r.GitIn(c, "push", "-q", "origin", "main", "develop")
	for name, want := range map[string]string{"main": newMain, "develop": newDevelop} {
		m.choose(name)
		if out := drive(t, m, key("p")); !strings.Contains(out, "Pulled") {
			t.Fatalf("%s: no pull:\n%s", name, out)
		}
		if got := r.Git("rev-parse", name); got != want {
			t.Fatalf("%s at %s, want %s", name, got, want)
		}
	}
	if out := drive(t, m, key("p")); !strings.Contains(out, "Already up to date") {
		t.Fatalf("p with nothing new:\n%s", out)
	}
}

// TestAutoFetchWaitsAfterRecentFetch 에서는 f나 외부 도구로 가져온 시각도 반영해 fetchEvery가 지나기 전에는 자동으로 가져오지 않는다.
func TestAutoFetchWaitsAfterRecentFetch(t *testing.T) {
	t.Parallel()
	m, r := realModel(t)
	r.Git("fetch", "-q", "origin")
	drive(t, m, tea.FocusMsg{}) // 다시 읽으면 방금 가져온 것으로 표시
	if drive(t, m, pollTick{}); !m.bgFetchAt.IsZero() {
		t.Fatal("fetched right after a fetch")
	}
}
