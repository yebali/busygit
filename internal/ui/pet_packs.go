package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 프레임은 한 팩 안에서 크기가 같은 정사각형이다. 고해상도 확대를 위해 96, 192, 288, 384픽셀을 지원한다.
const (
	petPixels    = 96
	maxPetPixels = 4 * petPixels
)

type petPack struct {
	id, name     string
	dir          string // 실행 파일에 포함된 이미지면 빈 문자열
	size         int    // 모든 이미지가 공유하는 프레임 한 변의 픽셀 수
	displayScale int    // 원본 픽셀 크기와 별개로 적용하는 터미널 표시 배율
	clips        []petAnimation
	behaviors    []petBehavior
}

type petCatalog []petPack

var petBaseAnimations = []string{"walk", "run", "fly", "land"}

const minPetCustomActions = 3

var builtInPets = petCatalog{loadBuiltinPet("cat")}

func loadBuiltinPet(id string) petPack {
	p, err := readPetManifest("", id)
	if err != nil {
		panic("invalid built-in pet " + id + ": " + err.Error())
	}
	return p
}

var petID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func isBuiltInPet(id string) bool {
	return slices.ContainsFunc(builtInPets, func(p petPack) bool { return p.id == id })
}

func (c petCatalog) index(id string) int {
	for i, p := range c {
		if p.id == id {
			return i
		}
	}
	return 0 // 저장된 팩이 없으면 고양이를 표시한다.
}

func petPackDir(statePath string) string {
	if statePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(statePath), "pets")
}

// discoverPets 는 다른 디렉터리를 가리지 않도록 폴더명을 고정 ID로 쓴다.
func discoverPets(dir string) (petCatalog, []string) {
	packs := append(petCatalog(nil), builtInPets...)
	if dir == "" {
		return packs, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return packs, nil
	}
	if err != nil {
		return packs, []string{"Couldn't read the pets folder"}
	}

	var issues []string
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(id, ".") {
			continue
		}
		if !petID.MatchString(id) {
			issues = append(issues, fmt.Sprintf("Invalid pack folder %q", id))
			continue
		}
		if isBuiltInPet(id) {
			issues = append(issues, id+" is a built-in pet ID")
			continue
		}
		pack, err := readPetManifest(filepath.Join(dir, id), id)
		if err != nil {
			issues = append(issues, id+": "+err.Error())
			continue
		}
		packs = append(packs, pack)
	}
	return packs, issues
}

type petAnimation struct {
	id        string
	Label     string   `json:"label,omitempty"`
	File      string   `json:"file"`
	LeftFile  string   `json:"leftFile"`
	FPS       float64  `json:"fps"`
	Files     []string `json:"files"`
	LeftFiles []string `json:"leftFiles"`
	parts     []petStrip
	frames    int
	step      time.Duration
}

type petStrip struct {
	file, left string
	start, end int // 전체 프레임 범위의 끝은 제외한다.
}

func (a petAnimation) frame(t time.Duration) int { return int((t / a.step) % time.Duration(a.frames)) }

func (a petAnimation) partAt(frame int) int {
	return sort.Search(len(a.parts), func(i int) bool { return frame < a.parts[i].end })
}

type petBehavior struct {
	On           string `json:"on"`
	Play         string `json:"play"`
	Movement     string `json:"movement"`
	Loop         bool   `json:"loop"`
	EverySeconds []int  `json:"everySeconds"`
	clip         int
}

func (p petPack) clipIndex(id string) int {
	return slices.IndexFunc(p.clips, func(a petAnimation) bool { return a.id == id })
}

func readPetManifest(dir, id string) (petPack, error) {
	p := petPack{dir: dir, id: id}
	manifest := petManifest{DisplayScale: 1}
	f, err := p.openFile("pet.json", petManifestSize)
	if err != nil {
		return p, errors.New("unreadable pet.json")
	}
	defer func() { _ = f.Close() }() // 읽기 전용 파일이라 디코딩 결과를 유지한다.
	decoder := json.NewDecoder(f)
	if err = decoder.Decode(&manifest); err != nil {
		return p, errors.New("unreadable pet.json")
	}
	if _, err = decoder.Token(); !errors.Is(err, io.EOF) {
		return p, errors.New("unreadable pet.json")
	}
	if manifest.ID != id {
		return p, errors.New("id must match the pack folder")
	}
	p.name = strings.TrimSpace(manifest.Name)
	if p.name == "" || utf8.RuneCountInString(p.name) > 32 || strings.IndexFunc(p.name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return p, errors.New("invalid display name")
	}
	if manifest.SchemaVersion != 2 {
		return p, errors.New("use schemaVersion 2 with walk, run, fly, land and at least 3 custom animations")
	}
	if manifest.DisplayScale != 1 && manifest.DisplayScale != 2 {
		return p, errors.New("displayScale must be 1 or 2")
	}
	p.displayScale = manifest.DisplayScale
	manifest.migrateCarry()
	if err := p.prepareClips(manifest); err != nil {
		return p, err
	}
	if err := p.prepareBehaviors(manifest.Behaviors); err != nil {
		return p, err
	}
	return p, nil
}

// prepareAnimation 은 여러 이미지에 걸친 클립의 헤더를 미리 읽는다. 표시할 프레임이 있는 이미지만 나중에 디코딩한다.
func (p *petPack) prepareAnimation(name string, a *petAnimation) error {
	if !petID.MatchString(name) || !(a.FPS > 0 && a.FPS <= 60) {
		return errors.New("invalid animation ID or fps")
	}
	step := math.Round(float64(time.Second) / a.FPS)
	if step >= float64(math.MaxInt64) {
		return errors.New("frame interval is too large for the clock")
	}
	a.id, a.step = name, time.Duration(step)
	a.Label = strings.TrimSpace(a.Label)
	if strings.IndexFunc(a.Label, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		a.Label = ""
	}
	return p.prepareStrips(a)
}

func (p *petPack) prepareStrips(a *petAnimation) error {
	files, left := a.Files, a.LeftFiles
	if a.File != "" {
		if files != nil || left != nil {
			return errors.New("use file with leftFile, or files with leftFiles")
		}
		files = []string{a.File}
		if a.LeftFile != "" {
			left = []string{a.LeftFile}
		}
	} else if a.LeftFile != "" || len(files) == 0 {
		return errors.New("expected file or a nonempty files list")
	}
	if left != nil && len(left) != len(files) {
		return errors.New("leftFiles must correspond to files")
	}
	for i, file := range files {
		n, err := p.stripFrames(file)
		if err != nil {
			return err
		}
		if n > math.MaxInt-a.frames {
			return errors.New("frame index exceeds platform capacity")
		}
		part := petStrip{file: file, start: a.frames, end: a.frames + n}
		if len(left) > 0 {
			part.left = left[i]
			count, err := p.stripFrames(part.left)
			if err != nil {
				return err
			}
			if count != n {
				return errors.New("left strip has a different frame count")
			}
		}
		a.parts = append(a.parts, part)
		a.frames = part.end
	}
	return nil
}

const (
	petPNGSize      = 8 << 20
	petManifestSize = 1 << 20
)

func (p petPack) openFile(name string, limit int64) (fs.File, error) {
	if p.dir == "" {
		return petArt.Open("petart/" + p.id + "/" + name)
	}
	path := filepath.Join(p.dir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid file type or size")
	}
	return os.OpenInRoot(p.dir, name)
}

func (p petPack) readFile(name string, limit int64) ([]byte, error) {
	f, err := p.openFile(name, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // 읽기 전용 파일이라 디코딩 결과를 유지한다.
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("file exceeds size limit")
	}
	return b, err
}

var petPNGName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*\.png$`)

func (p *petPack) stripFrames(name string) (int, error) {
	if !petPNGName.MatchString(name) || !filepath.IsLocal(name) {
		return 0, errors.New("expected a PNG filename inside the pack")
	}
	f, err := p.openFile(name, petPNGSize)
	if err != nil {
		return 0, fmt.Errorf("unreadable %s", name)
	}
	defer func() { _ = f.Close() }() // 읽기 전용 파일이라 디코딩 결과를 유지한다.
	cfg, err := png.DecodeConfig(io.LimitReader(f, petPNGSize))
	size := cfg.Height
	if err != nil || size%petPixels != 0 || size < petPixels || size > maxPetPixels || cfg.Width%size != 0 || cfg.Width < size {
		return 0, fmt.Errorf("%s must contain horizontal square frames of 96, 192, 288 or 384 pixels", name)
	}
	if p.size == 0 {
		p.size = size
	} else if size != p.size {
		return 0, fmt.Errorf("%s has %d-pixel frames; every strip in a pack must use %d", name, size, p.size)
	}
	// 16비트 RGBA PNG까지 고려해 파일당 디코딩 메모리를 제한한다.
	if int64(cfg.Width)*int64(size)*8 > 64<<20 {
		return 0, fmt.Errorf("%s exceeds the per-PNG decode budget; split it into files", name)
	}
	return cfg.Width / size, nil
}

// strip 은 필요할 때만 이미지 한 장을 읽고 오른쪽 방향만 있으면 프레임마다 따로 반전한다.
func (p petPack) strip(row, index int) (image.Image, bool, error) {
	part := p.clips[row/2].parts[index]
	file := part.file
	flip := false
	if row%2 == 1 {
		if part.left != "" {
			file = part.left
		} else {
			flip = true
		}
	}
	b, err := p.readFile(file, petPNGSize)
	if err != nil {
		return nil, false, fmt.Errorf("unreadable %s", file)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != (part.end-part.start)*p.size || cfg.Height != p.size {
		return nil, false, fmt.Errorf("%s must be a %d×%d PNG", file, (part.end-part.start)*p.size, p.size)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, false, fmt.Errorf("damaged %s", file)
	}
	return img, flip, nil
}

type petManifest struct {
	SchemaVersion int                     `json:"schemaVersion"`
	ID            string                  `json:"id"`
	Name          string                  `json:"name"`
	DisplayScale  int                     `json:"displayScale"`
	Animations    map[string]petAnimation `json:"animations"`
	Behaviors     []petBehavior           `json:"behaviors"`
}

func (manifest *petManifest) migrateCarry() {
	// 예전 팩의 carry 이미지와 재생 규칙을 fly로 읽는다.
	_, hasFly := manifest.Animations["fly"]
	if a, ok := manifest.Animations["carry"]; ok && !hasFly {
		manifest.Animations["fly"] = a
		delete(manifest.Animations, "carry")
		for i := range manifest.Behaviors {
			if manifest.Behaviors[i].Play == "carry" {
				manifest.Behaviors[i].Play = "fly"
			}
		}
	}
}

func (p *petPack) prepareClips(manifest petManifest) error {
	var missing []string
	for _, name := range petBaseAnimations {
		if _, ok := manifest.Animations[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required animations: %s", strings.Join(missing, ", "))
	}
	names := slices.Clone(petBaseAnimations)
	for _, name := range slices.Sorted(maps.Keys(manifest.Animations)) {
		if !slices.Contains(petBaseAnimations, name) {
			names = append(names, name)
		}
	}
	if n := len(names) - len(petBaseAnimations); n < minPetCustomActions {
		return fmt.Errorf("at least %d custom animations required; found %d", minPetCustomActions, n)
	}
	for _, name := range names {
		a := manifest.Animations[name]
		if err := p.prepareAnimation(name, &a); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		p.clips = append(p.clips, a)
	}

	return nil
}

func (p *petPack) prepareBehaviors(rules []petBehavior) error {
	for _, rule := range rules {
		rule.clip = p.clipIndex(rule.Play)
		if rule.clip < 0 {
			return fmt.Errorf("behavior references unknown animation %q", rule.Play)
		}
		if rule.Movement == "" {
			rule.Movement = "stop"
		}
		if rule.Movement != "stop" && rule.Movement != "continue" {
			return errors.New("movement must be stop or continue")
		}
		switch rule.On {
		case "roaming":
			v := rule.EverySeconds
			if len(v) != 2 || v[0] < 1 || v[0] > v[1] || v[1] > 86400 {
				return errors.New("everySeconds must be an ordered pair between 1 and 86400")
			}
		case "pane-enter", "land":
			if len(rule.EverySeconds) != 0 {
				return errors.New("everySeconds applies only to roaming")
			}
		default:
			return fmt.Errorf("unknown behavior event %q", rule.On)
		}
		p.behaviors = append(p.behaviors, rule)
	}

	return nil
}
