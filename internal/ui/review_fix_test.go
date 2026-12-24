package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

func run(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

// TestQuitWaitsForRunningOp 에서는 C1 저장소 변경 중 q와 Ctrl+C는 작업 완료 후 종료하며 Ctrl+C를 다시 누르면 즉시 종료한다.
func TestQuitWaitsForRunningOp(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"q", "ctrl+c"} {
		m := fakeWith(fakeData(), 160, 50)
		m.focus, m.busyOp = FocusWD, "Rebasing" // 브랜치와 커밋 창의 Ctrl+C는 복사다.
		_, cmd := m.Update(key(k))
		if _, quit := run(cmd).(tea.QuitMsg); quit || m.stopped() {
			t.Fatalf("%s quit during op", k)
		}
		if m.t == nil || !strings.Contains(strings.Join(m.t.lines, " "), "Quitting when the current task finishes") {
			t.Fatalf("%s toast %+v", k, m.t)
		}
		_, cmd = m.Update(opDone{})
		if _, quit := run(cmd).(tea.QuitMsg); !quit {
			t.Fatalf("%s: did not quit after the op", k)
		}
	}
	// 작업이 끝나지 않아도 Ctrl+C를 두 번 누르면 즉시 종료한다.
	m := fakeWith(fakeData(), 160, 50)
	m.focus, m.busyOp = FocusWD, "Pushing"
	m.Update(key("ctrl+c"))
	_, cmd := m.Update(key("ctrl+c"))
	if _, quit := run(cmd).(tea.QuitMsg); !quit {
		t.Fatal("second ctrl+c should force quit")
	}
}

// TestMergeHereUsesOriginBase 에서는 I-2 현재 브랜치에서 m은 로컬 develop이 오래됐어도 최신 원격 루트와 비교한다.
func TestMergeHereUsesOriginBase(t *testing.T) {
	t.Parallel()
	r := featureRepo(t)
	r.Git("push", "-q", "origin", "develop")
	other := r.Clone()
	r.GitIn(other, "switch", "-q", "develop")
	r.CommitFileIn(other, "d.txt", "d\n", "d1")
	r.GitIn(other, "push", "-q", "origin", "develop")
	r.Git("fetch", "-q", "origin")
	m := repoModel(t, r, r.Dir)
	if why := m.Why("m", m.d.Snap.Get("feature/a")); why != "" {
		t.Fatalf("m blocked: %q", why)
	}
}

// TestRebaseOntoRootUsesOrigin 에서는 I-3 다른 루트로 리베이스할 때는 최신 원격 루트 위로 옮긴다.
func TestRebaseOntoRootUsesOrigin(t *testing.T) {
	t.Parallel()
	r := featureRepo(t)
	other := r.Clone()
	r.GitIn(other, "switch", "-q", "release")
	tip := r.CommitFileIn(other, "rel.txt", "r\n", "r1")
	r.GitIn(other, "push", "-q", "origin", "release")
	r.Git("fetch", "-q", "origin")
	m := repoModel(t, r, r.Dir)
	m.choose("release")
	drive(t, m, key("r"), key("enter"))
	if _, err := r.Try(r.Dir, "merge-base", "--is-ancestor", tip, "feature/a"); err != nil {
		t.Fatalf("feature/a not on origin/release: %s", r.Git("log", "--oneline", "-3", "feature/a"))
	}
}

// TestSetBaseNoCandidates 에서는 I-7 기준 후보가 없으면 빈 창을 열지 않고 사유를 알린다.
func TestSetBaseNoCandidates(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "-c", "solo")
	r.Git("branch", "-D", "main", "develop")
	m := repoModel(t, r, r.Dir)
	out := drive(t, m, key("B"), key("enter"))
	if !strings.Contains(out, "No branch to use as the base") {
		t.Fatalf("no-candidate tip:\n%s", out)
	}
	m.list("Empty list", nil, nil, 0, nil, "OK", func(*Model, int) tea.Cmd { t.Fatal("run on empty list"); return nil })
	drive(t, m, key("enter"))
}

// TestWheelScrollsFilesAndDiff 에서는 I-8 파일 목록과 변경 내용도 휠로 세 줄씩 스크롤한다.
func TestWheelScrollsFilesAndDiff(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	fakeChanges(m, true)
	m.readFiles = func(context.Context, chgSource) ([]git.FileChange, error) {
		var fs []git.FileChange
		for i := range 80 {
			fs = append(fs, git.FileChange{Path: fmt.Sprintf("f%02d.txt", i), Status: 'M', Add: 1})
		}
		return fs, nil
	}
	hereDirty(m)
	m.choose("feature/cart")
	drive(t, m, key("down"), key("up"))
	wheel := func(x, y int) {
		drive(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	}
	wheel(m.p.Files.X+2, m.p.Files.Y+2)
	if m.wt.top != 3 {
		t.Fatalf("files top %d", m.wt.top)
	}
	d := m.p.DiffB
	wheel(d.X+2, d.Y+2) // 변경 내용 창의 파일 트리
	if m.pick.top != 3 || m.dTop != 0 {
		t.Fatalf("diff tree top %d, diff top %d", m.pick.top, m.dTop)
	}
	wheel(d.X+d.W-4, d.Y+2)
	if m.dTop != 3 {
		t.Fatalf("diff dTop %d", m.dTop)
	}
}

// TestCheckoutFromDetachedHead 에서는 I-10 HEAD가 분리된 상태에서도 공백으로 브랜치에 돌아간다.
func TestCheckoutFromDetachedHead(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Git("switch", "-q", "--detach", "main")
	m := repoModel(t, r, r.Dir)
	m.choose("develop")
	drive(t, m, key("space"))
	if got := r.Git("symbolic-ref", "--short", "HEAD"); got != "develop" {
		t.Fatalf("HEAD %s", got)
	}
	r.Git("switch", "-q", "--detach", "main")
	r.Write(r.Dir, "c1.txt", "dirty\n")
	drive(t, m, tea.FocusMsg{})
	m.choose("develop")
	if out := drive(t, m, key("space")); !strings.Contains(out, "1 uncommitted file") {
		t.Fatalf("dirty detached not blocked:\n%s", out)
	}
}

// TestStaleReloadDropped 에서는 I-11 늦은 응답은 최신 결과를 덮지 않으며 후속 작업은 실행한다.
func TestStaleReloadDropped(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	m := repoModel(t, r, r.Dir)
	older := m.reload()
	oldMsg := older()
	r.Git("branch", "feature/new")
	drive(t, m, m.reload()())
	if m.d.Snap.Get("feature/new") == nil {
		t.Fatal("newer load not applied")
	}
	ran := false
	msg := oldMsg.(dataMsg)
	msg.then = func(*Model) tea.Cmd { ran = true; return nil }
	drive(t, m, msg)
	if m.d.Snap.Get("feature/new") == nil || !ran {
		t.Fatalf("stale load applied=%v then ran=%v", m.d.Snap.Get("feature/new") == nil, ran)
	}
}

// TestRootWithoutOriginShowsNoRemote 에서는 M5 원격이 없는 루트는 ∅로 표시한다.
func TestRootWithoutOriginShowsNoRemote(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("main").Origin = ""
	d.Ori["main"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	for _, l := range m.renderTree(m.p.Tree) {
		if l = ansi.Strip(l); strings.Contains(l, " main ") {
			if strings.Contains(l, "= origin") || !strings.Contains(l, " main ∅") {
				t.Fatalf("root row: %q", l)
			}
			return
		}
	}
	t.Fatal("main row not found")
}

// TestErrorDialogBlocksKeys 에서는 오류 창은 Enter, Esc 또는 버튼으로 닫기 전까지 뒤의 입력을 막고 닫으면 이전 대화상자를 복원한다.
func TestErrorDialogBlocksKeys(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("feature/old-report")
	isErr := func() bool { _, ok := m.mod.(*errBox); return ok }
	m.toast(ToastErr, "fatal: 네트워크 오류")
	out := drive(t, m, key("space"), key("d"), tea.MouseClickMsg{X: 5, Y: 5, Button: tea.MouseLeft})
	if !isErr() || m.busyOp != "" || m.focus != FocusTree || !strings.Contains(out, "enter Close") {
		t.Fatalf("keys reached the screen behind the error: busy=%q mod=%T\n%s", m.busyOp, m.mod, out)
	}
	if drive(t, m, key("esc")); m.mod != nil {
		t.Fatal("esc should close the error")
	}
	drive(t, m, key("d"))
	if m.mod == nil {
		t.Fatal("next key should work")
	}
	under := m.mod
	m.toast(ToastErr, "fatal: 네트워크 오류")
	if drive(t, m, key("enter")); m.mod != under {
		t.Fatalf("enter should close the error and give the dialog under it back: %T", m.mod)
	}
	m.closeModal()
	m.toast(ToastErr, "fatal: 네트워크 오류")
	for y, l := range strings.Split(drive(t, m), "\n") {
		if strings.Contains(l, "enter Close") {
			drive(t, m, tea.MouseClickMsg{X: at(t, l, "enter Close"), Y: y, Button: tea.MouseLeft})
		}
	}
	if m.mod != nil {
		t.Fatal("the Close button should close the error")
	}
}

// TestQuitCancelsCommands 는 이미 예약한 명령도 종료 신호를 받는지 확인한다.
func TestQuitCancelsCommands(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	cmd := m.command(func(ctx context.Context) tea.Msg { return ctx.Err() })
	if result := cmd(); result != nil {
		t.Fatalf("command canceled early: %v", result)
	}
	m.quit(false)
	err, ok := cmd().(error)
	if !ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation after quit, got %v", err)
	}
}
