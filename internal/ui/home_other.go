//go:build !windows

package ui

import (
	"os"
	"strings"
)

// home 은 홈 경로만 ~로 줄인다. link/..가 링크의 부모 밖으로 이어질 수 있어 나머지 경로는 유지한다.
func home(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if rest, ok := strings.CutPrefix(p, h); ok && (rest == "" || rest[0] == '/') {
			return "~" + rest
		}
	}
	return p
}
