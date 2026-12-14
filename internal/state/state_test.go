package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestConfigDirectoryForCurrentOS(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	want := filepath.Join(dir, "busygit", "state.json")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(dir, "Library", "Application Support", "busygit", "state.json")
	}
	if got, err := Path(); got != want || err != nil {
		t.Fatalf("Path = %q, %v; want %q", got, err, want)
	}
	if runtime.GOOS == "linux" {
		t.Setenv("XDG_CONFIG_HOME", "")
		if got, err := Path(); got != filepath.Join(dir, ".config", "busygit", "state.json") || err != nil {
			t.Fatalf("default Linux config path = %q, %v", got, err)
		}
	}
}

func TestStateRoundTrip(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "a", "state.json")
	want := Sizes{Left: 0.3, Tree: 0.5, Diff: 0.25}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(p); got != want {
		t.Fatalf("got %+v", got)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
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
	t.Parallel()
	p := filepath.Join(t.TempDir(), "a", "recent.json")
	want := []string{"/x/b", "/x/a"}
	if err := SaveDirs(p, want); err != nil {
		t.Fatal(err)
	}
	if got := LoadDirs(p); len(got) != 2 || got[0] != "/x/b" || got[1] != "/x/a" {
		t.Fatalf("got %v", got)
	}
	if err := os.WriteFile(p, []byte("[broken"), 0o600); err != nil {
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
	t.Parallel()
	p := filepath.Join(t.TempDir(), "a", "accounts.json")
	if err := SaveMap(p, map[string]string{"https://github.com/o/r.git": "me"}); err != nil {
		t.Fatal(err)
	}
	if got := LoadMap(p); len(got) != 1 || got["https://github.com/o/r.git"] != "me" {
		t.Fatalf("got %v", got)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadMap(p); got != nil {
		t.Fatalf("broken → %v", got)
	}
}

func TestReplacingStateAndFailedRename(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	for _, sizes := range []Sizes{{Left: 0.4, Tree: 0.6}, {Diff: 0.2}} {
		if err := Save(path, sizes); err != nil || Load(path) != sizes {
			t.Fatalf("saving %+v: loaded %+v, err %v", sizes, Load(path), err)
		}
	}
	// 저장 대상에 디렉터리를 두면 임시 파일을 쓴 뒤 이름 변경이 실패한다.
	child := filepath.Join(dir, "recent.json")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveDirs(child, []string{"work"}); err == nil {
		t.Fatal("saving over a directory succeeded")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 || !files[0].IsDir() || Load(path) != (Sizes{Diff: 0.2}) {
		t.Fatalf("failed save left unexpected state: %v, %v", files, err)
	}
}

func TestPetRoundTrip(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "a", "state.json")
	if got := LoadPet(p); got != (Pet{}) {
		t.Fatalf("missing → %+v", got)
	}
	want := Pet{Enabled: true, Kind: "fox", Name: "Bo", Paused: true}
	if err := SavePet(p, want); err != nil {
		t.Fatal(err)
	}
	if got := LoadPet(p); got != want {
		t.Fatalf("got %+v", got)
	}
}

func TestNewStatePermissions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses ACLs")
	}
	dir := filepath.Join(t.TempDir(), "busygit")
	path := filepath.Join(dir, "state.json")
	if err := Save(path, Sizes{}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s permissions = %o, want %o", name, got, want)
		}
	}
}
