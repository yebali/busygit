package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	t.Parallel()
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
			t.Parallel()
			cmd := exec.Command(exe, tc.args...) //nolint:gosec // G204 현재 테스트 바이너리와 표에 정의한 인자만 사용한다.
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
	t.Parallel()
	s, err := ShellInit("zsh")
	if err != nil || !strings.Contains(s, "BUSYGIT_CD_FILE") || !strings.HasPrefix(s, "busygit() {") {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := ShellInit("fish"); err == nil {
		t.Fatalf("fish err %v", err)
	}
}

func TestWriteCDTarget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "cd")
	if err := os.WriteFile(path, []byte(strings.Repeat("old", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "한글 [work tree]")
	if err := writeCDTarget(path, target); err != nil {
		t.Fatal(err)
	}
	if got, err := fs.ReadFile(os.DirFS(dir), "cd"); err != nil || string(got) != target {
		t.Fatalf("worktree path = %q, %v", got, err)
	}
}

func TestWriteCDTargetRequiresExistingFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if err := writeCDTarget(missing, "worktree"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file error = %v", err)
	}
	if _, err := os.Lstat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unexpected file creation, lstat error = %v", err)
	}
	if err := writeCDTarget(dir, "worktree"); err == nil {
		t.Fatal("accepted a directory")
	}
}

func TestWriteCDTargetRejectsSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "original"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "cd")
	if err := os.Symlink("original", link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create symlinks: %v", err)
		}
		t.Fatal(err)
	}
	if err := writeCDTarget(link, "worktree"); err == nil {
		t.Fatal("accepted a symbolic link")
	}
	if got, err := fs.ReadFile(os.DirFS(dir), "original"); err != nil || string(got) != "keep" {
		t.Fatalf("symlink target = %q, %v", got, err)
	}
}
