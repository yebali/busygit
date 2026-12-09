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

// Importing copies a pack into the pets folder: its pet.json and the strips that file
// names, nothing else. The copy is checked like an installed pack before it takes the
// place of one with the same ID, so the folder it came from can be deleted afterwards.

type petImported struct {
	ids    []string // imported pack IDs, in the order they were found
	issues []string // packs that were skipped, with the reason
	err    error    // set when nothing was imported
}

func petImportCmd(dir string, paths []string) tea.Cmd {
	return func() tea.Msg { return importPets(dir, paths) }
}

// importPets imports every pack found at paths into dir. A path is a pack folder, a folder
// of packs such as another pets folder, or a pack's pet.json.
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
		id, err := importPetPack(src, dir)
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

// findPetPacks lists the pack folders at path: the folder itself when it has a pet.json,
// otherwise each subfolder that has one.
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

// importPetPack copies the pack in src to dir/<id>, where id comes from its pet.json, so the
// source folder may have any name.
func importPetPack(src, dir string) (string, error) {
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
		return id, nil // already installed from this very folder
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("couldn't create the pets folder")
	}
	// Folders starting with a dot are not packs, so the half-made copy is never listed.
	stage, err := os.MkdirTemp(dir, ".import-"+id+"-")
	if err != nil {
		return "", errors.New("couldn't write to the pets folder")
	}
	defer os.RemoveAll(stage)
	for _, name := range pack.files() {
		limit := int64(petPNGSize)
		if name == "pet.json" {
			limit = petManifestSize
		}
		b, err := pack.readFile(name, limit)
		if err == nil {
			err = os.WriteFile(filepath.Join(stage, name), b, 0o644)
		}
		if err != nil {
			return "", errors.New("couldn't copy " + name)
		}
	}
	if _, err := readPetManifest(stage, id); err != nil { // the source changed while it was copied
		return "", err
	}
	if err := replaceFolder(stage, target); err != nil {
		return "", errors.New("couldn't replace the installed " + id)
	}
	return id, nil
}

// files is pet.json and every strip the manifest refers to.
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

// replaceFolder moves stage to target. An existing target is moved aside first and put
// back if the move fails, so a failed import leaves the installed pack as it was.
func replaceFolder(stage, target string) error {
	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(stage, target)
	}
	aside, err := os.MkdirTemp(filepath.Dir(target), ".replaced-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(aside)
	old := filepath.Join(aside, filepath.Base(target))
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Rename(old, target)
		return err
	}
	return nil
}

// droppedPaths reads text dropped or pasted onto the terminal as one or more existing
// absolute paths, or returns nil. Terminals quote a path that has spaces ("…" or '…'),
// escape the spaces with backslashes (macOS) or send file:// URLs.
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

// expandPath turns a file:// URL into a path and ~ into the home folder.
func expandPath(s string) string {
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			s = u.Path
			if runtime.GOOS == "windows" {
				s = filepath.FromSlash(strings.TrimPrefix(s, "/")) // file:///C:/x is C:\x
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

// typedPath is the folder named in the Import field: like a dropped path, but it may also
// be relative to the working folder.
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

// splitDropped splits several dropped paths the way a shell would: on spaces outside quotes,
// with backslash escapes except on Windows, where a backslash separates folders.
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

// folderMatches completes the last part of a typed path to the folders that start with it,
// ignoring case. It returns the typed text with each folder name in place of that part.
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
		sep = head[i : i+1] // keep the separator the path was typed with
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

// petPackCount is how many packs importing path would find: 1 for a pack folder, otherwise
// the subfolders that are packs.
func petPackCount(path string) int {
	packs, err := findPetPacks(path)
	if err != nil {
		return 0
	}
	return len(packs)
}

// commonPrefix is the longest start the strings share, ignoring case; it keeps the case of
// the first string.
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
