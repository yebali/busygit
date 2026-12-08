package ui

import (
	"os"
	"path/filepath"
	"strings"
)

func home(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		if rel, err := filepath.Rel(h, p); err == nil {
			if rel == "." {
				return "~"
			}
			if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "~/" + filepath.ToSlash(rel)
			}
		}
	}
	return p
}
