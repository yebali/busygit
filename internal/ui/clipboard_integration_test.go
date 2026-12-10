package ui

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// Opt in only on a disposable desktop: this exercises the real clipboard.
func TestDesktopClipboardRoundTrip(t *testing.T) {
	t.Parallel()
	if os.Getenv("BUSYGIT_TEST_DESKTOP_CLIPBOARD") != "1" {
		t.Skip("requires an isolated desktop clipboard")
	}
	const path = "작업 [work tree]/$feature & 100%"
	var read *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland" {
			read = exec.Command("wl-paste", "--no-newline")
		} else {
			read = exec.Command("xclip", "-selection", "clipboard", "-out")
		}
	case "darwin":
		read = exec.Command("pbpaste")
	case "windows":
		read = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command",
			`$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); [Console]::Write((Get-Clipboard -Raw))`)
	default:
		t.Skip("no desktop clipboard test on this OS")
	}
	if err := copyToClipboard(path); err != nil {
		t.Fatal(err)
	}
	if got, err := read.CombinedOutput(); err != nil || string(got) != path {
		t.Fatalf("clipboard returned %q, %v", got, err)
	}
}
