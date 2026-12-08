//go:build !windows

package ui

import "testing"

func TestHomePreservesPathSuffix(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	for path, want := range map[string]string{
		"/Users/me":                  "~",
		"/Users/me/":                 "~/",
		"/Users/me/work":             "~/work",
		"/Users/me/link/../repo":     "~/link/../repo",
		"/Users/me/links//project/":  "~/links//project/",
		"/Users/me-backup/link/../x": "/Users/me-backup/link/../x",
	} {
		if got := home(path); got != want {
			t.Errorf("home(%q) = %q, want %q", path, got, want)
		}
	}
}
