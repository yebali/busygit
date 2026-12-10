// Package git runs git commands to read and change the repository (git commands instead of a library).
package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// Runner runs git in Dir. One made by WithAccount reaches the remote as a gh account instead of the configured credentials.
type Runner struct {
	Dir string
	as  *account
}

// Error is a failed git command. Error() is git's own message verbatim, so it shows up unchanged in notifications.
type Error struct {
	Args   []string
	Stderr string
	Code   int
}

func (e *Error) Error() string { return e.Stderr }

// Out returns stdout with only the trailing newline trimmed.
func (r Runner) Out(ctx context.Context, args ...string) (string, error) {
	b, err := r.raw(ctx, args...)
	return strings.TrimRight(string(b), "\n"), err
}

// cmd is git in Dir that fails rather than prompts; run as a gh account, its credentials come from that account alone.
func (r Runner) cmd(ctx context.Context, args ...string) *exec.Cmd {
	if r.as != nil {
		args = append([]string{"-c", "credential.helper=", "-c", "credential.helper=" + tokenHelper}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.Dir
	// fail rather than ask for a password on the terminal (so it neither covers the screen nor steals keys);
	// LC_ALL=C keeps git's messages in English, the language of the UI and of the text authErr matches
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	noTerminal(cmd)
	if r.as != nil {
		cmd.Env = append(cmd.Env, "BUSYGIT_GH_USER="+r.as.login, "BUSYGIT_GH_TOKEN="+r.as.token)
	}
	return cmd
}

// raw returns stdout as is (when trailing characters carry meaning, as in -z output).
func (r Runner) raw(ctx context.Context, args ...string) ([]byte, error) {
	cmd := r.cmd(ctx, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, err
		}
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = "git " + strings.Join(args, " ") + ": " + err.Error()
		}
		return out.Bytes(), &Error{Args: args, Stderr: msg, Code: ee.ExitCode()}
	}
	return out.Bytes(), nil
}

// each runs fn on up to 8 items at once and returns the first error when all are done.
func each[T any](items []T, fn func(T) error) error {
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
		sem   = make(chan struct{}, 8)
	)
	for _, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := fn(it); err != nil {
				mu.Lock()
				if first == nil {
					first = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return first
}
