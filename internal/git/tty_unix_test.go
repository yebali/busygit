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

// git (and what it starts, like ssh) runs without busygit's terminal, so nothing it runs can prompt on it.
func TestGitRunsWithoutTerminal(t *testing.T) {
	t.Parallel()
	ttyOf := func(pid string) string {
		out, _ := exec.Command("ps", "-o", "tty=", "-p", pid).Output()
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
