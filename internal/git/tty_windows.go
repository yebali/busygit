package git

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// noTerminal 은 Git과 SSH가 콘솔을 차지하지 않고 종료하거나 실패하도록 한다.
func noTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(cmd.Env, "GCM_INTERACTIVE=false")
}
