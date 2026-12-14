package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/gittest"
	"github.com/yebali/busygit/internal/state"
)

// twoRepos puts an other repo and a plain non-repo folder next to the work repo.
func twoRepos(t *testing.T) (*gittest.Repo, string, *Model) {
	r := gittest.New(t)
	r.Commit("a")
	other := filepath.Join(r.Root, "other")
	r.GitIn(r.Root, "init", "-q", "-b", "main", other)
	r.CommitIn(other, "b")
	if err := os.Mkdir(filepath.Join(r.Root, "plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := New(r.Dir, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.w, m.h = 160, 50
	return r, other, m
}

func TestTabsOpenSwitchClose(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	out := drive(t, m, key("t"))
	if _, ok := m.mod.(*picker); !ok {
		t.Fatalf("t did not open the picker: %T", m.mod)
	}
	for _, s := range []string{"Open in a new tab", "Recent", "Same folder", "other", " open "} {
		if !strings.Contains(out, s) {
			t.Errorf("picker missing %q", s)
		}
	}
	out = drive(t, m, append(keys("oth"), key("enter"))...)
	if len(m.tabs) != 2 || m.d.Snap.Dir != other || m.mod != nil {
		t.Fatalf("tabs %d dir %s mod %T", len(m.tabs), m.d.Snap.Dir, m.mod)
	}
	first := strings.Split(out, "\n")[0]
	if !strings.Contains(first, "work ✓main") || !strings.Contains(first, "other ✓main") || !strings.Contains(out, "Opened other in a new tab") {
		t.Fatalf("tab bar/toast:\n%s", out)
	}
	if got := state.LoadDirs(recentPath(m.statePath)); !slices.Equal(got, []string{other, r.Dir}) {
		t.Fatalf("recent %v", got)
	}
	drive(t, m, key("{"))
	if m.d.Snap.Dir != r.Dir {
		t.Fatalf("[ → %s", m.d.Snap.Dir)
	}
	drive(t, m, key("}"), key("}")) // wraps around to the first tab from the last
	if m.d.Snap.Dir != r.Dir {
		t.Fatalf("] ] → %s", m.d.Snap.Dir)
	}
	// picking an already-open project moves to its tab
	out = drive(t, m, append(append([]tea.Msg{key("t")}, keys("oth")...), key("enter"))...)
	if len(m.tabs) != 2 || m.d.Snap.Dir != other || !strings.Contains(out, "Already open, so switched to the other tab") {
		t.Fatalf("reopen: tabs %d dir %s", len(m.tabs), m.d.Snap.Dir)
	}
	out = drive(t, m, key("x"))
	if len(m.tabs) != 1 || m.d.Snap.Dir != r.Dir || !strings.Contains(out, "Closed the other tab") {
		t.Fatalf("close: tabs %d dir %s", len(m.tabs), m.d.Snap.Dir)
	}
	if out = drive(t, m, key("x")); len(m.tabs) != 1 || !strings.Contains(out, "Didn't close the only tab") {
		t.Fatal("last tab closed")
	}
	if out = drive(t, m, key("esc"), key("}")); !strings.Contains(out, "There's only one tab") {
		t.Fatal("] with one tab should explain")
	}
}

// A reload for a background tab goes into that tab and does not overwrite the current tab.
func TestBackgroundLoadGoesToItsTab(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	drive(t, m, append(append([]tea.Msg{key("t")}, keys("oth")...), key("enter"))...)
	drive(t, m, key("{"))
	work := m.tabState
	r.Commit("c")
	load := m.reload()
	drive(t, m, key("}"))
	drive(t, m, load())
	if m.d.Snap.Dir != other || work.d.Log[0].Subject != "c" || m.d.Log[0].Subject == "c" {
		t.Fatalf("dir %s work head %q", m.d.Snap.Dir, work.d.Log[0].Subject)
	}
}

func TestPickerPathMode(t *testing.T) {
	t.Parallel()
	r, _, m := twoRepos(t)
	wt := filepath.Join(r.Root, "work-feat")
	r.Git("worktree", "add", "-q", "-b", "feat", wt)
	out := drive(t, m, key("t"), tea.PasteMsg{Content: r.Root + "/"})
	for _, s := range []string{"other", "plain", " folder ", "worktree ✓feat", "open (or go into a folder)"} {
		if !strings.Contains(out, s) {
			t.Errorf("path rows missing %q", s)
		}
	}
	drive(t, m, tea.PasteMsg{Content: "pl"}, key("enter")) // a non-repo folder is entered
	pk := m.mod.(*picker)
	if pk.q != filepath.ToSlash(home(filepath.Join(r.Root, "plain")))+"/" || len(m.tabs) != 1 {
		t.Fatalf("q %q tabs %d", pk.q, len(m.tabs))
	}
	if out = drive(t, m); !strings.Contains(out, "No folders in here") {
		t.Fatal("empty folder should say so")
	}
	drive(t, m, key("esc"))
	if pk.q != "" || m.mod == nil {
		t.Fatal("esc should clear the query first")
	}
	drive(t, m, key("tab")) // while searching by name, tab switches to a path search next to the current folder
	if pk.q != filepath.ToSlash(home(r.Root))+"/" {
		t.Fatalf("tab q %q", pk.q)
	}
}

func TestPickerPrefersNameStart(t *testing.T) {
	t.Parallel()
	r, _, m := twoRepos(t)
	r.GitIn(r.Root, "init", "-q", "-b", "main", filepath.Join(r.Root, "a-other-x"))
	m.remember(filepath.Join(r.Root, "a-other-x")) // even when the recent group is ahead, the group with a line whose name starts with the typed text comes first
	drive(t, m, key("t"), tea.PasteMsg{Content: "oth"})
	rows := m.mod.(*picker).rows()
	if len(rows) != 2 || filepath.Base(rows[0].path) != "other" || rows[0].sec == "Recent" {
		t.Fatalf("rows %+v", rows)
	}
	if out := drive(t, m); strings.Count(out, "Recent") != 1 {
		t.Fatalf("section header repeated:\n%s", out)
	}
}

func TestPickerMissingFolder(t *testing.T) {
	t.Parallel()
	_, _, m := twoRepos(t)
	gone := filepath.Join(t.TempDir(), "moved-away")
	m.recent = []string{gone}
	out := drive(t, m, key("t"))
	if !strings.Contains(out, " gone ") {
		t.Fatalf("missing tag:\n%s", out)
	}
	out = drive(t, m, key("enter"))
	if !strings.Contains(out, "moved-away doesn't exist") || slices.Contains(m.recent, gone) || len(m.tabs) != 1 {
		t.Fatalf("recent %v\n%s", m.recent, out)
	}
}

func TestWorkFolderFocus(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("bugfix/stock-count") // top of the list
	out := drive(t, m, key("up"))
	if m.focus != FocusWD || !strings.Contains(out, "● 1 Folder") || !strings.Contains(out, "/Users/me/code/shop-api") {
		t.Fatalf("focus %v\n%s", m.focus, out)
	}
	drive(t, m, key("down"))
	if m.focus != FocusTree || m.sel != "bugfix/stock-count" {
		t.Fatalf("down: focus %v sel %s", m.focus, m.sel)
	}
	if drive(t, m, key("up"), key("esc")); m.focus != FocusTree {
		t.Fatalf("esc: focus %v", m.focus)
	}
	if drive(t, m, key("up"), key("enter")); !isPicker(m) {
		t.Fatal("enter should open the picker")
	}
	drive(t, m, key("esc"))
	drive(t, m, key("up"), key("space")) // space in the Folder pane opens rather than checks out
	if _, ok := m.mod.(*picker); !ok || m.busyOp != "" {
		t.Fatalf("space: %T busy %q", m.mod, m.busyOp)
	}
	drive(t, m, key("esc"))
	drive(t, m, tea.MouseClickMsg{X: 5, Y: m.p.WD.Y + 1, Button: tea.MouseLeft})
	if _, ok := m.mod.(*picker); !ok {
		t.Fatal("click on work folder should open the picker")
	}
	// in a short window the Folder pane is dropped and focus returns to the list
	drive(t, m, key("esc"), tea.WindowSizeMsg{Width: 160, Height: 14})
	if m.p.WD.H != 0 || m.focus != FocusTree {
		t.Fatalf("short: WD %+v focus %v", m.p.WD, m.focus)
	}
}

func TestTabKeysWaitForRunningOp(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.busyOp = "Fetching"
	out := drive(t, m, key("t"))
	if m.mod != nil || !strings.Contains(out, "Can't switch tabs now · Fetching") {
		t.Fatalf("t while busy:\n%s", out)
	}
}

// Pressed in Korean input mode, it is still read as a command key; where text is typed, the jamo is kept as is.
func TestKoreanInputKeys(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		msg  tea.KeyPressMsg
		want string
	}{
		{tea.KeyPressMsg{Code: 'ㅅ', Text: "ㅅ"}, "t"},
		{tea.KeyPressMsg{Code: 'ㅆ', Text: "ㅆ"}, "T"},
		{tea.KeyPressMsg{Code: 'ㅂ', Text: "ㅂ", BaseCode: 'q'}, "q"},
		{tea.KeyPressMsg{Code: 'ㅂ', Text: "ㅂ", BaseCode: 'q', Mod: tea.ModShift}, "Q"},
		{tea.KeyPressMsg{Code: 'a', Text: "a"}, "a"},
		{tea.KeyPressMsg{Code: '가', Text: "가"}, "가"},
	} {
		if got := latinKey(c.msg, c.msg.String()); got != c.want {
			t.Errorf("%q → %q want %q", c.msg.Text, got, c.want)
		}
	}
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m, key("ㅅ"))
	pk, ok := m.mod.(*picker)
	if !ok {
		t.Fatalf("ㅅ did not open the picker: %T", m.mod)
	}
	drive(t, m, key("ㅅ"))
	if pk.q != "ㅅ" {
		t.Fatalf("picker query %q", pk.q)
	}
	drive(t, m, key("esc"), key("esc"), key("/"), key("ㄱ"))
	if m.search == nil || m.search.q != "ㄱ" {
		t.Fatal("search should keep jamo")
	}
}

func TestTabBarShrinks(t *testing.T) {
	t.Parallel()
	if got := []string{shortName("storefront-backend"), shortName("storefront-middleware"), shortName("busygit")}; !slices.Equal(got, []string{"…backend", "…middleware", "busygit"}) {
		t.Fatalf("shortName %v", got)
	}
	m := fakeWith(fakeData(), 100, 30)
	for i := range 8 {
		d := fakeData()
		d.Snap.Dir = fmt.Sprintf("/x/storefront-service-%d", i)
		m.tabs = append(m.tabs, &tabState{dir: d.Snap.Dir, d: d})
	}
	bar := func(i int) string {
		m.switchTo(i)
		first := m.renderScreen()[0]
		if ansi.StringWidth(first) != 100 {
			t.Fatalf("width %d", ansi.StringWidth(first))
		}
		return ansi.Strip(first)
	}
	// if it does not all fit, shorten names and keep only the area around the current tab, hidden count as ‹N N›
	if b := bar(5); !strings.Contains(b, "‹4 ") || !strings.Contains(b, "…service-4 ×") || !strings.Contains(b, "+ New tab") {
		t.Fatalf("tab bar %q", b)
	}
	if b := bar(0); strings.Contains(b, "‹") || !strings.Contains(b, "›") || !strings.Contains(b, "shop-api ×") {
		t.Fatalf("tab bar %q", b)
	}
}

// when the tab line is short, drop the fetch indicator before the branch name.
func TestTabBarDropsFetchFirst(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 200, 30)
	for i := range 3 {
		d := fakeData()
		d.Snap.Dir = fmt.Sprintf("/x/storefront-service-%d", i)
		m.tabs = append(m.tabs, &tabState{dir: d.Snap.Dir, d: d})
	}
	seen := false
	for w := 110; w <= 200; w++ {
		m.w = w
		b := ansi.Strip(m.renderTabs(w))
		if strings.Contains(b, "last fetch") && !strings.Contains(b, "✓") {
			t.Fatalf("w=%d fetch kept over branches: %q", w, b)
		}
		seen = seen || strings.Contains(b, "last fetch")
	}
	if !seen {
		t.Fatal("fetch status never shown")
	}
}

// openOther opens other in a new tab from the work tab (the current tab becomes other).
func openOther(t *testing.T, m *Model) {
	t.Helper()
	drive(t, m, append(append([]tea.Msg{key("t")}, keys("oth")...), key("enter"))...)
	if len(m.tabs) != 2 {
		t.Fatalf("tabs %d", len(m.tabs))
	}
}

// A closed tab stops reading history, and a late read arriving for it does not overwrite the current tab and is closed.
func TestCloseTabStopsItsReads(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	openOther(t, m)
	lr, err := git.StartLog(context.Background(), git.Runner{Dir: other})
	if err != nil {
		t.Fatal(err)
	}
	closed := m.tabState
	m.logr = lr
	drive(t, m, key("x"))
	if _, done, _ := lr.Next(1); !done || m.d.Snap.Dir != r.Dir {
		t.Fatalf("history of the closed tab still open (dir %s)", m.d.Snap.Dir)
	}
	late, err := git.StartLog(context.Background(), git.Runner{Dir: other})
	if err != nil {
		t.Fatal(err)
	}
	d := m.d
	drive(t, m, dataMsg{tab: closed, d: closed.d, logr: late, seq: 99})
	if _, done, _ := late.Next(1); !done || m.d != d {
		t.Fatal("late read for a closed tab was applied or left open")
	}
}

// A background tab's changed-files and history reads also go into that tab.
func TestBackgroundChangesAndLog(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	drive(t, m)
	a := m.tabState
	b := &tabState{dir: "/x/b", d: fakeData(), srcBranch: true}
	m.tabs = append(m.tabs, b)
	m.switchTo(1)
	a.wt.want, a.wt.wantGen = "k", 0
	b.wt.want, b.wt.wantGen = "k", 0 // a slot that would be accepted if it wrongly went into the current tab
	fs := []git.FileChange{{Path: "a.txt", Status: 'M'}}
	lr := &git.LogReader{}
	a.logr = lr
	n := len(a.d.Log)
	drive(t, m,
		changesMsg{tab: a, list: &a.wt, key: "k", files: fs},
		logMsg{lr: lr, cs: []git.Commit{{Hash: hx("zz"), Subject: "뒤 탭 커밋"}}, done: true})
	if a.wt.key != "k" || len(a.wt.files) != 1 || b.wt.key == "k" {
		t.Fatalf("changes went to the wrong tab: a %q b %q", a.wt.key, b.wt.key)
	}
	if len(a.d.Log) <= n || a.logr != nil || !a.d.LogDone || m.tabState != b {
		t.Fatalf("log went to the wrong tab: a %d→%d", n, len(a.d.Log))
	}
}

func TestPickerHiddenFoldersAndCompletion(t *testing.T) {
	r, _, m := twoRepos(t)
	if err := os.Mkdir(filepath.Join(r.Root, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", r.Root)
	t.Setenv("USERPROFILE", r.Root)
	out := drive(t, m, key("t"), tea.PasteMsg{Content: "~/"})
	if strings.Contains(out, ".hidden") || !strings.Contains(out, "other") || !strings.Contains(out, "work") {
		t.Fatalf("~/ listing:\n%s", out)
	}
	if out = drive(t, m, key(".")); !strings.Contains(out, ".hidden") {
		t.Fatal("typing . should show hidden folders")
	}
	pk := m.mod.(*picker)
	pk.setQ("~/oth")
	drive(t, m, key("tab")) // a repo is filled in without /
	if pk.q != "~/other" {
		t.Fatalf("q %q", pk.q)
	}
	pk.setQ("~/pl")
	drive(t, m, key("tab")) // a non-repo is filled in up to / so it can be entered
	if pk.q != "~/plain/" {
		t.Fatalf("q %q", pk.q)
	}
}

// The recent list holds up to 8 entries, most recent first; the same folder moves to the front; and the file is not rewritten if nothing changed.
func TestRecentList(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	for i := range 10 {
		m.remember(fmt.Sprintf("/p/%d", i))
	}
	m.remember("/p/5")
	want := []string{"/p/5", "/p/9", "/p/8", "/p/7", "/p/6", "/p/4", "/p/3", "/p/2"}
	if !slices.Equal(m.recent, want) || !slices.Equal(state.LoadDirs(recentPath(m.statePath)), want) {
		t.Fatalf("recent %v", m.recent)
	}
	os.Remove(recentPath(m.statePath))
	m.remember("/p/5")
	if _, err := os.Stat(recentPath(m.statePath)); err == nil {
		t.Fatal("unchanged list was written again")
	}
}

func TestNewTabWhileBusyStaysPut(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	drive(t, m, append([]tea.Msg{key("t")}, keys("oth")...)...)
	m.busyOp = "Fetching" // an operation started while picking
	out := drive(t, m, key("enter"))
	if len(m.tabs) != 2 || m.d.Snap.Dir != r.Dir || !strings.Contains(out, "Switch to it with { } when the current task is done") {
		t.Fatalf("tabs %d dir %s\n%s", len(m.tabs), m.d.Snap.Dir, out)
	}
	if bg := m.tabs[1]; bg.d.Snap.Dir != other || bg.sel != "main" || !bg.srcBranch {
		t.Fatalf("background tab not set up: %q", bg.sel)
	}
	if out = drive(t, m, key("}")); m.d.Snap.Dir != r.Dir || !strings.Contains(out, "Can't switch tabs now · Fetching") {
		t.Fatal("] while busy should explain")
	}
	if drive(t, m, key("x")); len(m.tabs) != 2 {
		t.Fatal("x while busy closed a tab")
	}
}

// at is the cell where s starts in a screen line.
func at(t *testing.T, line, s string) int {
	t.Helper()
	i := strings.Index(line, s)
	if i < 0 {
		t.Fatalf("%q not in %q", s, line)
	}
	return ansi.StringWidth(line[:i])
}

func TestTabBarMouse(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	openOther(t, m)
	line := func() string { return strings.Split(drive(t, m), "\n")[0] }
	drive(t, m, tea.MouseClickMsg{X: at(t, line(), "work"), Y: 0, Button: tea.MouseLeft})
	if m.d.Snap.Dir != r.Dir {
		t.Fatalf("click on tab: %s", m.d.Snap.Dir)
	}
	m.focus = FocusWD // the Folder pane lists the tab keys
	keysLine := strings.Split(drive(t, m), "\n")[m.h-1]
	drive(t, m, tea.MouseClickMsg{X: at(t, keysLine, "{ }"), Y: m.h - 1, Button: tea.MouseLeft})
	if m.d.Snap.Dir != other {
		t.Fatalf("click on { } hint: %s", m.d.Snap.Dir)
	}
	drive(t, m, tea.MouseClickMsg{X: at(t, line(), "×"), Y: 0, Button: tea.MouseLeft})
	if len(m.tabs) != 1 || m.d.Snap.Dir != r.Dir {
		t.Fatalf("click on ×: tabs %d", len(m.tabs))
	}
	drive(t, m, tea.MouseClickMsg{X: at(t, line(), "New tab"), Y: 0, Button: tea.MouseLeft})
	if _, ok := m.mod.(*picker); !ok {
		t.Fatal("click on + New tab should open the picker")
	}
}

// The folder the shell follows on exit and the window title follow the current tab.
func TestCdTargetFollowsTab(t *testing.T) {
	t.Parallel()
	_, other, m := twoRepos(t)
	openOther(t, m)
	if m.CdTarget() != other || m.View().WindowTitle != other {
		t.Fatalf("cd %q title %q", m.CdTarget(), m.View().WindowTitle)
	}
	drive(t, m, key("{"))
	if m.CdTarget() != "" {
		t.Fatalf("back on the start tab: cd %q", m.CdTarget())
	}
}

func TestOpenTabErrors(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.opening = "foo"
	if out := drive(t, m, tabMsg{dir: "/x/foo", err: git.ErrNotRepo}); m.opening != "" || len(m.tabs) != 1 || !strings.Contains(out, "foo isn't a git repository") {
		t.Fatalf("not a repo:\n%s", out)
	}
	drive(t, m, key("esc"))
	m.opening = "foo"
	m.openTab("/x/bar")
	if out := drive(t, m); m.opening != "foo" || !strings.Contains(out, "Still opening foo") {
		t.Fatalf("second open:\n%s", out)
	}
}

func TestHeadBranch(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	r.Commit("a")
	if b := headBranch(r.Dir, true); b != "main" {
		t.Fatalf("branch %q", b)
	}
	r.Git("checkout", "-q", "--detach")
	if b := headBranch(r.Dir, true); b != "" {
		t.Fatalf("detached %q", b)
	}
}

func isPicker(m *Model) bool { _, ok := m.mod.(*picker); return ok }

// If opened from a worktree, the right side of the Folder pane shows "worktree" instead of the branch count.
func TestWorkFolderShowsWorktree(t *testing.T) {
	t.Parallel()
	d := fakeData()
	if out := drive(t, fakeWith(d, 160, 50)); !strings.Contains(out, "7 branches") {
		t.Fatalf("main folder:\n%s", out)
	}
	d = fakeData()
	d.Snap.Dir = d.Snap.Top + "-cart"
	if out := drive(t, fakeWith(d, 160, 50)); !strings.Contains(out, "shop-api-cart") || !strings.Contains(out, " worktree ") {
		t.Fatalf("worktree:\n%s", out)
	}
}

// Number keys move to a pane directly: 1 working folder · 2 branches · 3 changed files · 4 commit graph · 5 diff. The number appears before the pane title.
func TestNumberKeysJumpToPanes(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false) // 3 files with uncommitted changes on feature/cart
	hereDirty(m)             // and on develop, checked out here
	out := drive(t, m)
	for _, s := range []string{"─ 1 Folder", "2 Branches", "─ 3 Uncommitted", "─ 4 Commits", "─ 5 "} {
		if !strings.Contains(out, s) {
			t.Errorf("title missing %q", s)
		}
	}
	for _, c := range []struct {
		k    string
		want Focus
	}{{"5", FocusDiff}, {"1", FocusWD}, {"4", FocusGraph}, {"3", FocusFiles}, {"2", FocusTree}, {"3", FocusFiles}, {"5", FocusDiff}, {"3", FocusFiles}} {
		if drive(t, m, key(c.k)); m.focus != c.want {
			t.Fatalf("%s → focus %v want %v", c.k, m.focus, c.want)
		}
	}
	if out = drive(t, m, key("2")); !strings.Contains(out, "● 2 Branches") {
		t.Fatal("focused title should show ● 2")
	}
	// with no changes, 3 and 5 do not move the pane but show a notice: 3 for this folder, 5 for the selected branch
	m.choose("main")
	m.d.Snap.Get("develop").WT.Dirty = 0
	if out = drive(t, m, key("3")); m.focus != FocusTree || m.t == nil || m.t.kind != ToastTip || !strings.Contains(lineWith(out, "› "), "No uncommitted changes") {
		t.Fatalf("3 without changes: focus %v\n%s", m.focus, out)
	}
	drive(t, m, key("esc"))
	if drive(t, m, key("5")); m.focus != FocusTree {
		t.Fatalf("5 without changes: focus %v", m.focus)
	}
	// in a short window, it shows a notice that there is no Folder pane
	if out = drive(t, m, key("esc"), tea.WindowSizeMsg{Width: 160, Height: 14}, key("1")); m.focus == FocusWD || !strings.Contains(out, "too short for the Folder pane") {
		t.Fatalf("1 in a short window: focus %v", m.focus)
	}
	// in the search line, digits are taken as text
	drive(t, m, key("esc"), key("/"), key("4"))
	if m.search == nil || m.search.q != "4" || m.focus == FocusGraph {
		t.Fatal("digits should go into the search")
	}
}

// Tabs left open are reopened in the background the next time it starts. The tab of the starting folder is the current tab (so the shell does not move on exit), and the saved order is kept.
func TestTabsComeBack(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	openOther(t, m)
	left := m.p.LW
	drive(t, m,
		tea.MouseClickMsg{X: left, Y: 10, Button: tea.MouseLeft},
		tea.MouseMotionMsg{X: left + 6, Y: 10, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: left + 6, Y: 10, Button: tea.MouseLeft})
	if m.p.LW != left+6 {
		t.Fatal("splitter drag did not resize the pane")
	}
	tp := tabsPath(m.statePath)
	if got := state.LoadDirs(tp); !slices.Equal(got, []string{r.Dir, other}) {
		t.Fatalf("saved %v", got)
	}
	m2, err := New(other, m.statePath)
	if err != nil {
		t.Fatal(err)
	}
	m2.w, m2.h = 160, 50
	if out := drive(t, m2); !strings.Contains(strings.Split(out, "\n")[0], "Reopening 1 tab") {
		t.Fatalf("tab bar while reopening:\n%s", out)
	}
	pump(m2, m2.Init()())
	if m2.p.LW != m.p.LW {
		t.Fatalf("reopening tabs lost pane width: got %d, want %d", m2.p.LW, m.p.LW)
	}
	if dirs := tabDirs(m2); !slices.Equal(dirs, []string{r.Dir, other}) || m2.d.Snap.Dir != other || m2.CdTarget() != "" || len(m2.pending) != 0 {
		t.Fatalf("tabs %v now %s cd %q pending %v", dirs, m2.d.Snap.Dir, m2.CdTarget(), m2.pending)
	}
	drive(t, m2, key("{"))
	if m2.d.Snap.Dir != r.Dir || m2.d.Log == nil {
		t.Fatalf("reopened tab not usable: %s", m2.d.Snap.Dir)
	}
	drive(t, m, key("x")) // closing saves immediately
	if got := state.LoadDirs(tp); !slices.Equal(got, []string{r.Dir}) {
		t.Fatalf("after close %v", got)
	}
}

func tabDirs(m *Model) []string {
	var out []string
	for _, t := range m.tabs {
		out = append(out, t.d.Snap.Dir)
	}
	return out
}

// A folder that is gone or is no longer a repo is announced and removed from the list. If the user exits while reopening, the previous list is left as is.
func TestTabsComeBackDropsGone(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	tp := tabsPath(m.statePath)
	saved := []string{r.Dir, other, filepath.Join(r.Root, "gone"), filepath.Join(r.Root, "plain")}
	if err := state.SaveDirs(tp, saved); err != nil {
		t.Fatal(err)
	}
	m3, err := New(r.Dir, m.statePath)
	if err != nil {
		t.Fatal(err)
	}
	m3.quit(false)
	if got := state.LoadDirs(tp); !slices.Equal(got, saved) {
		t.Fatalf("quit while reopening changed the list: %v", got)
	}
	m2, err := New(r.Dir, m.statePath)
	if err != nil {
		t.Fatal(err)
	}
	m2.w, m2.h = 160, 50
	drive(t, m2)
	pump(m2, m2.Init()())
	if dirs := tabDirs(m2); !slices.Equal(dirs, []string{r.Dir, other}) {
		t.Fatalf("tabs %v", dirs)
	}
	if m2.t == nil || !slices.Equal(m2.t.lines, []string{"Couldn't reopen the plain tab", "It's no longer a git repository."}) {
		t.Fatalf("toast %+v", m2.t)
	}
	if got := state.LoadDirs(tp); !slices.Equal(got, []string{r.Dir, other}) {
		t.Fatalf("saved %v", got)
	}
}

// Started in another worktree of a saved tab's repository (the tab had moved into a worktree last time, or the other way round),
// busygit keeps one tab for that repository, in the saved tab's place.
func TestTabsComeBackFromAnotherWorktree(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	wt := filepath.Join(r.Root, "wt")
	r.Git("worktree", "add", "-q", "-b", "side", wt)
	tp := tabsPath(m.statePath)
	for _, tc := range []struct{ name, saved, start string }{{"from main", wt, r.Dir}, {"from worktree", r.Dir, wt}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := state.SaveDirs(tp, []string{tc.saved, other}); err != nil {
				t.Fatal(err)
			}
			m2, err := New(tc.start, m.statePath)
			if err != nil {
				t.Fatal(err)
			}
			m2.w, m2.h = 160, 50
			drive(t, m2)
			pump(m2, m2.Init()())
			if dirs := tabDirs(m2); !slices.Equal(dirs, []string{tc.start, other}) || m2.d.Snap.Dir != tc.start {
				t.Fatalf("tabs %v now %s", dirs, m2.d.Snap.Dir)
			}
			if got := state.LoadDirs(tp); !slices.Equal(got, []string{tc.start, other}) {
				t.Fatalf("saved %v", got)
			}
		})
	}
}

// If a reopened tab and a directly opened tab overlap, only one remains (whichever comes first).
func TestReopenAndOpenSameFolder(t *testing.T) {
	t.Parallel()
	for _, restoreFirst := range []bool{true, false} {
		_, other, m := twoRepos(t)
		m.pending = []string{other}
		a, b := m.loadTab(other, true)(), m.loadTab(other, false)()
		if !restoreFirst {
			a, b = b, a
		}
		m.opening = "other"
		drive(t, m, a, b)
		if len(m.tabs) != 2 || m.opening != "" || len(m.pending) != 0 {
			t.Fatalf("restoreFirst %v: tabs %v opening %q", restoreFirst, tabDirs(m), m.opening)
		}
	}
}

// Dragging a tab along the tab line moves it; the order is saved when the button is let go.
func TestTabDragReorders(t *testing.T) {
	t.Parallel()
	r, other, m := twoRepos(t)
	openOther(t, m)
	line := func() string { return strings.Split(drive(t, m), "\n")[0] }
	press := func(x int) { drive(t, m, tea.MouseClickMsg{X: x, Y: 0, Button: tea.MouseLeft}) }
	moveTo := func(x int) { drive(t, m, tea.MouseMotionMsg{X: x, Y: 0, Button: tea.MouseLeft}) }
	let := func(x int) { drive(t, m, tea.MouseReleaseMsg{X: x, Y: 0, Button: tea.MouseLeft}) }

	// The current tab (other) over the left half of work goes in front of it.
	press(at(t, line(), "other") + 1)
	moveTo(at(t, line(), "work") + 1)
	if want := []string{other, r.Dir}; !slices.Equal(tabDirs(m), want) || m.d.Snap.Dir != other {
		t.Fatalf("drag left: %v, current %s", tabDirs(m), m.d.Snap.Dir)
	}
	let(at(t, line(), "other"))
	if got := state.LoadDirs(tabsPath(m.statePath)); !slices.Equal(got, []string{other, r.Dir}) {
		t.Fatalf("saved %v", got)
	}

	// Pressing work, not the current tab, switches to it; it moves only once dragged past the middle of other.
	press(at(t, line(), "work") + 1)
	l := line()
	moveTo(at(t, l, "other") + 7) // the right half of other
	if !slices.Equal(tabDirs(m), []string{other, r.Dir}) || m.d.Snap.Dir != r.Dir {
		t.Fatalf("before the middle: %v, current %s", tabDirs(m), m.d.Snap.Dir)
	}
	moveTo(at(t, l, "other"))
	let(0)
	if !slices.Equal(tabDirs(m), []string{r.Dir, other}) || !slices.Equal(state.LoadDirs(tabsPath(m.statePath)), []string{r.Dir, other}) {
		t.Fatalf("drag work back: %v", tabDirs(m))
	}
}
