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

// Commit 은 커밋 한 건이나 미커밋 변경을 표시하는 행이다.
type Commit struct {
	Hash    string
	Parents []string
	Author  string
	When    time.Time // 날짜 정렬과 같은 커밋 시각(%ct)을 써서 리베이스 후에도 순서를 맞춘다.
	Subject string
	WIP     string // 미커밋 행의 브랜치명이며 Hash는 "~"+이름
}

// FirstBatch 는 첫 화면 전에 읽는 줄 수다. 나머지는 화면을 띄운 뒤 읽는다.
const FirstBatch = 2000

// LogReader 는 실행 중인 git log의 출력을 줄 단위로 읽는다.
type LogReader struct {
	cmd    *exec.Cmd
	out    io.ReadCloser
	sc     *bufio.Scanner
	errb   bytes.Buffer
	cancel context.CancelFunc
	done   bool
}

// StartLog 는 로컬과 origin 브랜치에서 도달 가능한 커밋을 자식이 부모보다 먼저 오도록 최신순으로 읽기 시작한다.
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

// Next 는 최대 n줄을 더 읽고 모두 읽었는지를 함께 반환한다.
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

// Close 는 다 읽기 전에도 git log를 중단한다. 이미 다 읽었거나 수신자가 nil이어도 된다.
func (l *LogReader) Close() {
	if l == nil {
		return
	}
	l.cancel()
	if !l.done {
		l.done = true
		_ = l.out.Close() // 취소로 이미 닫힌 파이프의 오류는 무시한다.
		_ = l.cmd.Wait()
	}
}

// WithWIP 는 변경이 있는 작업 트리의 끝 커밋 위에 ◌ 행을 넣는다. 기존 행은 제거하고 다시 넣으므로 이력을 추가할 때마다 호출할 수 있다.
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
