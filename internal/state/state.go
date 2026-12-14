// Package state 는 창 크기, 최근 폴더, 열린 탭, 원격별 gh 계정을 상태 파일에 저장하고 읽는다.
package state

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Sizes 는 창 크기 비율을 담으며 0은 기본값이다.
type Sizes struct {
	Left float64 `json:"left,omitempty"`     // 화면 너비에 대한 왼쪽 열 너비 비율
	Tree float64 `json:"branches,omitempty"` // 창 영역에서 브랜치 창이 차지하는 높이 비율
	Diff float64 `json:"diff,omitempty"`     // 창 영역에서 변경 내용 창이 차지하는 높이 비율
	Vim  bool    `json:"vim,omitempty"`      // 창 상태와 함께 저장하는 Vim 키 사용 여부
}

// Path 는 사용자 설정 디렉터리 아래 busygit/state.json 경로를 반환한다.
func Path() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "busygit", "state.json"), nil
}

// Load 는 파일이 없거나 손상되면 기본값인 영값을 반환한다.
func Load(path string) Sizes {
	var s Sizes
	if !read(path, &s) {
		return Sizes{}
	}
	return s
}

// Save 는 쓰기 도중 중단돼도 기존 파일을 보호하도록 임시 파일을 쓴 뒤 이름을 바꾼다.
func Save(path string, s Sizes) error { return write(path, s) }

// LoadDirs 는 최근 폴더나 열린 탭 목록을 읽고 파일이 없거나 손상되면 nil을 반환한다.
func LoadDirs(path string) []string {
	var dirs []string
	if !read(path, &dirs) {
		return nil
	}
	return dirs
}

func read(path string, v any) bool {
	b, err := os.ReadFile(path) //nolint:gosec // G304 호출자가 지정한 로컬 설정 파일을 읽는 함수다.
	return err == nil && json.Unmarshal(b, v) == nil
}

// SaveDirs 는 Save와 같은 방식으로 폴더 목록을 저장한다.
func SaveDirs(path string, dirs []string) error { return write(path, dirs) }

// LoadMap 은 원격별 gh 계정 등 문자열 맵을 읽고 파일이 없거나 손상되면 nil을 반환한다.
func LoadMap(path string) map[string]string {
	var m map[string]string
	if !read(path, &m) {
		return nil
	}
	return m
}

// SaveMap 은 Save와 같은 방식으로 문자열 맵을 저장한다.
func SaveMap(path string, m map[string]string) error { return write(path, m) }

func write(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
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
	defer func() { _ = os.Remove(f.Name()) }() // 이름 변경에 성공하면 임시 파일은 이미 없다.
	if _, err := f.Write(b); err != nil {
		_ = f.Close() // 호출자에게 원래 쓰기 오류를 반환한다.
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Pet 은 앱 전체의 펫 설정을 담는다. 기존 설치에서는 꺼진 상태로 시작한다.
type Pet struct {
	Enabled bool   `json:"enabled"`
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
}

// LoadPet 은 저장된 펫 설정을 읽으며 읽을 수 없으면 영값을 반환한다.
func LoadPet(statePath string) Pet {
	var p Pet
	if !read(filepath.Join(filepath.Dir(statePath), "pet.json"), &p) {
		return Pet{}
	}
	return p
}

// SavePet 은 상태 파일과 같은 디렉터리에 펫 설정을 저장한다.
func SavePet(statePath string, p Pet) error {
	return write(filepath.Join(filepath.Dir(statePath), "pet.json"), p)
}
