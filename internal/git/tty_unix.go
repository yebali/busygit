//go:build unix

package git

import (
	"os/exec"
	"syscall"
)

// noTerminal 은 별도 세션에서 cmd를 시작한다. SSH 등이 /dev/tty로 암호나 호스트 키 확인을 요청해 화면을 덮지 못하도록 한다.
func noTerminal(cmd *exec.Cmd, _ bool) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
