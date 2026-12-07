//go:build unix

package git

import (
	"os/exec"
	"syscall"
)

// noTerminal starts cmd in a session of its own, away from the terminal busygit draws on: ssh and anything else
// that would ask on /dev/tty (passphrase, unknown host key) fails instead of writing over the screen.
func noTerminal(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
