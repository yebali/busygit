package git

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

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
