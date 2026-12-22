// Package git 은 Git 명령을 실행해 저장소를 읽고 변경한다.
package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Runner 는 Dir에서 Git을 실행한다. WithAccount가 만든 실행기는 지정한 gh 계정으로 원격에 접근한다.
type Runner struct {
	Dir string
	as  *account
	ssh bool // ssh일 수 있는 원격에 접근한다.
}

// Error 는 실패한 Git 명령의 정보다. Error()는 알림에 표시할 원문을 반환한다.
type Error struct {
	Args   []string
	Stderr string
	Code   int
}

func (e *Error) Error() string { return e.Stderr }

// Out 은 표준 출력에서 끝의 줄바꿈만 제거한다.
func (r Runner) Out(ctx context.Context, args ...string) (string, error) {
	b, err := r.raw(ctx, args...)
	return strings.TrimRight(string(b), "\n"), err
}

// pipeDelay 는 Git이 끝난 뒤 하위 프로세스가 잡고 있는 출력 파이프를 기다리는 시간이다.
const pipeDelay = 2 * time.Second

// cmd 는 터미널 입력 없이 Dir에서 Git을 실행하도록 설정한다. gh 계정이 주어지면 해당 인증 정보만 쓴다.
func (r Runner) cmd(ctx context.Context, args ...string) *exec.Cmd {
	if r.as != nil {
		args = append([]string{"-c", "credential.helper=", "-c", "credential.helper=" + tokenHelper}, args...)
	}
	// Windows의 Git은 이 설정이 없으면 260자를 넘는 경로를 읽거나 지우지 못한다. 다른 OS에서는 무시된다.
	args = append([]string{"-c", "core.longpaths=true"}, args...)
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204 실행 파일은 git으로 고정하고 인자는 셸을 거치지 않는다.
	cmd.Dir = r.Dir
	// 비밀번호 요청이 화면과 키 입력을 가로채지 않도록 한다. authErr와 UI에 맞춰 메시지는 영어로 고정한다.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	noTerminal(cmd, r.ssh)
	// 취소하면 Git만 종료되므로 남은 ssh 등이 파이프를 잡고 있어도 끝낸다.
	cmd.WaitDelay = pipeDelay
	if r.as != nil {
		cmd.Env = append(cmd.Env, "BUSYGIT_GH_USER="+r.as.login, "BUSYGIT_GH_TOKEN="+r.as.token)
	}
	return cmd
}

// raw 는 -z 출력처럼 마지막 문자도 의미가 있을 때 표준 출력을 그대로 반환한다.
func (r Runner) raw(ctx context.Context, args ...string) ([]byte, error) {
	cmd := r.cmd(ctx, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	// ErrWaitDelay는 Git이 성공한 뒤 하위 프로세스가 파이프를 닫지 않았다는 뜻이라 실패가 아니다.
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, err
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = "git " + strings.Join(args, " ") + ": " + err.Error()
		}
		return out.Bytes(), &Error{Args: args, Stderr: msg, Code: ee.ExitCode()}
	}
	return out.Bytes(), nil
}

// each 는 최대 8개씩 동시에 처리한 뒤 모든 작업이 끝나면 첫 오류를 반환한다.
func each[T any](items []T, fn func(T) error) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		sem   = make(chan struct{}, 8)
	)
	for _, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := fn(it); err != nil {
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return first
}
