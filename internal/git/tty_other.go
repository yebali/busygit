//go:build !unix && !windows

package git

import "os/exec"

func noTerminal(*exec.Cmd, bool) {}
