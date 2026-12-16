package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPetDisplayScaleManifest(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "fox")
	installTestPack(t, dir, "Fox")
	original, err := os.ReadFile(filepath.Join(dir, "pet.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		value string
		want  int // 0은 잘못된 입력
	}{
		{"", 1}, {"null", 1}, {"1", 1}, {"2", 2},
		{"0", 0}, {"-1", 0}, {"3", 0}, {"1.5", 0}, {`"2"`, 0}, {"true", 0},
	} {
		manifest := string(original)
		if tt.value != "" {
			manifest = strings.Replace(manifest, "{", `{"displayScale":`+tt.value+",", 1)
		}
		writeTestPet(t, dir, manifest)
		pack, err := readPetManifest(dir, "fox")
		if tt.want == 0 {
			if err == nil {
				t.Errorf("readPetManifest(displayScale=%q) = %d, want error", tt.value, pack.displayScale)
			}
		} else if err != nil || pack.displayScale != tt.want {
			t.Errorf("readPetManifest(displayScale=%q) = %d, %v, want %d, nil", tt.value, pack.displayScale, err, tt.want)
		}
	}
}

// 두 팩은 같은 그림을 쓰므로 표시 영역만 달라져야 한다.
func displayScaleModel(t *testing.T) *Model {
	t.Helper()
	m := fakeWith(fakeData(), 150, 50)
	t.Cleanup(m.cancel)
	large := builtInPets[0]
	large.id, large.displayScale = "large", 2
	m.pet.art.packs = petCatalog{builtInPets[0], large}
	m.pet.prefs.Enabled = true
	m.pet.pane = FocusGraph
	m.p.Tree = Rect{0, 4, 24, 5}
	m.p.Files = Rect{0, 9, 24, 40}
	m.p.Graph = Rect{24, 1, 126, 48}
	m.p.DiffB = Rect{}
	return m
}

func TestPetDisplayScaleSwitch(t *testing.T) {
	t.Parallel()
	m := displayScaleModel(t)
	p := &m.pet
	for _, graphics := range []bool{false, true} {
		m.img = graphics
		var pixels []byte
		for _, tt := range []struct {
			id              string
			height, preview int
		}{{"cat", 6, 5}, {"large", 12, 10}, {"cat", 6, 5}} {
			s := petSettings{kind: p.art.packs.index(tt.id)}
			preview := s.previewTile(m)
			if preview.rows != tt.preview || preview.columns != 2*tt.preview {
				t.Errorf("previewTile(%s, graphics=%t) = %dx%d, want %dx%d", tt.id, graphics, preview.columns, preview.rows, 2*tt.preview, tt.preview)
			}
			p.prefs.Kind = tt.id
			r := m.petGround(FocusGraph, 0)
			tile := p.art.tile(m.roamingFrame(r))
			if tile.rows != tt.height || tile.columns != 2*tt.height || r.Y+r.H != m.p.Graph.Y+m.p.Graph.H-1 {
				t.Errorf("petGround(%s, graphics=%t) = %+v, tile %dx%d, want %dx%d on floor", tt.id, graphics, r, tile.columns, tile.rows, 2*tt.height, tt.height)
			}
			if pixels != nil && !bytes.Equal(pixels, tile.img.Pix) {
				t.Errorf("tile(%s, graphics=%t) changed source pixels, want identical artwork", tt.id, graphics)
			}
			pixels = tile.img.Pix
		}
	}
}

func TestPetDisplayScalePreviewLayout(t *testing.T) {
	t.Parallel()
	m := displayScaleModel(t)
	for _, tt := range []struct {
		kind, w, h, rows int
	}{{0, 120, 40, 5}, {1, 120, 40, 10}, {1, 54, 40, 7}, {1, 120, 18, 6}, {1, TooSmallW, TooSmallH, 5}} {
		m.w, m.h, m.hits = tt.w, tt.h, nil
		s := petSettings{kind: tt.kind}
		rows := s.view(m)
		y := tt.rows + 1
		if y >= len(rows) || !strings.Contains(rows[y], "Import") {
			t.Fatalf("view(%+v) = %q, want Import below the preview at row %d", tt, rows, y)
		}
		for _, hit := range m.hits {
			if in(hit.r, 2, y) {
				hit.act(m)
				break
			}
		}
		if s.row != petImportRow {
			t.Errorf("click Import(%+v) selected %d, want %d", tt, s.row, petImportRow)
		}
	}
}

func TestPetDisplayScaleDrop(t *testing.T) {
	t.Parallel()
	m := displayScaleModel(t)
	p := &m.pet
	p.prefs.Kind = "large"
	at := spot{m.p.Graph.X + 35, m.p.Graph.Y + 3}
	p.held = &at
	held := m.petBounds()
	m.releasePet(at)
	if p.fall == nil || m.petBounds() != held || held.H != 12 || held.X+held.W/2 != at.x || held.Y != at.y {
		t.Fatalf("releasePet(%v) = %+v, want continuous fall from %+v centered at pointer", at, m.petBounds(), held)
	}
	p.fall.elapsed = 10 * time.Second
	if got, want := m.petBounds(), m.petGround(p.pane, p.offset); got != want {
		t.Errorf("petBounds(after drop at %v) = %+v, want %+v", at, got, want)
	}
	p.fall = nil
	for _, tt := range []struct {
		at     spot
		pane   Focus
		height int
	}{{spot{10, 5}, FocusTree, 3}, {spot{12, 10}, FocusFiles, 11}} {
		m.releasePet(tt.at)
		m.reconcilePetPane()
		got := m.petBounds()
		if p.pane != tt.pane || got.H != tt.height || got.W != 2*tt.height {
			t.Errorf("releasePet(%v) = pane %v, %+v, want pane %v at %dx%d", tt.at, p.pane, got, tt.pane, 2*tt.height, tt.height)
		}
	}
}

func TestPetDisplayScaleRoaming(t *testing.T) {
	t.Parallel()
	m := displayScaleModel(t)
	p := &m.pet
	p.pane, p.prefs.Kind = FocusTree, "cat"
	m.reconcilePetPane()
	if p.pane != FocusTree || m.petBounds().H != 3 {
		t.Fatalf("reconcilePetPane(cat) = %v, %+v, want original 3-row tree", p.pane, m.petBounds())
	}
	p.prefs.Kind = "large"
	m.reconcilePetPane()
	if p.pane != FocusGraph || m.petBounds().H != 12 {
		t.Fatalf("reconcilePetPane(large) = %v, %+v, want 12-row graph", p.pane, m.petBounds())
	}
	m.startPetRun()
	if p.run == nil || p.run.to != FocusGraph || p.run.offset == p.offset {
		t.Fatalf("startPetRun(single large pane) = %+v, want flight across graph", p.run)
	}
	p.run = nil
	m.p.Graph.H = 27
	m.p.DiffB = Rect{24, 28, 126, 21}
	m.startPetRun()
	if p.run == nil || p.run.to != FocusDiff {
		t.Fatalf("startPetRun(two large panes) = %+v, want flight to diff", p.run)
	}
}
