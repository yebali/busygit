package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// 펫 폴더에는 pet.json과 여기에 지정된 이미지만 복사한다. 복사본을 검증한 뒤 같은 ID의 팩을 교체하므로 설치 후 원본 폴더를 지워도 된다.

type petImported struct {
	ids    []string // 발견 순서대로 나열한 설치 ID
	issues []string // 건너뛴 팩과 사유
	alerts []string // 복구 경로와 정리 실패는 다른 팩의 결과와 별도로 알린다.
	err    error    // 아무것도 가져오지 못했을 때의 오류
}

func petImportCmd(dir string, paths []string) tea.Cmd {
	return func() tea.Msg { return importPets(dir, paths) }
}

// importPets 는 팩 폴더, 팩을 모은 폴더 또는 pet.json에서 찾은 팩을 dir로 가져온다.
func importPets(dir string, paths []string) petImported {
	var res petImported
	var found []string
	for _, path := range paths {
		packs, err := findPetPacks(path)
		if err != nil {
			res.issues = append(res.issues, err.Error())
		}
		found = append(found, packs...)
	}
	for _, src := range found {
		id, err := res.importPetPack(src, dir)
		switch {
		case err != nil:
			res.issues = append(res.issues, filepath.Base(src)+": "+err.Error())
		case slices.Contains(res.ids, id):
			res.issues = append(res.issues, filepath.Base(src)+": another folder also has the ID "+id)
		default:
			res.ids = append(res.ids, id)
		}
	}
	if len(res.ids) == 0 {
		res.err = errors.New("no pet pack found")
		if len(res.issues) > 0 {
			res.err = errors.New(res.issues[0])
			res.issues = res.issues[1:]
		}
	}
	return res
}

func isPetFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// findPetPacks 는 pet.json이 있으면 해당 폴더를, 없으면 pet.json이 있는 하위 폴더들을 반환한다.
func findPetPacks(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("no folder at %s", path)
	}
	if !info.IsDir() {
		if strings.EqualFold(filepath.Base(path), "pet.json") {
			return []string{filepath.Dir(path)}, nil
		}
		return nil, fmt.Errorf("%s is a file, not a folder", filepath.Base(path))
	}
	if isPetFile(filepath.Join(path, "pet.json")) {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("couldn't read %s", path)
	}
	var packs []string
	for _, e := range entries {
		sub := filepath.Join(path, e.Name())
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && isPetFile(filepath.Join(sub, "pet.json")) {
			packs = append(packs, sub)
		}
	}
	if len(packs) == 0 {
		return nil, fmt.Errorf("no pet pack in %s", path)
	}
	return packs, nil
}

// importPetPack 은 원본 폴더명과 무관하게 pet.json의 ID로 설치 폴더를 정한다.
func (res *petImported) importPetPack(src, dir string) (string, error) {
	b, err := petPack{dir: src}.readFile("pet.json", petManifestSize)
	var head struct {
		ID string `json:"id"`
	}
	if err != nil || json.Unmarshal(b, &head) != nil {
		return "", errors.New("unreadable pet.json")
	}
	id := head.ID
	if !petID.MatchString(id) {
		return "", fmt.Errorf("invalid pack ID %q", id)
	}
	if isBuiltInPet(id) {
		return "", errors.New(id + " is a built-in pet ID")
	}
	pack, err := readPetManifest(src, id)
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, id)
	if sameFolder(src, target) {
		return id, nil // 이미 설치된 폴더 자체다.
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errors.New("couldn't create the pets folder")
	}
	// 점으로 시작하는 임시 폴더는 목록에서 제외되므로 복사 중인 팩이 노출되지 않는다.
	stage, err := os.MkdirTemp(dir, ".import-"+id+"-")
	if err != nil {
		return "", errors.New("couldn't write to the pets folder")
	}
	defer func() { _ = os.RemoveAll(stage) }() // 설치가 끝나면 임시 경로는 사라지며, 실패 시에는 원래 오류를 유지한다.
	for _, name := range pack.files() {
		limit := int64(petPNGSize)
		if name == "pet.json" {
			limit = petManifestSize
		}
		b, err := pack.readFile(name, limit)
		if err == nil {
			err = os.WriteFile(filepath.Join(stage, name), b, 0o600)
		}
		if err != nil {
			return "", errors.New("couldn't copy " + name)
		}
	}
	if _, err := readPetManifest(stage, id); err != nil { // 복사 중 원본이 바뀐 경우
		return "", err
	}
	if err := res.replaceFolder(stage, target, os.Rename); err != nil {
		return "", errors.New("couldn't replace the installed " + id)
	}
	return id, nil
}

// files 는 pet.json과 명세에 나오는 모든 이미지 파일을 반환한다.
func (p petPack) files() []string {
	names := []string{"pet.json"}
	for _, clip := range p.clips {
		for _, part := range clip.parts {
			for _, f := range []string{part.file, part.left} {
				if f != "" && !slices.Contains(names, f) {
					names = append(names, f)
				}
			}
		}
	}
	return names
}

func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// replaceFolder 는 기존 폴더를 옮겨 둔 뒤 stage를 target으로 이동한다. 실패하면 이전 폴더의 복원을 시도한다.
func (res *petImported) replaceFolder(stage, target string, rename func(string, string) error) error {
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return rename(stage, target)
		}
		return err
	}
	aside, err := os.MkdirTemp(filepath.Dir(target), ".replaced-")
	if err != nil {
		return err
	}
	old := filepath.Join(aside, filepath.Base(target))
	if err := rename(target, old); err != nil {
		return errors.Join(err, os.Remove(aside))
	}
	if err := rename(stage, target); err != nil {
		if restoreErr := rename(old, target); restoreErr != nil {
			// 이전 팩이 남아 있으므로 이 경로에서는 백업을 정리하지 않는다.
			res.alerts = append(res.alerts, "Could not restore "+filepath.Base(target)+". Recover the previous pack from "+printable(old))
			return errors.Join(err, restoreErr)
		}
		return errors.Join(err, os.Remove(aside))
	}
	if err := os.RemoveAll(aside); err != nil {
		res.alerts = append(res.alerts, "Installed "+filepath.Base(target)+". Could not remove the old backup at "+printable(aside))
	}
	return nil
}

// droppedPaths 는 붙여넣거나 끌어 놓은 텍스트에서 존재하는 절대 경로들을 읽는다. 따옴표, 이스케이프한 공백, file:// URL을 지원하며 실패하면 nil이다.
func droppedPaths(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if p := dropPath(unquote(text)); p != "" {
		return []string{p}
	}
	var out []string
	for _, tok := range splitDropped(text) {
		p := dropPath(tok)
		if p == "" {
			return nil
		}
		out = append(out, p)
	}
	return out
}

func dropPath(s string) string {
	p := expandPath(s)
	if !filepath.IsAbs(p) {
		return ""
	}
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// expandPath 는 file:// URL을 경로로, ~를 홈 폴더로 바꾼다.
func expandPath(s string) string {
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
			if runtime.GOOS == "windows" {
				s = filepath.FromSlash(strings.TrimPrefix(s, "/")) // Windows 드라이브 앞의 슬래시를 제거한다.
			}
		}
	}
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			s = home + s[1:]
		}
	}
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

// typedPath 는 가져오기 칸의 경로를 해석한다. 작업 폴더 기준의 상대 경로도 허용한다.
func typedPath(s string) string {
	p := expandPath(unquote(strings.TrimSpace(s)))
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// splitDropped 는 따옴표 밖 공백으로 경로를 나눈다. Windows에서는 역슬래시를 폴더 구분자로, 그 외에는 이스케이프로 처리한다.
func splitDropped(s string) []string {
	var toks []string
	var b strings.Builder
	var quote rune
	inTok := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inTok = r, true
		case r == '\\' && runtime.GOOS != "windows" && i+1 < len(rs):
			i++
			b.WriteRune(rs[i])
			inTok = true
		case unicode.IsSpace(r):
			if inTok {
				toks = append(toks, b.String())
				b.Reset()
				inTok = false
			}
		default:
			b.WriteRune(r)
			inTok = true
		}
	}
	if inTok {
		toks = append(toks, b.String())
	}
	return toks
}

// folderMatches 는 대소문자를 무시하고 입력한 마지막 부분으로 시작하는 폴더를 찾아 앞 경로에 붙여 반환한다.
func folderMatches(typed string) []string {
	cut := strings.LastIndexAny(typed, petPathSeparators) + 1
	head, prefix := typed[:cut], strings.ToLower(typed[cut:])
	dir := "."
	if head != "" {
		dir = typedPath(head)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	sep := string(filepath.Separator)
	if i := strings.LastIndexAny(head, petPathSeparators); i >= 0 {
		sep = head[i : i+1] // 입력에 사용한 구분자를 유지한다.
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(strings.ToLower(name), prefix) || strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		if e.IsDir() || e.Type()&fs.ModeSymlink != 0 && isFolder(filepath.Join(dir, name)) {
			out = append(out, head+name+sep)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

var petPathSeparators = func() string {
	if runtime.GOOS == "windows" {
		return `/\`
	}
	return "/"
}()

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// petPackCount 는 가져올 팩 수를 반환한다. 팩 폴더 자체면 1이고 아니면 팩인 하위 폴더 수다.
func petPackCount(path string) int {
	packs, err := findPetPacks(path)
	if err != nil {
		return 0
	}
	return len(packs)
}

// commonPrefix 는 대소문자를 무시한 최장 공통 접두어를 첫 문자열의 표기로 반환한다.
func commonPrefix(list []string) string {
	if len(list) == 0 {
		return ""
	}
	first := []rune(list[0])
	n := len(first)
	for _, s := range list[1:] {
		rs := []rune(s)
		i := 0
		for i < n && i < len(rs) && unicode.ToLower(rs[i]) == unicode.ToLower(first[i]) {
			i++
		}
		n = i
	}
	return string(first[:n])
}
