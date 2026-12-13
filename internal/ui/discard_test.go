package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

// In the Files pane, space and a mark uncommitted files and d discards them after a confirmation whose default is Cancel.
func TestDiscardMarkedFiles(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	if out := drive(t, m, key("enter")); m.focus != FocusFiles || !strings.Contains(out, "d discard") {
		t.Fatalf("focus %v\n%s", m.focus, out)
	}
	marked := func() (out []string) { // files whose name is drawn in the marked color
		for _, f := range m.wt.files {
			if strings.Contains(fileLine(f, 0, 60, false, false, true, m.wt.marks[f.Path], matchSpan{}), fg(cMark).r(f.Path)) {
				out = append(out, f.Path)
			}
		}
		return out
	}
	if drive(t, m, key("space")); !slices.Equal(marked(), []string{"f1.txt"}) {
		t.Fatalf("space: %v", marked())
	}
	if out := drive(t, m, key("a")); !slices.Equal(marked(), []string{"f1.txt", "new.txt"}) || !strings.Contains(out, "2 of 2 marked") {
		t.Fatalf("a: %v\n%s", marked(), out)
	}
	if out := drive(t, m, key("a")); len(marked()) != 0 || strings.Contains(out, "marked") {
		t.Fatalf("a again clears: %v\n%s", marked(), out)
	}
	out := drive(t, m, key("a"), key("d"))
	for _, s := range []string{"Discard changes", "Puts 2 files back to the last commit in", "1 new file will be deleted", "M f1.txt", "A new.txt", "This can't be undone"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	drive(t, m, key("enter")) // Cancel
	if st := r.Git("status", "--porcelain"); !strings.Contains(st, "f1.txt") || !strings.Contains(st, "new.txt") {
		t.Fatalf("cancel changed files: %q", st)
	}
	out = drive(t, m, key("d"), key("right"), key("enter"))
	if st := r.Git("status", "--porcelain"); st != "" || !strings.Contains(out, "Discarded 2 files") || m.focus != FocusTree {
		t.Fatalf("status %q focus %v\n%s", st, m.focus, out)
	}
}

// With no marks d discards the file under the cursor; on a commit's files the keys only explain, instead of acting on the branch.
func TestDiscardCursorFileAndCommitFiles(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	drive(t, m, key("enter"), key("down"), key("d"), key("right"), key("enter")) // the cursor's second file: new.txt
	if st := r.Git("status", "--porcelain"); st != " M f1.txt" {
		t.Fatalf("status %q", st)
	}
	m.focus = FocusTree
	out := drive(t, m, key("right"), key("down"), key("enter")) // the ◌ row, then the commit below it

	if m.focus != FocusDTree || strings.Contains(out, "d discard") {
		t.Fatalf("commit files: focus %v\n%s", m.focus, out)
	}
	if out = drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, "Only uncommitted changes can be staged or discarded") {
		t.Fatalf("d on a commit's files:\n%s", out)
	}
}

// In a worktree's changes a file is green when staged and red when not (as in git status); in a commit the letter's color says the kind of change.
func TestFileColors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		f    git.FileChange
		wt   bool
		want string
	}{
		{git.FileChange{Status: 'M', Staged: true}, true, cWt},
		{git.FileChange{Status: 'A', Staged: true}, true, cWt},
		{git.FileChange{Status: 'M'}, true, cErr},
		{git.FileChange{Status: 'D'}, true, cErr},
		{git.FileChange{Status: 'A', Untracked: true}, true, cErr},
		{git.FileChange{Status: 'A'}, false, cWt},
		{git.FileChange{Status: 'D'}, false, cErr},
	} {
		if got := fileColor(c.f, c.wt); got != c.want {
			t.Errorf("%+v wt %v: %s, want %s", c.f, c.wt, got, c.want)
		}
	}
	f := git.FileChange{Path: "a.go", Status: 'M', Staged: true}
	if l := fileLine(f, 0, 40, false, false, true, false, matchSpan{}); !strings.Contains(l, fg(cWt).bold().r("M")) || !strings.Contains(l, fg(cWt).r("a.go")) {
		t.Errorf("staged row %q", l)
	}
	if l := fileLine(f, 0, 40, false, false, false, false, matchSpan{}); !strings.Contains(l, fg(cFg).r("a.go")) { // a commit's file: the name stays plain
		t.Errorf("commit row %q", l)
	}
}

// s stages and u unstages the file under the cursor, or the marked files; the marks go so the names show their new color.
func TestStageUnstageKeys(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	r.Write(r.Dir, "a-new.txt", "new\n") // untracked, so git lists it after f1.txt though its name comes first
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	status := func() string { return r.Git("status", "--porcelain") }
	order := func() (out []string) {
		for _, f := range m.wt.files {
			out = append(out, f.Path)
		}
		return out
	}
	want := []string{"a-new.txt", "f1.txt", "new.txt"}
	drive(t, m, key("enter"), key("s")) // stages a-new.txt, the first row
	if !slices.Equal(order(), want) || m.wt.files[m.wt.fi].Path != "a-new.txt" {
		t.Fatalf("order after staging %v, cursor on %s", order(), m.wt.files[m.wt.fi].Path)
	}
	drive(t, m, key("u"))
	if !slices.Equal(order(), want) || status() != " M f1.txt\n?? a-new.txt\n?? new.txt" {
		t.Fatalf("order after unstaging %v, status %q", order(), status())
	}
	drive(t, m, key("down")) // to f1.txt
	if out := drive(t, m, key("s")); status() != "M  f1.txt\n?? a-new.txt\n?? new.txt" || strings.Contains(out, "Staged") {
		t.Fatalf("s on the cursor's file (the color is the feedback, no toast): %q\n%s", status(), out)
	}
	if l := fileLine(m.wt.files[1], 0, 60, false, false, true, false, matchSpan{}); !strings.Contains(l, fg(cWt).r("f1.txt")) {
		t.Fatalf("staged name not green: %q", l)
	}
	if drive(t, m, key("a"), key("s")); status() != "A  a-new.txt\nM  f1.txt\nA  new.txt" || len(m.wt.marks) != 0 {
		t.Fatalf("a s: %q marks %v", status(), m.wt.marks)
	}
	if drive(t, m, key("a"), key("u")); status() != " M f1.txt\n?? a-new.txt\n?? new.txt" || !slices.Equal(order(), want) {
		t.Fatalf("a u: %q", status())
	}
	if out := drive(t, m, key("u")); !strings.Contains(out, "Nothing staged to unstage") {
		t.Fatalf("u with nothing staged:\n%s", out)
	}
}

// A palette command keeps its branch meaning in the Files pane, where its letter marks or discards files.
func TestPaletteBranchKeysInFiles(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false) // feature/cart: a worktree with 3 uncommitted files
	hereDirty(m)
	if drive(t, m, key("3")); m.focus != FocusFiles || m.sel != "feature/cart" {
		t.Fatalf("focus %v", m.focus)
	}
	pressKey("d")(m, nil)
	if out := drive(t, m); m.mod != nil || !strings.Contains(out, "commit or stash first") {
		t.Fatalf("palette Delete in Files:\n%s", out)
	}
	pressKey("space")(m, nil)
	if len(m.wt.marks) != 0 {
		t.Fatalf("palette Check out marked a file: %v", m.wt.marks)
	}
}

// s and u change the screen before git runs; keys pressed in a row queue up instead of being refused, and the list matches git once they are done.
func TestStageShowsFirst(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	drive(t, m, key("enter"))
	staged := func() (out []string) {
		for _, f := range m.wt.files {
			if f.Staged {
				out = append(out, f.Path)
			}
		}
		return out
	}
	_, first := m.Update(key("s")) // f1.txt: git hasn't run yet
	if !slices.Equal(staged(), []string{"f1.txt"}) || r.Git("status", "--porcelain") != " M f1.txt\n?? new.txt" {
		t.Fatalf("before git: staged %v", staged())
	}
	m.gen++ // a reload landing now starts a file read while git is still staging
	pump(m, m.syncChanges()())
	if !slices.Equal(staged(), []string{"f1.txt"}) {
		t.Fatalf("a read taken mid-run undid the screen: staged %v", staged())
	}
	m.Update(key("down"))
	_, second := m.Update(key("s"))                                                                                  // new.txt, while the first still runs
	if second != nil || len(m.stageQ) != 2 || !slices.Equal(staged(), []string{"f1.txt", "new.txt"}) || m.t != nil { // the running job, then this one
		t.Fatalf("second press: queue %d staged %v toast %v", len(m.stageQ), staged(), m.t)
	}
	if out := drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, "staging is still going") {
		t.Fatalf("d while staging:\n%s", out)
	}
	pump(m, first())
	if st := r.Git("status", "--porcelain"); st != "M  f1.txt\nA  new.txt" || len(m.stageQ) != 0 || m.busyOp != "" || m.wt.edits != m.fEdits {
		t.Fatalf("after git: %q queue %d busy %q edits %d/%d", st, len(m.stageQ), m.busyOp, m.wt.edits, m.fEdits)
	}
	// A read from before the stage doesn't undo what the screen shows.
	m.fEdits++
	m.wt.want, m.wt.wantGen = m.wt.key, m.wt.gen+1 // a read was asked for, and started before the stage
	m.applyChanges(changesMsg{list: &m.wt, key: m.wt.key, gen: m.wt.gen + 1, edits: m.fEdits - 1, files: []git.FileChange{{Path: "f1.txt", Status: 'M'}}})
	if len(m.wt.files) != 2 {
		t.Fatalf("stale read applied: %v", m.wt.files)
	}
}

// A staged new file is deleted by a discard just like an untracked one, so the warning counts it too.
func TestDiscardWarnsStagedNewFiles(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.askDiscard(&m.wt, chgSource{Dir: "/x"}, []git.FileChange{{Path: "a.go", Status: 'A', Staged: true}, {Path: "b.go", Status: 'A', Untracked: true}, {Path: "c.go", Status: 'M'}})
	if out := drive(t, m); !strings.Contains(out, "2 new files will be deleted") {
		t.Fatalf("warning:\n%s", out)
	}
}
