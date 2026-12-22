package ui

import (
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func copyToClipboard(text string) error {
	const script = `$ErrorActionPreference = 'Stop'; [Console]::InputEncoding = [Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	// 콘솔을 공유하면 InputEncoding이 터미널의 입력 코드 페이지를 UTF-8로 바꾼 채 남겨 종료 후 한글 입력이 깨질 수 있다.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
