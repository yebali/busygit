package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/git"
)

// TestDiscardMarkedFiles 에서는 파일 창에서 공백과 a로 표시한 뒤 d로 변경을 버린다. 확인의 기본값은 취소다.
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
	checkFileMarks(t, m)
	out := drive(t, m, key("a"), key("d"))
	for _, s := range []string{"Discard changes", "Puts 2 files back to the last commit in", "1 new file will be deleted", "M f1.txt", "A new.txt", "This can't be undone"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	drive(t, m, key("enter")) // 취소
	if st := r.Git("status", "--porcelain"); !strings.Contains(st, "f1.txt") || !strings.Contains(st, "new.txt") {
		t.Fatalf("cancel changed files: %q", st)
	}
	out = drive(t, m, key("d"), key("right"), key("enter"))
	if st := r.Git("status", "--porcelain"); st != "" || !strings.Contains(out, "Discarded 2 files") || m.focus != FocusTree {
		t.Fatalf("status %q focus %v\n%s", st, m.focus, out)
	}
}

// TestDiscardCursorFileAndCommitFiles 에서는 표시가 없으면 d는 커서의 파일에 적용한다. 커밋 파일에서는 브랜치 작업 없이 안내만 한다.
func TestDiscardCursorFileAndCommitFiles(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	m := repoModel(t, r, r.Dir)
	m.choose("main")
	drive(t, m, key("enter"), key("down"), key("d"), key("right"), key("enter")) // 두 번째 파일 new.txt
	if st := r.Git("status", "--porcelain"); st != " M f1.txt" {
		t.Fatalf("status %q", st)
	}
	m.focus = FocusTree
	out := drive(t, m, key("right"), key("down"), key("enter")) // 미커밋 행과 그 아래 커밋

	if m.focus != FocusDTree || strings.Contains(out, "d discard") {
		t.Fatalf("commit files: focus %v\n%s", m.focus, out)
	}
	if out = drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, "Only uncommitted changes can be staged or discarded") {
		t.Fatalf("d on a commit's files:\n%s", out)
	}
}

// TestFileColors 에서는 작업 트리에서는 스테이징 여부에 따라 녹색과 빨간색을 쓰며 커밋에서는 문자 색으로 변경 종류를 구분한다.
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
	if l := fileLine(f, 0, 40, false, false, false, false, matchSpan{}); !strings.Contains(l, fg(cFg).r("a.go")) { // 커밋 파일의 이름은 기본색 유지
		t.Errorf("commit row %q", l)
	}
}

// TestStageUnstageKeys 에서는 s와 u는 커서나 표시한 파일의 스테이징을 바꾼다. 새 색이 보이게 표시를 해제한다.
func TestStageUnstageKeys(t *testing.T) {
	t.Parallel()
	r := mainDevelopRepo(t)
	r.Write(r.Dir, "f1.txt", "changed\n")
	r.Write(r.Dir, "new.txt", "new\n")
	r.Write(r.Dir, "a-new.txt", "new\n") // 미추적 파일이므로 이름순으로는 앞서도 Git에서는 f1.txt 뒤에 나온다.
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
	drive(t, m, key("enter"), key("s")) // 첫 행 a-new.txt를 스테이징한다.
	if !slices.Equal(order(), want) || m.wt.files[m.wt.fi].Path != "a-new.txt" {
		t.Fatalf("order after staging %v, cursor on %s", order(), m.wt.files[m.wt.fi].Path)
	}
	drive(t, m, key("u"))
	if !slices.Equal(order(), want) || status() != " M f1.txt\n?? a-new.txt\n?? new.txt" {
		t.Fatalf("order after unstaging %v, status %q", order(), status())
	}
	drive(t, m, key("down")) // f1.txt로 이동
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

// TestPaletteBranchKeysInFiles 에서는 파일 창에서 같은 키가 표시나 버리기에 쓰여도 팔레트 명령은 브랜치에 적용한다.
func TestPaletteBranchKeysInFiles(t *testing.T) {
	t.Parallel()
	m := cartModel(t, false) // feature/cart 작업 트리의 미커밋 파일 3개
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

// TestStageShowsFirst 에서는 s와 u는 Git 실행 전에 화면에 반영한다. 연속 입력은 대기열에 쌓이고 완료 후 Git과 일치한다.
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
	_, first := m.Update(key("s")) // f1.txt에 대해 아직 Git을 실행하지 않았다.
	if !slices.Equal(staged(), []string{"f1.txt"}) || r.Git("status", "--porcelain") != " M f1.txt\n?? new.txt" {
		t.Fatalf("before git: staged %v", staged())
	}
	m.gen++ // 지금 갱신하면 스테이징 중에 파일 읽기가 시작된다.
	pump(m, m.syncChanges()())
	if !slices.Equal(staged(), []string{"f1.txt"}) {
		t.Fatalf("a read taken mid-run undid the screen: staged %v", staged())
	}
	queueSecondStage(t, m, staged)
	pump(m, first())
	if st := r.Git("status", "--porcelain"); st != "M  f1.txt\nA  new.txt" || len(m.stageQ) != 0 || m.busyOp != "" || m.wt.edits != m.fEdits {
		t.Fatalf("after git: %q queue %d busy %q edits %d/%d", st, len(m.stageQ), m.busyOp, m.wt.edits, m.fEdits)
	}
	// 스테이징 전의 읽기 결과로 화면을 되돌리지 않는다.
	m.fEdits++
	m.wt.want, m.wt.wantGen = m.wt.key, m.wt.gen+1 // 스테이징 전에 읽기를 요청하고 시작했다.
	m.applyChanges(changesMsg{list: &m.wt, key: m.wt.key, gen: m.wt.gen + 1, edits: m.fEdits - 1, files: []git.FileChange{{Path: "f1.txt", Status: 'M'}}})
	if len(m.wt.files) != 2 {
		t.Fatalf("stale read applied: %v", m.wt.files)
	}
}

// TestDiscardWarnsStagedNewFiles 에서는 스테이징한 새 파일도 버리면 삭제되므로 경고 수에 포함한다.
func TestDiscardWarnsStagedNewFiles(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.askDiscard(&m.wt, chgSource{Dir: "/x"}, []git.FileChange{{Path: "a.go", Status: 'A', Staged: true}, {Path: "b.go", Status: 'A', Untracked: true}, {Path: "c.go", Status: 'M'}})
	if out := drive(t, m); !strings.Contains(out, "2 new files will be deleted") {
		t.Fatalf("warning:\n%s", out)
	}
}

func checkFileMarks(t *testing.T, m *Model) {
	t.Helper()
	marked := func() (out []string) { // 선택 색으로 그린 파일명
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
}

func queueSecondStage(t *testing.T, m *Model, staged func() []string) {
	t.Helper()
	m.Update(key("down"))
	_, second := m.Update(key("s"))                                                                                  // 첫 작업 중 new.txt 선택
	if second != nil || len(m.stageQ) != 2 || !slices.Equal(staged(), []string{"f1.txt", "new.txt"}) || m.t != nil { // 실행 중인 작업 뒤에 이 작업이 이어진다.
		t.Fatalf("second press: queue %d staged %v toast %v", len(m.stageQ), staged(), m.t)
	}
	if out := drive(t, m, key("d")); m.mod != nil || !strings.Contains(out, "staging is still going") {
		t.Fatalf("d while staging:\n%s", out)
	}
}
