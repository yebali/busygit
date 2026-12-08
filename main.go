// busygit is a terminal Git tool that shows a branch tree and commit graph relative to the base.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/ime"
	"github.com/yebali/busygit/internal/state"
	"github.com/yebali/busygit/internal/ui"
)

const unixShellInit = `busygit() {
  local f s d
  f=$(mktemp "${TMPDIR:-/tmp}/busygit.XXXXXXXXXX") || return
  s=0
  BUSYGIT_CD_FILE="$f" command busygit "$@" || s=$?
  if [ -s "$f" ]; then d=$(<"$f"); [ -d "$d" ] && [ "$d" != "$PWD" ] && cd "$d"; fi
  rm -f "$f"
  return $s
}
`

const powershellInit = `function busygit {
  $previous = $env:BUSYGIT_CD_FILE
  $file = [IO.Path]::GetTempFileName()
  try {
    $env:BUSYGIT_CD_FILE = $file
    & busygit.exe @args
    $code = $LASTEXITCODE
    $dir = [IO.File]::ReadAllText($file)
    if ($dir -and (Test-Path -LiteralPath $dir -PathType Container)) {
      Set-Location -LiteralPath $dir
    }
    $global:LASTEXITCODE = $code
  } finally {
    $env:BUSYGIT_CD_FILE = $previous
    [IO.File]::Delete($file)
  }
}
`

// ShellInit is a shell function that makes the terminal follow into the worktree that was switched to on exit.
func ShellInit(shell string) (string, error) {
	switch shell {
	case "bash", "zsh":
		return unixShellInit, nil
	case "powershell":
		return powershellInit, nil
	default:
		return "", errors.New("supported shells: bash, zsh, powershell")
	}
}

// Bubble Tea runs Update on the goroutine that called Run. Locking main to the main thread lets the IME API be called from the main thread.
func init() { runtime.LockOSThread() }

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "shell-init" {
		sh := ""
		if len(os.Args) > 2 {
			sh = os.Args[2]
		}
		s, err := ShellInit(sh)
		if err != nil {
			fail(err)
		}
		fmt.Print(s)
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	sp, _ := state.Path() // if not found, don't save sizes
	m, err := ui.New(cwd, sp)
	if errors.Is(err, git.ErrNotRepo) {
		fail(errors.New("not a git repository"))
	}
	if err != nil {
		fail(err)
	}
	// Keep the IME on English while running, and restore the original IME however it exits.
	ime.Save()
	ime.ToASCII()
	defer ime.Restore()
	defer func() {
		if r := recover(); r != nil {
			ime.Restore()
			panic(r)
		}
	}()
	p := tea.NewProgram(m)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		s := <-sig
		ime.Restore()
		if s == syscall.SIGHUP { // SIGINT and SIGTERM are caught by Bubble Tea, which exits. If the terminal closes, exit ourselves
			p.Kill()
		}
	}()
	_, err = p.Run()
	ime.Restore() // fail's os.Exit skips defers
	if errors.Is(err, tea.ErrProgramKilled) {
		os.Exit(1)
	}
	if err != nil {
		fail(err)
	}
	if f := os.Getenv("BUSYGIT_CD_FILE"); f != "" && m.CdTarget() != "" {
		if err := os.WriteFile(f, []byte(m.CdTarget()), 0o600); err != nil {
			fail(err)
		}
	}
}
