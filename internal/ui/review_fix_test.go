package ui

import (
	"context"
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

// C1: during an operation that changes the repository, q and ctrl+c do not kill git and quit after it finishes. Pressing ctrl+c once more quits immediately.
func TestQuitWaitsForRunningOp(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"q", "ctrl+c"} {
		m := fakeWith(fakeData(), 160, 50)
		m.busyOp = "Rebasing"
		_, cmd := m.Update(key(k))
		if _, quit := run(cmd).(tea.QuitMsg); quit || m.ctx.Err() != nil {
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
	// if the operation never finishes, ctrl+c twice quits immediately
	m := fakeWith(fakeData(), 160, 50)
	m.busyOp = "Pushing"
	m.Update(key("ctrl+c"))
	_, cmd := m.Update(key("ctrl+c"))
	if _, quit := run(cmd).(tea.QuitMsg); !quit {
		t.Fatal("second ctrl+c should force quit")
	}
}

// I-2: on the current branch, m compares against the latest origin/<root> (it is not blocked even if local develop is stale).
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

// I-3: rebasing onto a different root moves onto the latest origin/<root>.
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

// I-7: with no base candidates, the dialog is not opened and the reason is shown (no crash on enter in an empty list).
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

// I-8: the mouse wheel scrolls the file list and the diff by 3 lines too.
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
	wheel(d.X+2, d.Y+2) // the Diff pane's file tree
	if m.pick.top != 3 || m.dTop != 0 {
		t.Fatalf("diff tree top %d, diff top %d", m.pick.top, m.dTop)
	}
	wheel(d.X+d.W-4, d.Y+2)
	if m.dTop != 3 {
		t.Fatalf("diff dTop %d", m.dTop)
	}
}

// I-10: space can return to a branch even from a detached HEAD.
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

// I-11: a stale read that arrives late does not overwrite a newer read (its then follow-up still runs).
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

// M5: a root without origin shows 'no remote', not '= origin'.
func TestRootWithoutOriginShowsNoRemote(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Get("main").Origin = ""
	d.Ori["main"] = git.OriRel{Kind: git.OriNone}
	m := fakeWith(d, 160, 50)
	drive(t, m)
	for _, l := range m.renderTree(m.p.Tree) {
		if l = ansi.Strip(l); strings.Contains(l, " main ") {
			if strings.Contains(l, "= origin") || !strings.Contains(l, "no remote") {
				t.Fatalf("root row: %q", l)
			}
			return
		}
	}
	t.Fatal("main row not found")
}

// An error is a dialog: until enter, esc or its button closes it, other keys and clicks reach nothing behind it (a space does
// not check out). Over an open dialog, it gives that dialog back when closed.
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
