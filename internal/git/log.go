package git

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Commit struct {
	Hash    string
	Parents []string
	Author  string
	When    time.Time // commit time (%ct): same clock as date order, so rebased commits also read in order
	Subject string
	WIP     string // for a ◌ row, the branch name; Hash is "~"+name
}

// FirstBatch is the number of lines read before the first screen. The rest is read on after the screen is up.
const FirstBatch = 2000

// LogReader reads a running git log, split line by line.
type LogReader struct {
	cmd    *exec.Cmd
	out    io.ReadCloser
	sc     *bufio.Scanner
	errb   bytes.Buffer
	cancel context.CancelFunc
	done   bool
}

// StartLog starts reading the history reachable from all local branches and origin branches, in date order (children always above parents, most recent first within that).
func StartLog(ctx context.Context, r Runner) (*LogReader, error) {
	ctx, cancel := context.WithCancel(ctx)
	l := &LogReader{cancel: cancel}
	l.cmd = r.cmd(ctx, "log", "--branches", "--remotes=origin", "--date-order", "--format=%H%x1f%P%x1f%an%x1f%ct%x1f%s")
	l.cmd.Stderr = &l.errb
	out, err := l.cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := l.cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	l.out = out
	l.sc = bufio.NewScanner(out)
	l.sc.Buffer(make([]byte, 64*1024), 1<<20)
	return l, nil
}

// Next reads up to n more lines. The bool reports whether everything has been read.
func (l *LogReader) Next(n int) ([]Commit, bool, error) {
	if l.done {
		return nil, true, nil
	}
	var cs []Commit
	for len(cs) < n && l.sc.Scan() {
		f := strings.SplitN(l.sc.Text(), "\x1f", 5)
		if len(f) < 5 {
			continue
		}
		sec, _ := strconv.ParseInt(f[3], 10, 64)
		cs = append(cs, Commit{Hash: f[0], Parents: strings.Fields(f[1]), Author: f[2], When: time.Unix(sec, 0), Subject: f[4]})
	}
	if len(cs) == n {
		return cs, false, nil
	}
	l.done = true
	if err := l.sc.Err(); err != nil {
		l.Close()
		return cs, true, err
	}
	if err := l.cmd.Wait(); err != nil {
		if msg := strings.TrimSpace(l.errb.String()); msg != "" {
			return cs, true, &Error{Args: l.cmd.Args[1:], Stderr: msg, Code: l.cmd.ProcessState.ExitCode()}
		}
		return cs, true, err
	}
	l.cancel()
	return cs, true, nil
}

// Close stops git log even if it was not read to the end. Closing a reader that was fully read (and is nil) is also fine.
func (l *LogReader) Close() {
	if l == nil {
		return
	}
	l.cancel()
	if !l.done {
		l.done = true
		l.out.Close()
		_ = l.cmd.Wait()
	}
}

// WithWIP puts a ◌ row right above the tip commit row for every worktree branch that has uncommitted changes.
// Existing ◌ rows are removed and re-inserted, so it can be called again each time history is appended.
func WithWIP(cs []Commit, s *Snapshot) []Commit {
	wip := map[string][]Commit{}
	for _, b := range s.Branches {
		if b.WT != nil && b.WT.Dirty > 0 {
			files := fmt.Sprintf("%d files", b.WT.Dirty)
			if b.WT.Dirty == 1 {
				files = "1 file"
			}
			wip[b.Tip] = append(wip[b.Tip], Commit{Hash: "~" + b.Name, Parents: []string{b.Tip}, WIP: b.Name, Subject: "Uncommitted changes · " + files})
		}
	}
	out := make([]Commit, 0, len(cs)+len(wip))
	for _, c := range cs {
		if c.WIP != "" {
			continue
		}
		out = append(out, wip[c.Hash]...)
		out = append(out, c)
	}
	return out
}
