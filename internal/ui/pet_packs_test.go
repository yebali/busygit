package ui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yebali/busygit/internal/gittest"
	"github.com/yebali/busygit/internal/state"
)

func TestPetBuiltIns(t *testing.T) {
	t.Parallel()
	packs, issues := discoverPets(filepath.Join(t.TempDir(), "pets"))
	if len(issues) != 0 || len(packs) != 1 || packs[0].id != "cat" {
		t.Fatalf("clean install: %+v, %v", packs, issues)
	}
	for _, pack := range packs {
		if len(pack.clips) != 7 {
			t.Fatalf("%s has %d clips, want 7", pack.id, len(pack.clips))
		}
		for i, id := range []string{"walk", "run", "fly", "land"} {
			if pack.clips[i].id != id {
				t.Fatalf("%s preview %d: want %s", pack.id, i, id)
			}
		}
	}
	entries, err := petArt.ReadDir("petart")
	if err != nil || len(entries) != 1 || entries[0].Name() != "cat" {
		t.Fatalf("embedded artwork: %v, %v", entries, err)
	}
}

// installTestPack 은 내장 고양이를 dir에 복사하고 폴더명을 ID로 사용한다.
func installTestPack(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := petArt.ReadDir("petart/cat")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		body, err := petArt.ReadFile("petart/cat/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name() == "pet.json" {
			var fields map[string]any
			if err := json.Unmarshal(body, &fields); err != nil {
				t.Fatal(err)
			}
			fields["id"], fields["name"] = filepath.Base(dir), name
			body, err = json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeTestPet(t *testing.T, dir, manifest string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pet.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPetPackRestoresAcrossRemovalAndReinstall(t *testing.T) {
	t.Parallel()
	statePath := filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(petPackDir(statePath), "cloud-cat")
	installTestPack(t, dir, "Cloud Cat")
	want := state.Pet{Enabled: true, Kind: "cloud-cat", Name: "Blue", Paused: true}
	if err := state.SavePet(statePath, want); err != nil {
		t.Fatal(err)
	}
	repo := gittest.New(t)
	repo.Commit("one")
	m, err := New(repo.Dir, statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.cancel)
	m.w, m.h = 120, 40
	m.relayout()
	r := m.petBounds()
	key := m.roamingFrame(r)
	art := &m.pet.art
	if i := key.kind; i == 0 || art.packs[i].id != want.Kind {
		t.Fatalf("saved pet was not loaded on startup: %+v", key)
	}
	checkPluginFrames(t, art, key)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	m.openPetSettings()
	s := m.mod.(*petSettings)
	if s.kind != 0 || !strings.Contains(strings.Join(s.view(m), "\n"), "is missing") {
		t.Fatal("missing pack should preview Cat and explain why")
	}
	s.save(m)
	if state.LoadPet(statePath) != want {
		t.Fatal("saving other preferences discarded the missing pack ID")
	}
	installTestPack(t, dir, "Cloud Cat")
	m.openPetSettings()
	s = m.mod.(*petSettings)
	if s.kind == 0 || art.packs[s.kind].name != "Cloud Cat" || s.prefs != want {
		t.Fatal("reinstall did not restore the saved companion")
	}
}

func TestPetPackRequiresEachBaseAnimation(t *testing.T) {
	t.Parallel()
	for _, missing := range []string{"walk", "run", "fly", "land"} {
		t.Run(missing, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "test-pet")
			installTestPack(t, dir, "Test Pet")
			file, err := fs.ReadFile(os.DirFS(dir), "pet.json")
			if err != nil {
				t.Fatal(err)
			}
			var pack map[string]any
			if err := json.Unmarshal(file, &pack); err != nil {
				t.Fatal(err)
			}
			delete(pack["animations"].(map[string]any), missing)
			data, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			writeTestPet(t, dir, string(data))
			packs, issues := discoverPets(filepath.Dir(dir))
			if len(packs) != len(builtInPets) || len(issues) != 1 || !strings.Contains(issues[0], "missing required animations: "+missing) {
				t.Fatalf("missing %s, packs %d, issues %v", missing, len(packs), issues)
			}
		})
	}
}

func TestInvalidPetPackCannotReplaceBuiltIns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTestPet(t, filepath.Join(dir, "cat"), `{"schemaVersion":1,"id":"cat","name":"Test"}`)
	writeTestPet(t, filepath.Join(dir, "box"), `{"schemaVersion":2,"id":"box","name":"Test"}`)
	writeTestPet(t, filepath.Join(dir, "other"), `{"schemaVersion":1,"id":"cat","name":"Test"}`)
	writeTestPet(t, filepath.Join(dir, "control"), `{"schemaVersion":1,"id":"control","name":"Test\u001bX"}`)
	packs, issues := discoverPets(dir)
	if !reflect.DeepEqual(packs, builtInPets) || len(issues) != 4 {
		t.Fatalf("bad manifests: packs=%v issues=%v", packs, issues)
	}
}

func TestPetPackSheetFailureAndRecovery(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 100, 30)
	m.statePath = filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(petPackDir(m.statePath), "new-pet")
	installTestPack(t, dir, "New Pet")
	m.pet.prefs.Kind = "new-pet"
	var tiny bytes.Buffer
	if err := png.Encode(&tiny, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "walk.png")
	walk, err := fs.ReadFile(os.DirFS(dir), "walk.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, sheet := range [][]byte{nil, tiny.Bytes(), walk[:len(walk)/2]} {
		if err := os.WriteFile(file, sheet, 0o600); err != nil {
			t.Fatal(err)
		}
		m.openPetSettings()
		s := m.mod.(*petSettings)
		view := strings.Join(s.view(m), "\n")
		if !strings.Contains(view, "Showing Cat") || m.pet.prefs.Kind != "new-pet" {
			t.Fatalf("invalid sheet fallback: %s", view)
		}
	}
	installTestPack(t, dir, "New Pet")
	m.openPetSettings()
	s := m.mod.(*petSettings)
	if got := strings.Join(s.view(m), "\n"); s.kind == 0 || !strings.Contains(got, "New Pet") || strings.Contains(got, "Showing Cat") {
		t.Fatal("repaired pack did not reload")
	}
}

func TestPetPackReadsCarryAsFly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "test-pet")
	installTestPack(t, dir, "Test Pet")
	file, err := fs.ReadFile(os.DirFS(dir), "pet.json")
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(file), `"fly"`, `"carry"`, 1)
	old = strings.Replace(old, `"behaviors":[`, `"behaviors":[{"on":"roaming","play":"carry","everySeconds":[5,9]},`, 1)
	if !strings.Contains(old, `"play":"carry"`) {
		t.Fatal("test pack has no rule playing carry")
	}
	writeTestPet(t, dir, old)
	packs, issues := discoverPets(filepath.Dir(dir))
	if len(issues) != 0 || len(packs) != len(builtInPets)+1 || packs[len(packs)-1].clipIndex("fly") != 2 {
		t.Fatalf("pack naming fly carry: %d packs, %v", len(packs), issues)
	}
}

func checkPluginFrames(t *testing.T, art *petRenderer, key petFrameKey) {
	t.Helper()
	for _, graphics := range []bool{true, false} {
		key.graphics = graphics
		plugin := art.tile(key)
		builtin := key
		builtin.kind = art.packs.index("cat")
		if len(plugin.spans) == 0 || !bytes.Equal(plugin.img.Pix, art.tile(builtin).img.Pix) || art.rejected[key.kind] != "" {
			t.Fatal("rendered pack differs from the installed sprite")
		}
	}
}
