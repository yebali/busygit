package ui

import (
	"os/exec"
	"strings"
)

func copyToClipboard(text string) error {
	const script = `$ErrorActionPreference = 'Stop'; [Console]::InputEncoding = [Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
