package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "state.json")
	want := Sizes{Left: 0.3, Tree: 0.5, Diff: 0.25}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(p); got != want {
		t.Fatalf("got %+v", got)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Load(p); got != (Sizes{}) {
		t.Fatalf("broken → %+v", got)
	}
	if got := Load(filepath.Join(t.TempDir(), "none.json")); got != (Sizes{}) {
		t.Fatalf("missing → %+v", got)
	}
}

func TestDirsRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "recent.json")
	want := []string{"/x/b", "/x/a"}
	if err := SaveDirs(p, want); err != nil {
		t.Fatal(err)
	}
	if got := LoadDirs(p); len(got) != 2 || got[0] != "/x/b" || got[1] != "/x/a" {
		t.Fatalf("got %v", got)
	}
	if err := os.WriteFile(p, []byte("[broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadDirs(p); got != nil {
		t.Fatalf("broken → %v", got)
	}
	if got := LoadDirs(filepath.Join(t.TempDir(), "none.json")); got != nil {
		t.Fatalf("missing → %v", got)
	}
}

func TestMapRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "accounts.json")
	if err := SaveMap(p, map[string]string{"https://github.com/o/r.git": "me"}); err != nil {
		t.Fatal(err)
	}
	if got := LoadMap(p); len(got) != 1 || got["https://github.com/o/r.git"] != "me" {
		t.Fatalf("got %v", got)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadMap(p); got != nil {
		t.Fatalf("broken → %v", got)
	}
}
