package git

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RootNames 는 트리에 표시할 순서대로 나열한 루트 브랜치 이름이다.
var RootNames = []string{"main", "release", "develop"}

// ErrNotRepo 는 Git 작업 트리인지 확인할 수 없을 때 Load가 반환한다.
var ErrNotRepo = errors.New("not a git repository")

// IsRoot 는 name이 RootNames에 포함되는지 반환한다.
func IsRoot(name string) bool {
	for _, n := range RootNames {
		if n == name {
			return true
		}
	}
	return false
}

// Worktree 는 작업 트리의 경로와 브랜치, 변경 및 작업 진행 상태를 담는다.
type Worktree struct {
	Path, Branch string
	Main         bool // 저장소 기본 폴더
	Dirty        int  // 새 파일을 포함한 미커밋 파일 수
	Busy         bool // 다른 도구에서 리베이스나 병합 진행 중
}

// Tag 는 태그와 대상 커밋을 담는다. 주석 태그는 커밋까지 따라간다.
type Tag struct {
	Name, Hash string
	Date       time.Time // 주석 태그는 자체 날짜, 나머지는 커밋 날짜
}

// Branch 는 브랜치의 끝 커밋과 기준 브랜치, 원격 및 작업 트리 정보를 담는다.
type Branch struct {
	Name, Tip string
	Date      time.Time // 끝 커밋의 시각
	Root      bool
	Origin    string // origin/<Name>의 해시이며 없으면 빈 문자열
	Gone      bool   // 원격에서 삭제돼 상위 브랜치가 [gone]인 상태
	Base      string // 부모 브랜치이며 루트는 빈 문자열
	Recorded  bool   // gh-merge-base 기록을 따르는지 여부로 거짓이면 추정값
	Desc      string // 브랜치의 branch.<n>.description 값
	WT        *Worktree
	// OriginOnly 는 원격에만 있는 브랜치다. Tip과 Origin 모두 같은 커밋을 가리킨다.
	OriginOnly bool
}

// Snapshot 은 저장소에서 읽은 브랜치와 태그, 작업 트리 상태를 담는다.
type Snapshot struct {
	Top        string // 저장소의 기본 작업 트리
	Dir        string // 현재 실행 중인 작업 트리
	GitDir     string // 현재 작업 트리의 Git 관리 폴더
	CommonDir  string // 작업 트리들이 공유하는 Git 관리 폴더
	Here       string // Dir의 브랜치명이며 HEAD가 분리되면 빈 문자열
	Name       string // 저장소 이름
	Branches   []*Branch
	OriginOnly []*Branch // 원격에만 있는 브랜치
	Tags       []*Tag    // 최신순
	Worktrees  []*Worktree
	FetchedAt  time.Time
	pc         pairCounts // Load가 한 번에 읽은 앞섬·뒤처짐이며 직접 만든 Snapshot에서는 nil이다.
}

// Get 은 이름이 일치하는 로컬 브랜치를 반환하며 없으면 nil을 반환한다.
func (s *Snapshot) Get(name string) *Branch { return find(s.Branches, name) }

// GetOriginOnly 는 원격에만 있는 해당 브랜치를 반환하며 없으면 nil을 반환한다.
func (s *Snapshot) GetOriginOnly(name string) *Branch { return find(s.OriginOnly, name) }

// Tag 는 이름에 해당하는 태그를 반환하며 없으면 nil을 반환한다.
func (s *Snapshot) Tag(name string) *Tag {
	if i := slices.IndexFunc(s.Tags, func(t *Tag) bool { return t.Name == name }); i >= 0 {
		return s.Tags[i]
	}
	return nil
}

func find(bs []*Branch, name string) *Branch {
	if i := slices.IndexFunc(bs, func(b *Branch) bool { return b.Name == name }); i >= 0 {
		return bs[i]
	}
	return nil
}

// All 은 로컬 브랜치 뒤에 원격 전용 브랜치를 붙여 반환한다.
func (s *Snapshot) All() []*Branch { return append(slices.Clone(s.Branches), s.OriginOnly...) }

// HereBranch 는 현재 브랜치를 반환하며 HEAD가 분리됐거나 브랜치를 찾지 못하면 nil을 반환한다.
func (s *Snapshot) HereBranch() *Branch {
	if s.Here == "" {
		return nil
	}
	return s.Get(s.Here)
}

// Load 는 dir이 속한 저장소의 브랜치, 원격 위치, 기록, 작업 트리를 읽는다.
func Load(ctx context.Context, dir string) (*Snapshot, error) {
	r := Runner{Dir: dir}
	if out, err := r.Out(ctx, "rev-parse", "--is-inside-work-tree"); err != nil || out != "true" {
		return nil, ErrNotRepo
	}
	loc, err := r.Out(ctx, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	top, rest, _ := strings.Cut(loc, "\n")
	common, gd, _ := strings.Cut(rest, "\n")
	s := &Snapshot{Dir: filepath.FromSlash(top), CommonDir: filepath.FromSlash(common), GitDir: filepath.FromSlash(gd)}
	if here, err := r.Out(ctx, "symbolic-ref", "-q", "--short", "HEAD"); err == nil {
		s.Here = here
	}
	if err := s.readRefs(ctx, r); err != nil {
		return nil, err
	}
	if err := s.readRecords(ctx, r); err != nil {
		return nil, err
	}
	// 앞섬·뒤처짐 일괄 비교는 작업 트리를 읽는 동안 함께 실행한다.
	batch := make(chan pairCounts, 1)
	go func(bases []string) { batch <- batchCounts(ctx, r, bases) }(s.baseTips())
	if err := s.readWorktrees(ctx, r); err != nil {
		return nil, err
	}
	s.pc = <-batch
	if err := s.resolveBases(ctx, r); err != nil {
		return nil, err
	}
	if s.Top == "" {
		s.Top = s.Dir
	}
	s.Name = filepath.Base(s.Top)
	if fi, err := os.Stat(filepath.Join(common, "FETCH_HEAD")); err == nil {
		s.FetchedAt = fi.ModTime()
	}
	return s, nil
}

func (s *Snapshot) readRefs(ctx context.Context, r Runner) error {
	out, err := r.Out(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(creatordate:unix)%00%(upstream:track)%00%(*objectname)", "refs/heads", "refs/remotes/origin", "refs/tags")
	if err != nil {
		return err
	}
	var remote []*Branch
	for _, line := range lines(out) {
		f := strings.Split(line, "\x00")
		if len(f) < 5 {
			continue
		}
		sec, _ := strconv.ParseInt(f[2], 10, 64)
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			s.Branches = append(s.Branches, &Branch{Name: name, Tip: f[1], Date: time.Unix(sec, 0), Root: IsRoot(name), Gone: f[3] == "[gone]"})
		} else if name, ok := strings.CutPrefix(f[0], "refs/remotes/origin/"); ok && name != "HEAD" {
			remote = append(remote, &Branch{Name: name, Tip: f[1], Origin: f[1], Date: time.Unix(sec, 0), Root: IsRoot(name), OriginOnly: true})
		} else if name, ok := strings.CutPrefix(f[0], "refs/tags/"); ok {
			s.Tags = append(s.Tags, &Tag{Name: name, Hash: cmp.Or(f[4], f[1]), Date: time.Unix(sec, 0)})
		}
	}
	slices.SortStableFunc(s.Tags, func(x, y *Tag) int { return y.Date.Compare(x.Date) })
	for _, o := range remote {
		if b := s.Get(o.Name); b != nil {
			b.Origin = o.Tip
		} else {
			s.OriginOnly = append(s.OriginOnly, o)
		}
	}
	return nil
}

// configEntries 는 pattern에 맞는 설정을 키와 값으로 읽는다. 맞는 설정이 없으면 빈 목록이다.
func configEntries(ctx context.Context, r Runner, pattern string) ([][2]string, error) {
	out, err := r.raw(ctx, "config", "-z", "--get-regexp", pattern)
	var ge *Error
	if err != nil && (!errors.As(err, &ge) || ge.Code != 1) { // 종료 코드 1은 맞는 설정이 없다는 뜻이다.
		return nil, err
	}
	var kv [][2]string
	for _, ent := range strings.Split(string(out), "\x00") {
		if ent != "" {
			k, v, _ := strings.Cut(ent, "\n")
			kv = append(kv, [2]string{k, v})
		}
	}
	return kv, nil
}

// readRecords 는 gh-merge-base와 설명을 읽는다. 사라진 기준은 비워 두고 resolveBases에서 추정한다.
func (s *Snapshot) readRecords(ctx context.Context, r Runner) error {
	kv, err := configEntries(ctx, r, `^branch\..*\.(gh-merge-base|description)$`)
	if err != nil {
		return err
	}
	for _, e := range kv {
		k, v := e[0], e[1]
		name, ok := strings.CutPrefix(k, "branch.")
		if !ok {
			continue
		}
		if n, ok := strings.CutSuffix(name, ".gh-merge-base"); ok {
			if b := s.Get(n); b != nil && !b.Root && s.Get(v) != nil {
				b.Base, b.Recorded = v, true
			}
		} else if n, ok := strings.CutSuffix(name, ".description"); ok {
			if b := s.Get(n); b != nil {
				b.Desc = strings.TrimRight(v, "\n")
			}
		}
	}
	return nil
}

func (s *Snapshot) readWorktrees(ctx context.Context, r Runner) error {
	out, err := r.Out(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	first := true
	for _, block := range strings.Split(out, "\n\n") {
		w, skip := &Worktree{Main: first}, false
		for _, l := range lines(block) {
			k, v, _ := strings.Cut(l, " ")
			switch k {
			case "worktree":
				w.Path = filepath.FromSlash(v)
			case "branch":
				w.Branch = strings.TrimPrefix(v, "refs/heads/")
			case "bare", "prunable":
				skip = true
			}
		}
		if first {
			s.Top = w.Path
			first = false
		}
		if !skip && w.Path != "" {
			s.Worktrees = append(s.Worktrees, w)
		}
	}
	if err := each(s.Worktrees, func(w *Worktree) error { return w.inspect(ctx) }); err != nil {
		return err
	}
	for _, w := range s.Worktrees {
		if b := s.Get(w.Branch); b != nil {
			b.WT = w
		}
	}
	return nil
}

func (w *Worktree) inspect(ctx context.Context) error {
	r := Runner{Dir: w.Path}
	st, err := r.raw(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return err
	}
	w.Dirty = len(statusEntries(st))
	gd, err := r.Out(ctx, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	for _, f := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if _, err := os.Stat(filepath.Join(gd, f)); err == nil {
			w.Busy = true
		}
		// 리베이스 중에는 HEAD가 분리되므로 옮기는 브랜치의 이름을 읽는다.
		if hn, err := fs.ReadFile(os.DirFS(gd), f+"/head-name"); err == nil && w.Branch == "" {
			w.Branch = strings.TrimPrefix(strings.TrimSpace(string(hn)), "refs/heads/")
		}
	}
	return nil
}

type statusEntry struct{ Line, Orig string }

// statusEntries 는 status --porcelain=v2 -z 출력을 항목별로 나눈다. 이름 변경이면 이전 경로를 Orig에 둔다.
func statusEntries(b []byte) []statusEntry {
	toks := strings.Split(string(b), "\x00")
	var out []statusEntry
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "" || t[0] == '#' || t[0] == '!' {
			continue
		}
		e := statusEntry{Line: t}
		if t[0] == '2' && i+1 < len(toks) {
			i++
			e.Orig = toks[i]
		}
		out = append(out, e)
	}
	return out
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
