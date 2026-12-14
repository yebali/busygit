package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FileChange 는 변경된 파일 하나를 나타낸다.
type FileChange struct {
	Path, From        string // 이름 변경 전 경로
	Status            byte   // 변경 종류는 'M', 'A', 'D', 'R' 중 하나다.
	Add, Del          int
	Binary            bool
	Staged, Untracked bool
}

// DiffLine 은 변경 줄의 종류와 변경 전후 줄 번호, 내용을 담는다.
type DiffLine struct {
	Kind     byte // ' ' '+' '-' '@'
	Old, New int  // 해당 줄이 없으면 0
	Text     string
}

// FileDiff 는 파일 하나의 변경 내용과 표시가 잘렸는지를 담는다.
type FileDiff struct {
	Lines  []DiffLine
	Binary bool
	Total  int  // 추가·삭제된 줄 수
	Cut    bool // 처음 DiffLimit줄만 포함
}

// DiffLimit 은 파일마다 읽을 변경 줄 수의 상한이다.
const DiffLimit = 1000

const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitFiles 는 첫 부모와 비교한 변경 파일을 반환한다. 병합에서는 들어온 변경만 포함한다.
func CommitFiles(ctx context.Context, r Runner, hash string) ([]FileChange, error) {
	ps, err := r.Out(ctx, "rev-list", "--parents", "-n1", hash)
	if err != nil {
		return nil, err
	}
	var base []string
	if len(strings.Fields(ps)) > 1 {
		base = []string{"diff", "--no-color", "--no-ext-diff", "-M", hash + "^1", hash}
	} else {
		base = []string{"diff-tree", "--no-color", "--no-ext-diff", "--root", "-r", "-M", "--no-commit-id", hash}
	}
	return readFiles(ctx, r, base)
}

// readFiles 는 기본 명령에 --name-status와 --numstat를 각각 붙여 파일별 변경량을 연결한다.
func readFiles(ctx context.Context, r Runner, base []string) ([]FileChange, error) {
	ns, err := r.raw(ctx, append(slicesClone(base), "--name-status", "-z")...)
	if err != nil {
		return nil, err
	}
	var fs []FileChange
	toks := strings.Split(string(ns), "\x00")
	for i := 0; i+1 < len(toks); i++ {
		st := toks[i]
		if st == "" {
			continue
		}
		f := FileChange{Status: st[0]}
		if f.Status == 'R' || f.Status == 'C' {
			if i+2 >= len(toks) {
				break
			}
			f.From, f.Path = toks[i+1], toks[i+2]
			f.Status = 'R'
			i += 2
		} else {
			f.Path = toks[i+1]
			i++
		}
		if f.Status == 'T' {
			f.Status = 'M'
		}
		fs = append(fs, f)
	}
	nums, err := numstat(ctx, r, append(slicesClone(base), "--numstat", "-z"))
	if err != nil {
		return nil, err
	}
	for i := range fs {
		if n, ok := nums[fs[i].Path]; ok {
			fs[i].Add, fs[i].Del, fs[i].Binary = n.add, n.del, n.bin
		}
	}
	return fs, nil
}

type count struct {
	add, del int
	bin      bool
}

// numstat 는 --numstat -z 출력을 새 경로별로 집계한다. 이름 변경 시 두 수치 뒤에 이전 경로와 새 경로가 따로 온다.
func numstat(ctx context.Context, r Runner, args []string) (map[string]count, error) {
	b, err := r.raw(ctx, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]count{}
	toks := strings.Split(string(b), "\x00")
	for i := 0; i < len(toks); i++ {
		f := strings.SplitN(toks[i], "\t", 3)
		if len(f) < 3 {
			continue
		}
		c := count{bin: f[0] == "-"}
		c.add, _ = strconv.Atoi(f[0])
		c.del, _ = strconv.Atoi(f[1])
		path := f[2]
		if path == "" && i+2 < len(toks) {
			path = toks[i+2]
			i += 2
		}
		out[path] = c
	}
	return out, nil
}

func slicesClone(s []string) []string { return append([]string(nil), s...) }

// CommitDiff 는 해당 파일을 커밋의 첫 부모와 비교한 결과를 반환한다.
func CommitDiff(ctx context.Context, r Runner, hash string, f FileChange) (FileDiff, error) {
	ps, err := r.Out(ctx, "rev-list", "--parents", "-n1", hash)
	if err != nil {
		return FileDiff{}, err
	}
	from := emptyTree
	if len(strings.Fields(ps)) > 1 {
		from = hash + "^1"
	}
	return pathDiff(ctx, r, []string{"diff", "--no-color", "--no-ext-diff", "-M", from, hash}, f)
}

func pathDiff(ctx context.Context, r Runner, base []string, f FileChange) (FileDiff, error) {
	args := append([]string{"--literal-pathspecs"}, base...)
	args = append(args, "--")
	if f.From != "" {
		args = append(args, f.From)
	}
	out, err := r.Out(ctx, append(args, f.Path)...)
	if err != nil {
		return FileDiff{}, err
	}
	return ParseDiff(out), nil
}

// WorktreeFiles 는 r.Dir에서 스테이징 전후의 변경과 새 파일을 반환한다.
func WorktreeFiles(ctx context.Context, r Runner) ([]FileChange, error) {
	st, err := r.raw(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	fs := worktreeChanges(st)
	head := "HEAD"
	if _, err := r.Out(ctx, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		head = emptyTree
	}
	nums, err := numstat(ctx, r, []string{"diff", "--no-color", "--no-ext-diff", head, "-M", "--numstat", "-z"})
	if err != nil {
		return nil, err
	}
	for i := range fs {
		f := &fs[i]
		if f.Untracked {
			b, err := os.ReadFile(filepath.Join(r.Dir, f.Path))
			if err != nil {
				continue // 읽는 도중 사라진 파일
			}
			f.Binary = isBinary(b)
			if !f.Binary {
				f.Add = len(splitLines(string(b)))
			}
			continue
		}
		if n, ok := nums[f.Path]; ok {
			f.Add, f.Del, f.Binary = n.add, n.del, n.bin
		}
	}
	return fs, nil
}

func isBinary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// WorktreeDiff 는 작업 트리의 파일을 HEAD와 비교한다. 새 파일은 모든 줄을 추가로 표시한다.
func WorktreeDiff(ctx context.Context, r Runner, f FileChange) (FileDiff, error) {
	if f.Untracked {
		b, err := os.ReadFile(filepath.Join(r.Dir, f.Path))
		if errors.Is(err, os.ErrNotExist) {
			return FileDiff{}, nil
		}
		if err != nil {
			return FileDiff{}, err
		}
		if isBinary(b) {
			return FileDiff{Binary: true}, nil
		}
		var d FileDiff
		for i, s := range splitLines(string(b)) {
			d.add(DiffLine{Kind: '+', New: i + 1, Text: s})
		}
		return d, nil
	}
	head := "HEAD"
	if _, err := r.Out(ctx, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		head = emptyTree
	}
	return pathDiff(ctx, r, []string{"diff", "--no-color", "--no-ext-diff", "-M", head}, f)
}

// add 는 추가·삭제 줄이 DiffLimit을 넘으면 줄 수만 센다.
func (d *FileDiff) add(l DiffLine) {
	if l.Kind == '+' || l.Kind == '-' {
		d.Total++
		if d.Total > DiffLimit {
			d.Cut = true
			return
		}
	} else if d.Cut {
		return
	}
	d.Lines = append(d.Lines, l)
}

// ParseDiff 는 파일 하나의 통합 diff를 줄 번호가 붙은 행으로 변환한다.
func ParseDiff(patch string) FileDiff {
	var d FileDiff
	old, nw, in := 0, 0, false
	for _, s := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(s, "@@"):
			in = true
			old, nw = hunkStart(s)
			d.add(DiffLine{Kind: '@', Text: s})
		case !in:
			if strings.HasPrefix(s, "Binary files ") || strings.HasPrefix(s, "GIT binary patch") {
				d.Binary = true
			}
		case s == "" || s[0] == '\\':
		case s[0] == ' ':
			d.add(DiffLine{Kind: ' ', Old: old, New: nw, Text: s[1:]})
			old++
			nw++
		case s[0] == '+':
			d.add(DiffLine{Kind: '+', New: nw, Text: s[1:]})
			nw++
		case s[0] == '-':
			d.add(DiffLine{Kind: '-', Old: old, Text: s[1:]})
			old++
		case strings.HasPrefix(s, "diff --git"):
			in = false
		}
	}
	return d
}

// hunkStart 는 구간 헤더에서 변경 전후 시작 줄 번호를 읽는다.
func hunkStart(s string) (int, int) {
	f := strings.Fields(s)
	if len(f) < 3 {
		return 0, 0
	}
	num := func(t string) int {
		t = strings.TrimLeft(t, "-+")
		t, _, _ = strings.Cut(t, ",")
		n, _ := strconv.Atoi(t)
		return n
	}
	return num(f[1]), num(f[2])
}

func worktreeChanges(st []byte) []FileChange {
	var fs []FileChange
	for _, e := range statusEntries(st) {
		switch e.Line[0] {
		case '1', '2':
			n := 9 // 일반 변경 형식 1 XY sub mH mI mW hH hI path
			if e.Line[0] == '2' {
				n = 10 // 이름 변경 형식 2 XY sub mH mI mW hH hI Xscore path
			}
			f := strings.SplitN(e.Line, " ", n)
			if len(f) < n {
				continue
			}
			x, y := f[1][0], f[1][1]
			c := FileChange{Path: f[n-1], From: e.Orig, Staged: x != '.', Status: y}
			if c.Staged {
				c.Status = x
			}
			switch c.Status {
			case 'T':
				c.Status = 'M'
			case 'C':
				c.Status = 'R'
			}
			fs = append(fs, c)
		case '?':
			fs = append(fs, FileChange{Path: e.Line[2:], Status: 'A', Untracked: true})
		case 'u':
			f := strings.SplitN(e.Line, " ", 11)
			if len(f) == 11 {
				fs = append(fs, FileChange{Path: f[10], Status: 'M'})
			}
		}
	}
	return fs
}
