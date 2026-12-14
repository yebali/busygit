package ui

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/state"
)

func renamePet(t *testing.T, dir, name string) {
	t.Helper()
	file := filepath.Join(dir, "pet.json")
	b, err := fs.ReadFile(os.DirFS(dir), "pet.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	fields["name"] = name
	if b, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func folderNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestPetImportCopiesPacksThatOutliveTheirSource(t *testing.T) {
	t.Parallel()
	src := filepath.Join(t.TempDir(), "my pets")
	installTestPack(t, filepath.Join(src, "fox"), "Fox")
	installTestPack(t, filepath.Join(src, "owl"), "Owl")
	if err := os.WriteFile(filepath.Join(src, "fox", "notes.txt"), []byte("draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTestPet(t, filepath.Join(src, "broken"), "{")
	if err := os.MkdirAll(filepath.Join(src, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "pets")

	res := importPets(dir, []string{src})
	if res.err != nil || !slices.Equal(res.ids, []string{"fox", "owl"}) || len(res.issues) != 1 || !strings.HasPrefix(res.issues[0], "broken: ") {
		t.Fatalf("import: %+v", res)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	if names := folderNames(t, dir); !slices.Equal(names, []string{"fox", "owl"}) {
		t.Fatalf("pets folder holds %v", names)
	}
	if _, err := os.Stat(filepath.Join(dir, "fox", "notes.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("copied a file the manifest does not name")
	}
	checkImportedClips(t, dir)
}

func TestPetImportUsesManifestIDAndReplaces(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "pets")
	made := filepath.Join(t.TempDir(), "fox")
	installTestPack(t, made, "Fox")
	src := filepath.Join(filepath.Dir(made), "Fox v2 (final)")
	if err := os.Rename(made, src); err != nil {
		t.Fatal(err)
	}
	if res := importPets(dir, []string{filepath.Join(src, "pet.json")}); res.err != nil || !slices.Equal(res.ids, []string{"fox"}) {
		t.Fatalf("import by pet.json: %+v", res)
	}

	renamePet(t, src, "Fox Two")
	if res := importPets(dir, []string{src}); res.err != nil {
		t.Fatal(res.err)
	}
	packs, _ := discoverPets(dir)
	if packs[1].name != "Fox Two" || !slices.Equal(folderNames(t, dir), []string{"fox"}) {
		t.Fatalf("reimport: %+v in %v", packs[1], folderNames(t, dir))
	}
	checkFailedReplacement(t, dir, src)
}

func TestPetImportRejects(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "pets")
	base := t.TempDir()
	installTestPack(t, filepath.Join(base, "cat"), "Not a cat")
	if err := os.MkdirAll(filepath.Join(base, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestPet(t, filepath.Join(base, "bad-id"), `{"id":"Bad ID"}`)
	writeTestPet(t, filepath.Join(base, "short"), `{"schemaVersion":2,"id":"short","name":"Short","animations":{}}`)
	for name, want := range map[string]string{
		"cat":     "cat is a built-in pet ID",
		"empty":   "no pet pack in",
		"missing": "no folder at",
		"bad-id":  `invalid pack ID "Bad ID"`,
		"short":   "missing required animations",
	} {
		res := importPets(dir, []string{filepath.Join(base, name)})
		if res.err == nil || !strings.Contains(res.err.Error(), want) || len(res.ids) != 0 {
			t.Errorf("%s: %+v, want %q", name, res, want)
		}
	}
	if _, err := os.Stat(dir); err == nil && len(folderNames(t, dir)) != 0 {
		t.Fatalf("failed imports left %v", folderNames(t, dir))
	}
}

func TestDroppedPaths(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	spaced := filepath.Join(base, "my pets")
	plain := filepath.Join(base, "fox")
	for _, d := range []string{spaced, plain} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	urlPath := filepath.ToSlash(spaced)
	if runtime.GOOS == "windows" {
		urlPath = "/" + urlPath
	}
	cases := []struct {
		in   string
		want []string
	}{
		{spaced, []string{spaced}},
		{`"` + spaced + `"`, []string{spaced}},
		{"'" + spaced + "' \n", []string{spaced}},
		{`"` + spaced + `" ` + plain, []string{spaced, plain}},
		{(&url.URL{Scheme: "file", Path: urlPath}).String(), []string{spaced}},
		{"fox", nil}, // 상대 경로는 붙여넣은 텍스트로 취급한다.
		{filepath.Join(base, "missing"), nil},
		{plain + " " + filepath.Join(base, "missing"), nil},
		{"  ", nil},
	}
	if runtime.GOOS != "windows" {
		cases = append(cases, struct {
			in   string
			want []string
		}{strings.ReplaceAll(spaced, " ", `\ `) + " ", []string{spaced}})
	}
	for _, c := range cases {
		if got := droppedPaths(c.in); !slices.Equal(got, c.want) {
			t.Errorf("droppedPaths(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMyPetImportsADroppedFolder(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 100, 30)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	src := filepath.Join(t.TempDir(), "drop me")
	installTestPack(t, filepath.Join(src, "fox"), "Fox")
	installTestPack(t, filepath.Join(src, "owl"), "Owl")
	m.openPetSettings()

	// 어느 행에서든 끌어 놓은 폴더는 따옴표로 감싼 경로로 붙여넣어진다.
	view := drive(t, m, key("down"), key("down"), tea.PasteMsg{Content: `"` + src + `"`})
	s := m.mod.(*petSettings)
	if s.prefs.Kind != "fox" || !s.prefs.Enabled || s.row != 1 || s.prefs.Name != "" || !strings.Contains(view, "Imported Fox, Owl. Enter saves Fox as your pet") {
		t.Fatalf("%+v\n%s", s.prefs, view)
	}
	drive(t, m, key("enter"))
	if want := (state.Pet{Enabled: true, Kind: "fox"}); m.pet.prefs != want || state.LoadPet(m.statePath) != want {
		t.Fatalf("saved %+v", m.pet.prefs)
	}

	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	m.openPetSettings()
	if p := m.pet.pack(); p.id != "fox" || len(m.pet.art.issues) != 0 || m.pet.art.packs.index("owl") == 0 {
		t.Fatalf("after deleting the dropped folder: %s, %v", p.id, m.pet.art.issues)
	}
	checkTypedPetImport(t, m)
}

func TestMyPetImportsATypedFolderWithTab(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 100, 30)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	parent := t.TempDir()
	installTestPack(t, filepath.Join(parent, "busy-pets", "fox"), "Fox")
	if err := os.MkdirAll(filepath.Join(parent, "busy-other"), 0o700); err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	m.openPetSettings()

	msgs := append([]tea.Msg{key("up")}, keys(filepath.Join(parent, "busy"))...)
	view := drive(t, m, append(msgs, key("tab"))...)
	s := m.mod.(*petSettings)
	if s.row != petImportRow || s.path != filepath.Join(parent, "busy-") || !strings.Contains(view, "busy-other · busy-pets (1 pet)") {
		t.Fatalf("first tab: %q\n%s", s.path, view)
	}
	drive(t, m, key("tab"))
	if s.path != filepath.Join(parent, "busy-other")+sep {
		t.Fatalf("second tab: %q", s.path)
	}
	view = drive(t, m, key("tab"))
	if s.path != filepath.Join(parent, "busy-pets")+sep || !strings.Contains(view, "enter Import") {
		t.Fatalf("third tab: %q\n%s", s.path, view)
	}
	drive(t, m, key("enter"))
	if s.prefs.Kind != "fox" || s.path != "" || s.row != 1 {
		t.Fatalf("typed import: %+v %q", s.prefs, s.path)
	}

	// 존재하지 않는 폴더는 대화상자에 오류로 표시한다.
	msgs = append([]tea.Msg{key("up"), key("up")}, keys(filepath.Join(parent, "nowhere"))...)
	drive(t, m, append(msgs, key("enter"))...)
	if s.row != petImportRow || !strings.HasPrefix(s.issue, "Couldn't import: no folder at ") || m.mod != s {
		t.Fatalf("missing folder: row %d, %q", s.row, s.issue)
	}
}

func checkImportedClips(t *testing.T, dir string) {
	t.Helper()
	packs, issues := discoverPets(dir)
	if len(issues) != 0 || len(packs) != 3 || packs[1].id != "fox" || packs[2].name != "Owl" {
		t.Fatalf("after deleting the source: %+v, %v", packs, issues)
	}
	for _, p := range packs[1:] {
		for c := range p.clips {
			for side := range 2 {
				if _, _, err := p.strip(2*c+side, 0); err != nil {
					t.Fatalf("%s clip %d: %v", p.id, c, err)
				}
			}
		}
	}
}

func checkFailedReplacement(t *testing.T, dir, src string) {
	t.Helper()

	// 손상된 업데이트는 기존 팩을 유지한다.
	if err := os.Remove(filepath.Join(src, "walk.png")); err != nil {
		t.Fatal(err)
	}
	if res := importPets(dir, []string{src}); res.err == nil || len(res.ids) != 0 {
		t.Fatalf("imported a pack without walk.png: %+v", res)
	}
	if packs, issues := discoverPets(dir); len(issues) != 0 || len(packs) != 2 || packs[1].name != "Fox Two" || !slices.Equal(folderNames(t, dir), []string{"fox"}) {
		t.Fatalf("after a failed update: %+v, %v", packs, issues)
	}

	// 설치한 폴더나 펫 폴더 자체를 가져와도 변경되지 않는다.
	for _, path := range []string{filepath.Join(dir, "fox"), dir} {
		if res := importPets(dir, []string{path}); res.err != nil || !slices.Equal(res.ids, []string{"fox"}) {
			t.Fatalf("import %s: %+v", path, res)
		}
	}
	if packs, _ := discoverPets(dir); len(packs) != 2 || packs[1].name != "Fox Two" {
		t.Fatal("importing the installed folder changed it")
	}
}

func checkTypedPetImport(t *testing.T, m *Model) {
	t.Helper()

	// 경로를 키 입력으로 전달하는 터미널에서는 이름 외의 행에서 경로 입력을 시작해 공백이 설정을 바꾸지 않도록 한다.
	owl := filepath.Join(t.TempDir(), "my owl")
	installTestPack(t, filepath.Join(owl, "owl"), "Owl Two")
	drive(t, m, append(keys(`"`+owl+`"`), key("enter"))...)
	if s := m.mod.(*petSettings); s.prefs.Kind != "owl" || s.prefs.Paused || !s.prefs.Enabled || m.pet.art.packs[s.kind].name != "Owl Two" {
		t.Fatalf("typed drop: %+v", s.prefs)
	}
	m.openPetSettings()

	// 경로가 아닌 텍스트는 이름에 입력한다.
	drive(t, m, key("down"), key("down"), tea.PasteMsg{Content: "Blue"})
	if s := m.mod.(*petSettings); s.prefs.Name != "Blue" || s.busy {
		t.Fatalf("pasted name: %+v", s.prefs)
	}
}

func TestImportedPetPermissions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses ACLs")
	}
	src := filepath.Join(t.TempDir(), "fox")
	installTestPack(t, src, "Fox")
	dir := filepath.Join(t.TempDir(), "pets")
	if res := importPets(dir, []string{src}); res.err != nil {
		t.Fatal(res.err)
	}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		want := fs.FileMode(0o600)
		if entry.IsDir() {
			want = 0o700
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s permissions = %o, want %o", path, got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPetReplacementRollsBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "fox")
	installTestPack(t, target, "Old Fox")
	var res petImported
	err := res.replaceFolder(filepath.Join(dir, "missing"), target, os.Rename)
	if !errors.Is(err, fs.ErrNotExist) || len(res.alerts) != 0 {
		t.Fatalf("replacement error %v, alerts %v", err, res.alerts)
	}
	if got := folderNames(t, dir); !slices.Equal(got, []string{"fox"}) {
		t.Fatalf("after rollback: %v", got)
	}
	if p, err := readPetManifest(target, "fox"); err != nil || p.name != "Old Fox" {
		t.Fatalf("restored %q, %v", p.name, err)
	}
}

func TestPetRecoveryKeepsBackupAndShowsPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "fox")
	installTestPack(t, target, "Old Fox")
	stage := filepath.Join(dir, ".import-fox")
	installFailure, restoreFailure := errors.New("install failed"), errors.New("restore failed")
	var backup string
	rename := func(from, to string) error {
		switch from {
		case target:
			backup = to
			return os.Rename(from, to)
		case stage:
			return installFailure
		default:
			return restoreFailure
		}
	}
	var res petImported
	err := res.replaceFolder(stage, target, rename)
	if !errors.Is(err, installFailure) || !errors.Is(err, restoreFailure) {
		t.Fatalf("missing failure: %v", err)
	}
	if p, err := readPetManifest(backup, "fox"); err != nil || p.name != "Old Fox" {
		t.Fatalf("backup %q, %v", p.name, err)
	}
	res.err = err
	m := fakeWith(fakeData(), 120, 40)
	m.openPetSettings()
	m.applyPetImport(res)
	box, ok := m.mod.(*errBox)
	if !ok || !strings.Contains(strings.Join(box.lines, " "), backup) {
		t.Fatalf("missing recovery location %q in %v", backup, res.alerts)
	}
	checkPetRecoveryImport(t, dir, backup)
}

func checkPetRecoveryImport(t *testing.T, dir, backup string) {
	t.Helper()
	res := importPets(dir, []string{backup})
	if res.err != nil || !slices.Equal(res.ids, []string{"fox"}) || len(res.alerts) != 0 {
		t.Fatalf("reimporting backup: %+v", res)
	}
	if p, err := readPetManifest(filepath.Join(dir, "fox"), "fox"); err != nil || p.name != "Old Fox" {
		t.Fatalf("recovered %q, %v", p.name, err)
	}
}

func TestPetImportAlertsAfterClosingSettings(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 120, 40)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	installTestPack(t, filepath.Join(petPackDir(m.statePath), "fox"), "Fox")
	const warning = "Could not restore owl. Recover the previous pack from /pets/.replaced-123/owl"
	m.applyPetImport(petImported{ids: []string{"fox"}, alerts: []string{warning}})
	box, ok := m.mod.(*errBox)
	if !ok || !slices.Contains(box.lines, warning) {
		t.Fatal("missing backup alert after closing settings")
	}
	if m.pet.art.packs.index("fox") == 0 {
		t.Fatal("successfully imported pack missing")
	}
}
