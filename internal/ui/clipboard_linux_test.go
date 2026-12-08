package ui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxClipboard(t *testing.T) {
	for _, tc := range []struct {
		name, wayland, display string
		tools                  []string
		want                   string
	}{
		{"Wayland preferred", "wayland-0", ":0", []string{"wl-copy", "xclip"}, "wl-copy:"},
		{"X11", "", ":0", []string{"xclip"}, "xclip:-selection clipboard"},
		{"xsel fallback", "", ":0", []string{"xsel"}, "xsel:--clipboard --input"},
		{"XWayland fallback", "wayland-0", ":0", []string{"xclip"}, "xclip:-selection clipboard"},
		{"missing tool", "wayland-0", "", nil, ""},
		{"no display", "", "", []string{"wl-copy", "xclip"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			t.Setenv("XDG_SESSION_TYPE", "")
			t.Setenv("DISPLAY", tc.display)
			t.Setenv("COPY_RESULT", filepath.Join(dir, "result"))
			for _, name := range tc.tools {
				const tool = `#!/bin/sh
printf '%s:%s\n' "${0##*/}" "$*" > "$COPY_RESULT"
/bin/cat >> "$COPY_RESULT"
`
				if err := os.WriteFile(filepath.Join(dir, name), []byte(tool), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			const path = "/tmp/한글 [working tree]/$branch"
			err := copyToClipboard(path)
			if tc.want == "" {
				if err == nil {
					t.Fatal("expected a clipboard error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(os.Getenv("COPY_RESULT"))
			if err != nil || string(got) != tc.want+"\n"+path {
				t.Fatalf("clipboard command and text: %q, %v", got, err)
			}
		})
	}
}

func TestClipboardRetriesWhenInstalledHelperFails(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":0")
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	out := filepath.Join(dir, "copied")
	t.Setenv("COPY_RESULT", out)
	for name, script := range map[string]string{
		"wl-copy": "exit 7",
		"xclip":   "/bin/cat > \"$COPY_RESULT\"",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const path = "/작업/linked tree"
	if err := copyToClipboard(path); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != path {
		t.Fatalf("fallback clipboard: %q, %v", got, err)
	}
}
