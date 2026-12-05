package main

import (
	"strings"
	"testing"
)

func TestShellInitZsh(t *testing.T) {
	s, err := ShellInit("zsh")
	if err != nil || !strings.Contains(s, "BUSYGIT_CD_FILE") || !strings.HasPrefix(s, "busygit() {") {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := ShellInit("fish"); err == nil || err.Error() != "only zsh is supported" {
		t.Fatalf("fish err %v", err)
	}
}
