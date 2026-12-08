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

// FileChange is one changed file.
type FileChange struct {
	Path, From        string // From: the old path if renamed
	Status            byte   // 'M' 'A' 'D' 'R'
	Add, Del          int
	Binary            bool
	Staged, Untracked bool
}

type DiffLine struct {
	Kind     byte // ' ' '+' '-' '@'
	Old, New int  // 0 = none
	Text     string
}

type FileDiff struct {
	Lines  []DiffLine
	Binary bool
	Total  int  // number of +/- lines
	Cut    bool // only the first DiffLimit lines
}

// DiffLimit is how many diff lines are read per file. Code files commonly run to 1000 lines, so it is set to 1000.
const DiffLimit = 1000

const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitFiles are the files a commit changed relative to its first parent (for a merge, only the incoming changes).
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

// readFiles appends --name-status and --numstat to the base command and matches files with their counts.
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

// numstat reads --numstat -z output into counts per new path. For a rename, "a\tb\t" is followed by the old and new paths separately.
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

// CommitDiff is the content of that file's change in the commit relative to its first parent.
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

// WorktreeFiles are the uncommitted changes in the r.Dir worktree (staged, unstaged, and new files).
func WorktreeFiles(ctx context.Context, r Runner) ([]FileChange, error) {
	st, err := r.raw(ctx, "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var fs []FileChange
	for _, e := range statusEntries(st) {
		switch e.Line[0] {
		case '1', '2':
			n := 9 // 1 XY sub mH mI mW hH hI path
			if e.Line[0] == '2' {
				n = 10 // 2 XY sub mH mI mW hH hI Xscore path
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
				continue // vanished while reading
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

// WorktreeDiff is that file in the r.Dir worktree compared with HEAD. For a new file, the whole content is + lines.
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

// add appends lines, but only counts them once the +/- lines exceed DiffLimit.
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

// ParseDiff turns the unified diff of one file into lines carrying line numbers.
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

// hunkStart reads the two starting line numbers from "@@ -o,n +o,n @@".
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
