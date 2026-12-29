package ui

import (
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/gittest"
)

// divergedMain 은 로컬 main에 mine, 원격에 theirs 커밋을 두고 원격을 가져온 저장소다.
func divergedMain(t *testing.T) (r *gittest.Repo, mine, theirs string) {
	r = mainDevelopRepo(t)
	mine = r.CommitFile("mine.txt", "mine\n", "mine")
	c := r.Clone()
	theirs = r.CommitFileIn(c, "theirs.txt", "theirs\n", "theirs")
	r.GitIn(c, "push", "-q", "origin", "main")
	r.Git("fetch", "-q", "origin")
	return r, mine, theirs
}

func wantAll(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(out, s) {
			t.Fatalf("missing %q:\n%s", s, out)
		}
	}
}

// TestPullDivergedReset 에서는 갈라진 브랜치에서 p는 방식을 묻는다. 초기화하면 로컬 커밋이 사라지고 이전 끝 커밋을 알려 준다.
func TestPullDivergedReset(t *testing.T) {
	t.Parallel()
	r, mine, theirs := divergedMain(t)
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	out := drive(t, m, key("p"))
	wantAll(t, out, "Pull · how?", "✓ main", "↑1", "not on origin", "origin/main", "↓1", "to pull",
		"Rebase", "Merge", "Reset to origin", "git fetch && git rebase origin/main")
	if strings.Contains(out, "Rebased it yourself?") {
		t.Fatal("the force-push hint is for non-root branches")
	}
	out = drive(t, m, key("down"), key("down"))
	wantAll(t, out, "git fetch && git reset --keep origin/main", "! Drops "+short(mine)+" mine", "The old tip "+short(mine)+" stays in the reflog")
	out = drive(t, m, key("enter"))
	if got := r.Git("rev-parse", "main"); got != theirs {
		t.Fatalf("main at %s, want origin's %s", got, theirs)
	}
	wantAll(t, out, "Reset main to origin/main · was at "+short(mine))
}

func TestPullDivergedRebase(t *testing.T) {
	t.Parallel()
	r, _, theirs := divergedMain(t)
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	out := drive(t, m, key("p"), key("enter"))
	if p := r.Git("rev-parse", "HEAD~1"); p != theirs || r.Git("log", "-1", "--format=%s") != "mine" {
		t.Fatalf("mine not replayed on top of theirs: parent %s", p)
	}
	wantAll(t, out, "Rebased main onto origin/main")
}

func TestPullDivergedMerge(t *testing.T) {
	t.Parallel()
	r, mine, theirs := divergedMain(t)
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	out := drive(t, m, key("p"), key("down"), key("enter"))
	if ps := strings.Fields(r.Git("rev-list", "--parents", "-n1", "HEAD")); len(ps) != 3 || ps[1] != mine || ps[2] != theirs {
		t.Fatalf("no merge of origin/main: %v", ps)
	}
	wantAll(t, out, "Merged origin/main into main")
}

// TestPullRootAheadOffersReset 에서는 앞서기만 한 루트에서는 초기화만 가능해도 비활성 리베이스에서 시작하므로 p와 Enter로 커밋이 사라지지 않는다.
func TestPullRootAheadOffersReset(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	mine := r.Commit("slip")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	out := drive(t, m, key("p"))
	wantAll(t, out, "Pull · how?", "nothing new", "Nothing to pull · push with P, or pick Reset to origin")
	drive(t, m, key("enter"))
	if r.Git("rev-parse", "main") != mine || m.mod == nil {
		t.Fatal("p enter acted on a root that is only ahead")
	}
	drive(t, m, key("down"), key("down"), key("enter"))
	if got, want := r.Git("rev-parse", "main"), r.Git("rev-parse", "origin/main"); got != want {
		t.Fatalf("main at %s, want origin's %s", got, want)
	}
}

// TestPullAheadAsksOnlyWithNewCommits 에서는 앞서기만 한 브랜치에서 p가 먼저 가져온다.
// 원격에 새 커밋이 없으면 묻지 않고 푸시를 안내하고, 있으면 방식을 묻는다.
func TestPullAheadAsksOnlyWithNewCommits(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "-c", "feature/x")
	r.Git("push", "-q", "-u", "origin", "feature/x")
	mine := r.Commit("mine")
	m := repoModel(t, r, r.Dir)
	m.choose("feature/x")
	if out := drive(t, m, key("p")); !strings.Contains(out, "Nothing to pull · push with P") || m.mod != nil || r.Git("rev-parse", "feature/x") != mine {
		t.Fatalf("p on a non-root that is only ahead:\n%s", out)
	}
	c := r.Clone()
	r.GitIn(c, "switch", "-q", "feature/x")
	r.CommitIn(c, "theirs")
	r.GitIn(c, "push", "-q", "origin", "feature/x")
	wantAll(t, drive(t, m, key("p")), "Pull · how?", "↓1", "to pull", "Rebase", "Merge")
}

// TestPullDivergedNeedsWorktree 에서는 리베이스와 병합에는 깨끗한 작업 트리가 필요하지만 초기화는 작업 트리 없이도 update-ref로 실행한다.
func TestPullDivergedNeedsWorktree(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("feature/old-report").Origin = hx("o3")
	d.Ori["feature/old-report"] = git.OriRel{Kind: git.OriDiv, Ahead: 1, Behind: 1}
	d.Snap.Get("feature/cart").Origin = hx("c2")
	d.Ori["feature/cart"] = git.OriRel{Kind: git.OriDiv, Ahead: 1, Behind: 1}
	m := fakeWith(d, 160, 50)

	// p는 먼저 가져오므로 창 내용은 openPull로 직접 확인한다.
	m.choose("feature/old-report")
	m.openPull(d.Snap.Get("feature/old-report"))
	out := drive(t, m)
	wantAll(t, out, "Not checked out · check it out with space first", "Rebased it yourself? Push with P instead")
	out = drive(t, m, key("down"), key("down"))
	wantAll(t, out, "git update-ref refs/heads/feature/old-report origin/feature/old-report", "! Drops "+short(hx("o4"))+" 리포트 차트")
	if strings.Contains(out, "Uncommitted changes are kept") {
		t.Fatal("no worktree, so nothing uncommitted to keep")
	}
	drive(t, m, key("esc"))

	m.choose("feature/cart")
	m.openPull(d.Snap.Get("feature/cart"))
	out = drive(t, m)
	wantAll(t, out, "3 uncommitted files · commit first")
	drive(t, m, key("esc"))
}
