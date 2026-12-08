package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("BUSYGIT_TEST_ENTRYPOINT") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIEntrypoint(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		args []string
		code int
		text string
	}{
		{"bash", []string{"shell-init", "bash"}, 0, "busygit() {"},
		{"zsh", []string{"shell-init", "zsh"}, 0, "busygit() {"},
		{"powershell", []string{"shell-init", "powershell"}, 0, "function busygit {"},
		{"unknown shell", []string{"shell-init", "unknown"}, 1, "supported shells"},
		{"missing shell", []string{"shell-init"}, 1, "supported shells"},
		{"outside repository", nil, 1, "not a git repository"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(exe, tc.args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "BUSYGIT_TEST_ENTRYPOINT=1", "GIT_CEILING_DIRECTORIES="+dir)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			if err != nil && !errors.As(err, &exit) {
				t.Fatal(err)
			}
			if code := cmd.ProcessState.ExitCode(); code != tc.code {
				t.Fatalf("exit %d, want %d: %s", code, tc.code, stderr.String())
			}
			want, empty := &stdout, &stderr
			if tc.code != 0 {
				want, empty = &stderr, &stdout
			}
			if !strings.Contains(want.String(), tc.text) || empty.Len() != 0 {
				t.Fatalf("stdout %q, stderr %q", stdout.String(), stderr.String())
			}
		})
	}
}

func TestShellInitZsh(t *testing.T) {
	s, err := ShellInit("zsh")
	if err != nil || !strings.Contains(s, "BUSYGIT_CD_FILE") || !strings.HasPrefix(s, "busygit() {") {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := ShellInit("fish"); err == nil {
		t.Fatalf("fish err %v", err)
	}
}
