package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPowerShellFollowsWorktree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "한글 [work tree]")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "worktree-marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUSYGIT_TEST_DIR", dir)
	t.Setenv("BUSYGIT_CD_FILE", "previous")
	hook, err := ShellInit("powershell")
	if err != nil {
		t.Fatal(err)
	}
	// 터미널 없이 작업 트리 전환을 검증하도록 실행 파일을 대신한다.
	script := hook + `
$ErrorActionPreference = 'Stop'
function busygit.exe {
  if ($args.Count -ne 1 -or $args[0] -ne 'two words') { throw 'arguments changed' }
  $script:cdFile = $env:BUSYGIT_CD_FILE
  if (-not [IO.File]::Exists($script:cdFile)) { throw 'missing temporary file' }
  [IO.File]::WriteAllText($script:cdFile, $env:BUSYGIT_TEST_DIR)
  $global:LASTEXITCODE = 19
}
busygit 'two words'
if ($LASTEXITCODE -ne 19) { throw 'exit code lost' }
if (-not [IO.File]::Exists([IO.Path]::Combine($PWD.ProviderPath, 'worktree-marker'))) { throw "wrong directory: $PWD" }
if ($env:BUSYGIT_CD_FILE -ne 'previous' -or (Test-Path -LiteralPath $script:cdFile)) { throw 'cleanup failed' }
`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script) //nolint:gosec // G204 테스트에 정의된 PowerShell 함수와 검증 스크립트만 실행한다.
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
