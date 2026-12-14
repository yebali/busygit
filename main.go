// busygit 은 기준 브랜치에 대한 브랜치 트리와 커밋 그래프를 표시하는 터미널 Git 도구다.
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

// ShellInit 은 종료할 때 전환한 작업 트리로 터미널을 이동시키는 셸 함수를 반환한다.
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

// init 은 Run을 호출한 고루틴에서 Update가 실행되므로 입력기 API를 메인 스레드에서 호출하도록 고정한다.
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
	sp, _ := state.Path() // 경로를 찾지 못하면 크기를 저장하지 않는다.
	m, err := ui.New(cwd, sp)
	if errors.Is(err, git.ErrNotRepo) {
		fail(errors.New("not a git repository"))
	}
	if err != nil {
		fail(err)
	}
	// 실행 중에는 영문 입력을 유지하고 종료 경로와 무관하게 원래 입력기를 복원한다.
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
		if s == syscall.SIGHUP { // SIGINT와 SIGTERM은 Bubble Tea가 처리한다. 터미널이 닫히면 직접 종료한다.
			p.Kill()
		}
	}()
	_, err = p.Run()
	ime.Restore() // fail의 os.Exit은 지연 호출을 건너뛴다.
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
