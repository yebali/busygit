package git

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// 저장소 변경에 실패하면 Git 메시지를 담은 *Error를 반환한다.

// Fetch 는 origin의 위치만 다시 읽는다.
func Fetch(ctx context.Context, r Runner) error {
	_, err := r.Out(ctx, "fetch", "--prune", "origin")
	return err
}

// maxPathArgs 는 Git을 한 번 실행할 때 넘기는 경로의 최대 바이트 수다. Windows의 명령줄은 32,767자를 넘을 수 없다.
const maxPathArgs = 30_000

// withPaths 는 args 뒤에 paths를 문자 그대로 붙여 Git을 실행한다. 명령줄에 다 들어가지 않으면 나눠 실행하고 첫 실패에서 중단한다.
func withPaths(ctx context.Context, r Runner, paths []string, args ...string) error {
	args = slices.Concat([]string{"--literal-pathspecs"}, args, []string{"--"})
	for len(paths) > 0 {
		n, size := 0, 0
		for n < len(paths) {
			size += len(paths[n]) + len(` ""`)
			if n > 0 && size > maxPathArgs {
				break
			}
			n++
		}
		if _, err := r.Out(ctx, slices.Concat(args, paths[:n])...); err != nil {
			return err
		}
		paths = paths[n:]
	}
	return nil
}

// Stage 는 지정한 경로의 수정, 추가, 삭제를 그대로 인덱스에 반영한다. 이름 변경이 이미 스테이징됐다면 새 경로만, 해제 직후라면 두 경로를 모두 전달한다.
func Stage(ctx context.Context, r Runner, fs []FileChange) error {
	var paths []string
	for _, f := range fs {
		if paths = append(paths, f.Path); f.From != "" && !f.Staged {
			paths = append(paths, f.From)
		}
	}
	return withPaths(ctx, r, paths, "add", "-A")
}

// Unstage 는 작업 트리를 유지하고 스테이징된 파일의 인덱스를 HEAD로 되돌린다. 커밋이 없으면 Git 오류를 반환한다.
func Unstage(ctx context.Context, r Runner, fs []FileChange) error {
	return restore(ctx, r, fs, "--staged")
}

// restore 는 경로를 문자 그대로 git restore에 전달한다. 이름 변경이면 이전 경로도 복원한다.
func restore(ctx context.Context, r Runner, fs []FileChange, flags ...string) error {
	var paths []string
	for _, f := range fs {
		if paths = append(paths, f.Path); f.From != "" {
			paths = append(paths, f.From)
		}
	}
	return withPaths(ctx, r, paths, append([]string{"restore"}, flags...)...)
}

// Discard 는 지정한 경로의 변경을 HEAD로 되돌리고 미추적 파일을 삭제한다. 와일드카드를 해석하지 않으며 빈 폴더는 남긴다. HEAD가 필요하다.
func Discard(ctx context.Context, r Runner, fs []FileChange) error {
	var tracked []FileChange
	var untracked []string
	for _, f := range fs {
		if f.Untracked {
			untracked = append(untracked, f.Path)
		} else {
			tracked = append(tracked, f)
		}
	}
	if err := restore(ctx, r, tracked, "--source=HEAD", "--staged", "--worktree"); err != nil {
		return err
	}
	return withPaths(ctx, r, untracked, "clean", "-f")
}

func hasUpstream(ctx context.Context, r Runner, b string) bool {
	_, err := r.Out(ctx, "rev-parse", "--abbrev-ref", "--verify", "-q", b+"@{u}")
	return err == nil
}

// PullFetched 는 Fetch로 받은 origin/<name>이 b보다 앞서기만 하면 빨리 감고 true를 반환한다. 원격에 접속하지 않는다.
// 이미 같거나 로컬에만 있는 커밋이 있으면 그대로 두고 false를 반환해 호출한 쪽이 방식을 묻게 한다.
func PullFetched(ctx context.Context, r Runner, b *Branch) (bool, error) {
	src := "refs/remotes/origin/" + b.Name
	tip, err := r.Out(ctx, "rev-parse", "--verify", "-q", src)
	if err != nil {
		return false, fmt.Errorf("origin no longer has %s", b.Name)
	}
	if tip == b.Tip || !isAncestor(ctx, r, b.Name, src) {
		return false, nil
	}
	if b.WT != nil {
		_, err = Runner{Dir: b.WT.Path}.Out(ctx, "merge", "--ff-only", tip)
	} else { // 확인한 끝 커밋이 그사이 바뀌었으면 update-ref가 거부한다.
		_, err = r.Out(ctx, "update-ref", "-m", "busygit: pull origin/"+b.Name, "refs/heads/"+b.Name, tip, b.Tip)
	}
	return true, err
}

// ResetToOrigin 은 브랜치를 origin/<name>으로 옮긴다. 체크아웃된 경우 reset --keep으로 미커밋 변경을 보호하고 다른 경우 update-ref를 쓴다.
// 확인한 끝 커밋이 바뀌면 중단한다. 이전 끝 커밋은 reflog에 남는다.
func ResetToOrigin(ctx context.Context, r Runner, b *Branch) error {
	ref, src := "refs/heads/"+b.Name, "refs/remotes/origin/"+b.Name
	if b.WT == nil {
		_, err := r.Out(ctx, "update-ref", "-m", "busygit: reset to origin/"+b.Name, ref, src, b.Tip)
		return err
	}
	wt := Runner{Dir: b.WT.Path}
	tip, err := wt.Out(ctx, "rev-parse", "--verify", "-q", ref)
	if err != nil {
		return err
	}
	if tip != b.Tip {
		return fmt.Errorf("%s moved since it was read · try again", b.Name)
	}
	_, err = wt.Out(ctx, "reset", "--keep", src)
	return err
}

// Push 는 기본 폴더에서 첫 푸시에 -u를 쓰고 강제 푸시에 --force-with-lease를 쓴다.
func Push(ctx context.Context, r Runner, b *Branch, force bool) error {
	args := []string{"push"}
	if force {
		args = append(args, "--force-with-lease")
	}
	if !hasUpstream(ctx, r, b.Name) {
		args = append(args, "-u")
	}
	_, err := r.Out(ctx, append(args, "origin", b.Name)...)
	return err
}

// Switch 는 dir 작업 트리의 브랜치를 전환한다.
func Switch(ctx context.Context, dir, branch string) error {
	_, err := Runner{Dir: dir}.Out(ctx, "switch", branch)
	return err
}

// record 는 새 브랜치의 기준을 gh-merge-base와 설명의 PR 항목에 기록한다.
func record(ctx context.Context, r Runner, name, base string) error {
	if _, err := r.Out(ctx, "config", "branch."+name+".gh-merge-base", base); err != nil {
		return err
	}
	_, err := r.Out(ctx, "config", "branch."+name+".description", "PR: "+base)
	return err
}

// CheckoutOrigin 은 origin/name을 추적하는 로컬 브랜치를 만들고 dir에서 전환한다.
func CheckoutOrigin(ctx context.Context, dir, name string) error {
	_, err := Runner{Dir: dir}.Out(ctx, "switch", "-c", name, "--track", "origin/"+name)
	return err
}

// WorktreeOrigin 은 origin/name을 추적하는 새 로컬 브랜치의 작업 트리를 path에 만든다.
func WorktreeOrigin(ctx context.Context, r Runner, path, name string) error {
	_, err := r.Out(ctx, "worktree", "add", "--track", "-b", name, path, "origin/"+name)
	return err
}

// CreateBranch 는 base에서 브랜치를 만들고 기준을 기록한다.
func CreateBranch(ctx context.Context, r Runner, name, base string) error {
	if _, err := r.Out(ctx, "branch", name, base); err != nil {
		return err
	}
	return record(ctx, r, name, base)
}

// AddWorktree 는 path에 작업 트리를 만든다. name이 있으면 base에서 새 브랜치를 만들고 없으면 base 자체를 쓴다.
func AddWorktree(ctx context.Context, r Runner, path, name, base string) error {
	if name == "" {
		_, err := r.Out(ctx, "worktree", "add", path, base)
		return err
	}
	if _, err := r.Out(ctx, "worktree", "add", "-b", name, path, base); err != nil {
		return err
	}
	return record(ctx, r, name, base)
}

// SetBase 는 gh-merge-base와 설명의 PR 항목만 바꾸고 뒤의 머지 후 처리 문구는 보존한다.
func SetBase(ctx context.Context, r Runner, branch, base string) error {
	if _, err := r.Out(ctx, "config", "branch."+branch+".gh-merge-base", base); err != nil {
		return err
	}
	old, _ := r.Out(ctx, "config", "--get", "branch."+branch+".description") // 설정하지 않으면 빈 문자열
	desc := "PR: " + base
	if rest, ok := strings.CutPrefix(old, "PR: "); ok {
		if _, tail, ok := strings.Cut(rest, " · "); ok {
			desc += " · " + tail
		}
	} else if old != "" {
		desc += " · " + old
	}
	_, err := r.Out(ctx, "config", "branch."+branch+".description", desc)
	return err
}

// WorktreePath 는 저장소 옆의 새 작업 트리 경로를 반환한다. 저장소명 뒤에 첫 접두어를 뺀 브랜치명을 붙이고 나머지 /는 -로 바꾼다.
func WorktreePath(top, branch string) string {
	if _, rest, ok := strings.Cut(branch, "/"); ok {
		branch = rest
	}
	return filepath.Join(filepath.Dir(top), filepath.Base(top)+"-"+strings.ReplaceAll(branch, "/", "-"))
}

// CheckName 은 브랜치명을 쓸 수 없는 이유를 반환한다. 유효하면 빈 문자열이다.
func CheckName(ctx context.Context, r Runner, s *Snapshot, name string) string {
	switch {
	case name == "":
		return "Enter a name"
	case strings.IndexFunc(name, unicode.IsSpace) >= 0:
		return "Names can't contain spaces"
	}
	if _, err := r.Out(ctx, "check-ref-format", "--branch", name); err != nil {
		return "git doesn't accept this name"
	}
	if s.Get(name) != nil {
		return "This branch already exists"
	}
	return ""
}

// Scope 는 값이 클수록 넓어지는 삭제 범위다.
type Scope int

// ScopeWorktree 는 작업 트리만 삭제하는 범위다.
const (
	ScopeWorktree Scope = iota
	ScopeLocal
	ScopeRemote
)

// DeletePlan 은 삭제 범위와 삭제 후 기준을 바꿀 자식 브랜치를 담는다.
type DeletePlan struct {
	Branch   string
	Scope    Scope
	Force    bool     // 병합되지 않았으면 -D 사용
	Children []string // 기준을 옮길 자식 브랜치
	NewBase  string   // 삭제할 브랜치의 기준
	Against  string   // 병합 여부를 판단할 참조로 삭제 시 다시 확인한다.
}

// PlanDelete 는 branch -d로 설정이 지워지기 전에 기준과 자식 브랜치를 읽는다.
func PlanDelete(s *Snapshot, rels map[string]Rel, b *Branch, sc Scope) DeletePlan {
	r := rels[b.Name]
	p := DeletePlan{Branch: b.Name, Scope: sc, NewBase: b.Base, Against: r.Against}
	p.Force = r.Kind != KindBehind && r.Kind != KindSame
	if sc >= ScopeLocal && b.Base != "" {
		for _, c := range s.Branches {
			if !c.Root && c.Base == b.Name {
				p.Children = append(p.Children, c.Name)
			}
		}
	}
	return p
}

// Delete 는 작업 트리와 로컬 브랜치를 삭제하고 자식의 기준을 고친 뒤 원격 브랜치를 삭제한다. 첫 실패에서 중단한다.
// 로컬 브랜치를 지웠으면 되살릴 정보를 반환하며, 그 뒤 단계가 실패해도 오류와 함께 반환한다.
// 계정 재시도로 로컬 단계를 반복하지 않도록 원격 삭제에만 WithAccount를 쓴다.
func Delete(ctx context.Context, s *Snapshot, p DeletePlan, known map[string]string) (d Deleted, used, origin string, err error) {
	r := Runner{Dir: s.Top}
	var saved Deleted
	if p.Scope >= ScopeLocal {
		if saved, err = readDeleted(ctx, r, p); err != nil {
			return d, "", "", err
		}
	}
	if b := s.Get(p.Branch); b != nil && b.WT != nil {
		if err := removeWorktree(ctx, r, b.WT.Path); err != nil {
			return d, "", "", err
		}
	}
	if p.Scope >= ScopeLocal {
		// -d는 HEAD나 상위 브랜치만 확인하므로 기준에 포함됐는지 다시 확인한 뒤 -D를 쓴다.
		flag := "-d"
		if p.Force || (p.Against != "" && isAncestor(ctx, r, p.Branch, p.Against)) {
			flag = "-D"
		}
		if _, err := r.Out(ctx, "branch", flag, p.Branch); err != nil {
			return d, "", "", err
		}
		d = saved
		for _, c := range p.Children {
			if err := SetBase(ctx, r, c, p.NewBase); err != nil {
				return d, "", "", fmt.Errorf("after deleting branch %s: %w", p.Branch, err)
			}
		}
	}
	if p.Scope == ScopeRemote {
		used, origin, err = WithAccount(ctx, s.Top, known, func(r Runner) error { return DeleteRemoteBranch(ctx, r, p.Branch) })
		if err != nil {
			err = fmt.Errorf("after deleting branch %s: %w", p.Branch, err)
		}
	}
	return d, used, origin, err
}

// removeWorktree 는 작업 트리의 등록과 폴더를 지운다. Git이 거절해 등록이 남으면 폴더를 건드리지 않는다.
// Windows의 Git은 정션이 있거나 사용 중인 파일이 있으면 등록만 지우고 폴더를 남기므로 남은 폴더도 지운다.
func removeWorktree(ctx context.Context, r Runner, path string) error {
	// Windows는 프로세스의 작업 폴더를 지우지 못하므로 그 안에서 시작했다면 먼저 나온다.
	wd, _ := os.Getwd() // 실패하면 빈 문자열이라 Rel이 오류를 반환한다.
	if rel, err := filepath.Rel(path, wd); err == nil && filepath.IsLocal(rel) {
		if err := os.Chdir(r.Dir); err != nil {
			return err
		}
	}
	_, err := r.Out(ctx, "worktree", "remove", path)
	if _, serr := os.Lstat(path); serr != nil {
		return err
	}
	list, lerr := r.Out(ctx, "worktree", "list", "--porcelain")
	if lerr != nil || slices.Contains(lines(list), "worktree "+filepath.ToSlash(path)) {
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("the worktree is removed, but its folder %s could not be deleted: %w", path, err)
	}
	return nil
}

// DeleteRemoteBranch 는 origin에서 지정한 브랜치의 삭제를 요청한다.
func DeleteRemoteBranch(ctx context.Context, r Runner, name string) error {
	_, err := r.Out(ctx, "push", "origin", "--delete", "refs/heads/"+name)
	return err
}

func isAncestor(ctx context.Context, r Runner, a, b string) bool {
	_, err := r.Out(ctx, "merge-base", "--is-ancestor", "refs/heads/"+a, b)
	return err == nil
}

// Conflict 는 충돌로 중단한 뒤 되돌린 리베이스나 병합의 정보다.
type Conflict struct {
	Stop  string // 리베이스가 멈춘 커밋의 짧은 해시와 제목
	Files []string
}

func (c *Conflict) Error() string { return "conflict: " + strings.Join(c.Files, ", ") }

func conflictFiles(ctx context.Context, r Runner) []string {
	out, _ := r.Out(ctx, "diff", "--name-only", "--diff-filter=U")
	return lines(out)
}

// Rebase 는 dir의 현재 브랜치를 옮긴다. ff면 빨리 감고 from이 있으면 --onto를 쓴다. 성공하면 지정된 기준을 기록한다.
// 충돌하면 파일과 중단 지점을 읽고 작업을 취소한 뒤 기록 변경 없이 *Conflict를 반환한다.
func Rebase(ctx context.Context, dir string, here *Branch, onto, from string, ff bool, record string) error {
	r := Runner{Dir: dir}
	args := []string{"rebase", onto}
	switch {
	case ff:
		args = []string{"merge", "--ff-only", onto}
	case from != "":
		args = []string{"rebase", "--onto", onto, from}
	}
	if _, err := r.Out(ctx, args...); err != nil {
		if c := rebaseStopped(ctx, r); c != nil {
			if _, aerr := r.Out(ctx, "rebase", "--abort"); aerr != nil {
				return aerr
			}
			if len(c.Files) > 0 {
				return c
			}
		}
		return err
	}
	if record != "" {
		return SetBase(ctx, r, here.Name, record)
	}
	return nil
}

// rebaseStopped 는 중단된 리베이스의 커밋과 충돌 파일을 읽으며 중단 상태가 아니면 nil을 반환한다.
func rebaseStopped(ctx context.Context, r Runner) *Conflict {
	dirOf := func(name string) string {
		p, _ := r.Out(ctx, "rev-parse", "--path-format=absolute", "--git-path", name)
		return p
	}
	rm := dirOf("rebase-merge")
	exists := func(dir string) bool { _, err := os.Stat(dir); return err == nil }
	if !exists(rm) && !exists(dirOf("rebase-apply")) {
		return nil
	}
	c := &Conflict{Files: conflictFiles(ctx, r)}
	sha, err := r.Out(ctx, "rev-parse", "-q", "--verify", "REBASE_HEAD")
	if err != nil {
		b, _ := fs.ReadFile(os.DirFS(rm), "stopped-sha")
		sha = strings.TrimSpace(string(b))
	}
	if sha != "" {
		c.Stop, _ = r.Out(ctx, "log", "-1", "--format=%h %s", sha)
	}
	return c
}

// MergeHow 는 소스 브랜치의 변경을 현재 브랜치에 반영할 방식을 지정한다.
type MergeHow int

// MergeCommit 은 빨리 감기가 가능해도 병합 커밋을 만든다.
const (
	MergeCommit MergeHow = iota
	MergeFF
	MergeSquash
	MergePick
)

// Merge 는 dir의 현재 브랜치에 src를 병합하고 충돌하면 되돌린 뒤 *Conflict를 반환한다.
func Merge(ctx context.Context, dir, here, src string, how MergeHow) error {
	r := Runner{Dir: dir}
	var err error
	abort := []string{"merge", "--abort"}
	switch how {
	case MergeCommit:
		_, err = r.Out(ctx, "merge", "--no-ff", "--no-edit", src)
	case MergeFF:
		_, err = r.Out(ctx, "merge", "--ff-only", src)
	case MergeSquash:
		abort = []string{"reset", "--merge"}
		if _, err = r.Out(ctx, "merge", "--squash", src); err == nil {
			_, err = r.Out(ctx, "commit", "-m", "Squash "+src)
		}
	case MergePick:
		abort = []string{"cherry-pick", "--abort"}
		_, err = r.Out(ctx, "cherry-pick", here+".."+src)
	}
	if err == nil {
		return nil
	}
	files := conflictFiles(ctx, r)
	if len(files) > 0 || midway(ctx, r, how) {
		if _, aerr := r.Out(ctx, abort...); aerr != nil {
			return aerr
		}
	}
	if len(files) > 0 {
		return &Conflict{Files: files}
	}
	return err
}

// midway 는 빈 커밋에서 멈춘 체리픽 등 병합 실패 후 중간 상태가 남았는지 확인한다.
func midway(ctx context.Context, r Runner, how MergeHow) bool {
	switch how {
	case MergeCommit:
		_, err := r.Out(ctx, "rev-parse", "-q", "--verify", "MERGE_HEAD")
		return err == nil
	case MergePick: // 병합 커밋에서 멈추면 CHERRY_PICK_HEAD 없이 sequencer만 남는다.
		if _, err := r.Out(ctx, "rev-parse", "-q", "--verify", "CHERRY_PICK_HEAD"); err == nil {
			return true
		}
		p, _ := r.Out(ctx, "rev-parse", "--path-format=absolute", "--git-path", "sequencer")
		_, err := os.Stat(p)
		return p != "" && err == nil
	case MergeSquash:
		_, err := r.Out(ctx, "diff", "--cached", "--quiet")
		return err != nil
	}
	return false
}
