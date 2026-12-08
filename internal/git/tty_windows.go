package git

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Git and SSH should finish or fail without taking over the TUI's console.
func noTerminal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(cmd.Env, "GCM_INTERACTIVE=false")
}
