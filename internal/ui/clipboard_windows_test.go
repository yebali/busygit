package ui

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// TestDesktopClipboardKeepsCodePage 에서는 복사한 뒤에도 터미널의 입력 코드 페이지가 그대로인지 확인한다.
func TestDesktopClipboardKeepsCodePage(t *testing.T) { //nolint:paralleltest // 콘솔의 코드 페이지를 바꾼다.
	if os.Getenv("BUSYGIT_TEST_DESKTOP_CLIPBOARD") != "1" {
		t.Skip("requires an isolated desktop clipboard")
	}
	old, err := windows.GetConsoleCP()
	if err != nil {
		t.Skipf("requires a console: %v", err)
	}
	t.Cleanup(func() { _ = windows.SetConsoleCP(old) })
	const korean = 949
	if err := windows.SetConsoleCP(korean); err != nil {
		t.Fatal(err)
	}
	if err := copyToClipboard("한글"); err != nil {
		t.Fatal(err)
	}
	if got, err := windows.GetConsoleCP(); err != nil || got != korean {
		t.Fatalf("console input code page = %d, %v after copying, want %d", got, err, korean)
	}
}
