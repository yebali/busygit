package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yebali/busygit/internal/gittest"
)

var ctx = context.Background()

func TestOutReturnsStdout(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	out, err := Runner{Dir: r.Dir}.Out(ctx, "rev-parse", "--is-inside-work-tree")
	if err != nil || out != "true" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestOutErrorCarriesStderr(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	_, err := Runner{Dir: r.Dir}.Out(ctx, "switch", "nope")
	var ge *Error
	if !errors.As(err, &ge) || ge.Code == 0 || ge.Stderr == "" {
		t.Fatalf("err=%#v", err)
	}
	if err.Error() != ge.Stderr {
		t.Fatalf("Error()=%q want stderr %q", err.Error(), ge.Stderr)
	}
}

func TestEachStopsAtFirstError(t *testing.T) {
	t.Parallel()
	items := make([]int, 20)
	for i := range items {
		items[i] = i
	}
	var n atomic.Int32
	err := each(items, func(i int) error {
		n.Add(1)
		if i == 5 {
			return fmt.Errorf("bad %d", i)
		}
		return nil
	})
	if err == nil || err.Error() != "bad 5" {
		t.Fatalf("err=%v", err)
	}
	if n.Load() != 20 {
		t.Fatalf("ran %d of 20", n.Load())
	}
}

// TestCancelDoesNotWaitForChildren 에서는 Git이 종료된 뒤 남은 하위 프로세스가 출력 파이프를 잡고 있어도 취소가 끝나는지 확인한다.
func TestCancelDoesNotWaitForChildren(t *testing.T) {
	t.Parallel()
	r := gittest.New(t)
	held := filepath.Join(r.Root, "held") // 가짜 ssh가 만들고, 사라지면 끝난다.
	r.Git("remote", "set-url", "origin", "ssh://git@example.invalid/x.git")
	r.Git("config", "core.sshCommand", fmt.Sprintf("touch '%[1]s'; while test -e '%[1]s'; do sleep 0.1; done; exit 1 #", filepath.ToSlash(held)))
	t.Cleanup(func() { _ = os.Remove(held) })

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Fetch(ctx, Runner{Dir: r.Dir}) }()
	for {
		if _, err := os.Stat(held); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("fetch ended before ssh started: %v", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Fetch() = nil after cancel, want an error")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Fetch() did not end on cancel while its child held the pipe")
	}
}
