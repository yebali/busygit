//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestUnixShellFollowsWorktree(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			sh, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s unavailable", shell)
			}
			dir := t.TempDir()
			target := filepath.Join(dir, "한글 [work tree]")
			if err := os.Mkdir(target, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", target)
			t.Setenv("TARGET_DIR", target)
			t.Setenv("BUSYGIT_CD_FILE", "previous")
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			const standIn = `#!/bin/sh
[ "$#" -eq 1 ] && [ "$1" = 'two words' ] || exit 2
printf '%s' "$TARGET_DIR" > "$BUSYGIT_CD_FILE" || exit 3
printf '%s' "$BUSYGIT_CD_FILE" > "$TARGET_DIR/used"
exit 19
`
			if err := os.WriteFile(filepath.Join(dir, "busygit"), []byte(standIn), 0o755); err != nil {
				t.Fatal(err)
			}
			hook, err := ShellInit(shell)
			if err != nil {
				t.Fatal(err)
			}
			const check = `
busygit 'two words'
rc=$?
[ "$rc" -eq 19 ] && [ "$PWD" = "$TARGET_DIR" ] && [ "$BUSYGIT_CD_FILE" = previous ] && [ ! -e "$(cat used)" ]
`
			if out, err := exec.Command(sh, "-c", hook+check).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", shell, err, out)
			}
		})
	}
}
