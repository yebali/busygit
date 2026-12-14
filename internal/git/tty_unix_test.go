//go:build unix

package git

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// TestGitRunsWithoutTerminal 에서는 Git과 하위 프로세스에 프로그램의 터미널이 연결되지 않는지 확인한다.
func TestGitRunsWithoutTerminal(t *testing.T) {
	t.Parallel()
	ttyOf := func(pid string) string {
		out, _ := exec.Command("ps", "-o", "tty=", "-p", pid).Output() //nolint:gosec // G204 현재 테스트 프로세스의 숫자 PID만 넘긴다.
		return strings.TrimSpace(string(out))
	}
	if own := ttyOf(strconv.Itoa(os.Getpid())); own == "" || strings.Contains(own, "?") {
		t.Skip("the test itself runs without a terminal")
	}
	r := mainDevelop(t)
	out, err := Runner{Dir: r.Dir}.Out(context.Background(), "-c", "alias.tty=!ps -o tty= -p $$", "tty")
	if err != nil || !strings.Contains(out, "?") {
		t.Fatalf("git's child has terminal %q (%v)", out, err)
	}
}
