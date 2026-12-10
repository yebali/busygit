// Package state reads and writes the state file that stores pane sizes, recently opened folders, open tabs, and the gh account each origin was reached with (there is no settings file).
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Sizes holds pane size ratios. 0 means the default.
type Sizes struct {
	Left float64 `json:"left,omitempty"`     // left column (Branches / Uncommitted) width / screen width
	Tree float64 `json:"branches,omitempty"` // Branches pane height / pane area height
	Diff float64 `json:"diff,omitempty"`     // diff pane height / pane area height
	Vim  bool    `json:"vim,omitempty"`      // Vim keys switch (saved here with the rest of the window state)
}

// Path is os.UserConfigDir()/busygit/state.json.
func Path() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "busygit", "state.json"), nil
}

// Load returns defaults (zero) if the file is missing or corrupt.
func Load(path string) Sizes {
	var s Sizes
	if !read(path, &s) {
		return Sizes{}
	}
	return s
}

// Save writes to a temp file and then renames it, so the file isn't corrupted even if writing is interrupted.
func Save(path string, s Sizes) error { return write(path, s) }

// LoadDirs is the folder list (recently opened folders, open tabs). It is nil if the file is missing or corrupt.
func LoadDirs(path string) []string {
	var dirs []string
	if !read(path, &dirs) {
		return nil
	}
	return dirs
}

func read(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// SaveDirs saves the folder list the same way as Save.
func SaveDirs(path string, dirs []string) error { return write(path, dirs) }

// LoadMap is a string map (the gh account that reached each origin). It is nil if the file is missing or corrupt.
func LoadMap(path string) map[string]string {
	var m map[string]string
	if !read(path, &m) {
		return nil
	}
	return m
}

// SaveMap saves a string map the same way as Save.
func SaveMap(path string, m map[string]string) error { return write(path, m) }

func write(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Pet holds the application-wide companion preferences. Existing installations start with it off.
type Pet struct {
	Enabled bool   `json:"enabled"`
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
}

func LoadPet(statePath string) Pet {
	var p Pet
	if !read(filepath.Join(filepath.Dir(statePath), "pet.json"), &p) {
		return Pet{}
	}
	return p
}

func SavePet(statePath string, p Pet) error {
	return write(filepath.Join(filepath.Dir(statePath), "pet.json"), p)
}
