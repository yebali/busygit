package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func copyToClipboard(text string) error {
	var commands [][]string
	if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland" {
		commands = append(commands, []string{"wl-copy"})
	}
	if os.Getenv("DISPLAY") != "" {
		commands = append(commands, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
	}
	if len(commands) == 0 {
		return errors.New("copying requires a Wayland or X11 display")
	}
	var failures []error
	for _, args := range commands {
		path, err := exec.LookPath(args[0])
		if errors.Is(err, exec.ErrNotFound) {
			continue
		}
		if err == nil {
			cmd := exec.Command(path, args[1:]...) //nolint:gosec // G204 고정 목록의 도구만 실행하며 복사할 내용은 표준 입력으로 전달한다.
			cmd.Stdin = strings.NewReader(text)
			err = cmd.Run()
		}
		if err == nil {
			return nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", args[0], err))
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	return errors.New("install wl-clipboard for Wayland or xclip/xsel for X11 to copy to the clipboard")
}
