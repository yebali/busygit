//go:build !unix

package git

import "os/exec"

func noTerminal(*exec.Cmd) {}
