//go:build !windows

package ui

import (
	"os"
	"strings"
)

// Preserve the suffix verbatim: link/.. can lead outside the link's parent.
func home(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if rest, ok := strings.CutPrefix(p, h); ok && (rest == "" || rest[0] == '/') {
			return "~" + rest
		}
	}
	return p
}
