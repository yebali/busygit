// Package gittest 는 테스트용 임시 저장소를 만든다. work의 main과 빈 원격 저장소 origin.git을 연결한다.
package gittest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Repo 는 테스트용 작업 트리와 원격 저장소의 경로를 관리한다.
type Repo struct {
	T      testing.TB
	Root   string // 작업 폴더와 원격 저장소, 복제본을 담는 임시 폴더
	Dir    string // 작업 폴더
	Origin string // 작업 트리가 없는 origin.git
	n      int
}

var base = time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)

// init 은 사용자 Git 설정과 로케일을 테스트에서 격리한다. t.Parallel과 함께 쓰도록 제품 코드에도 적용되는 환경을 한 번만 설정한다.
func init() {
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "t",
		"GIT_AUTHOR_EMAIL":    "t@t",
		"GIT_COMMITTER_NAME":  "t",
		"GIT_COMMITTER_EMAIL": "t@t",
		"LC_ALL":              "C", // Git의 영문 메시지를 검증한다.
	} {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
}

// New 는 테스트용 저장소를 만든다.
func New(t testing.TB) *Repo {
	t.Helper()
	// Windows 8.3 별칭도 Git이 보고하는 전체 경로로 변환한다.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repo{T: t, Root: root, Dir: filepath.Join(root, "work"), Origin: filepath.Join(root, "origin.git")}
	r.GitIn(root, "init", "-q", "--bare", "-b", "main", r.Origin)
	r.GitIn(root, "init", "-q", "-b", "main", r.Dir)
	r.Git("remote", "add", "origin", r.Origin)
	return r
}

// Git 은 작업 폴더에서 Git을 실행해 끝 줄바꿈을 뺀 출력을 반환한다. 실패하면 테스트를 중단한다.
func (r *Repo) Git(args ...string) string { r.T.Helper(); return r.GitIn(r.Dir, args...) }

// GitIn 은 dir에서 Git을 실행해 출력을 반환하고 실패하면 테스트를 중단한다.
func (r *Repo) GitIn(dir string, args ...string) string {
	r.T.Helper()
	out, err := r.run(dir, nil, args...)
	if err != nil {
		r.T.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Try 는 충돌 등을 만들 때 실패해도 테스트를 중단하지 않는다.
func (r *Repo) Try(dir string, args ...string) (string, error) { return r.run(dir, nil, args...) }

func (r *Repo) run(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...) //nolint:gosec // G204 테스트가 지정한 Git 인자를 셸 없이 전달한다.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// Tick 은 커밋마다 1분씩 증가하는 시간 환경을 반환해 날짜 순서를 고정한다.
func (r *Repo) Tick() []string {
	r.n++
	d := base.Add(time.Duration(r.n) * time.Minute).Format(time.RFC3339)
	return []string{"GIT_AUTHOR_DATE=" + d, "GIT_COMMITTER_DATE=" + d}
}

// GitAt 은 커밋이나 병합처럼 커밋을 생성하는 명령의 시각을 고정한다.
func (r *Repo) GitAt(dir string, args ...string) string {
	r.T.Helper()
	out, err := r.run(dir, r.Tick(), args...)
	if err != nil {
		r.T.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// Commit 은 작업 폴더에 새 파일 f<N>.txt를 커밋하고 해시를 반환한다.
func (r *Repo) Commit(msg string) string {
	r.T.Helper()
	return r.CommitIn(r.Dir, msg)
}

// CommitIn 은 dir에 새 파일을 커밋하고 해시를 반환한다.
func (r *Repo) CommitIn(dir, msg string) string {
	r.T.Helper()
	return r.CommitFileIn(dir, fmt.Sprintf("f%d.txt", r.n+1), msg+"\n", msg)
}

// CommitFile 은 기본 작업 트리에 파일 내용을 커밋하고 해시를 반환한다.
func (r *Repo) CommitFile(path, content, msg string) string {
	r.T.Helper()
	return r.CommitFileIn(r.Dir, path, content, msg)
}

// CommitFileIn 은 dir에 파일 내용을 커밋하고 해시를 반환한다.
func (r *Repo) CommitFileIn(dir, path, content, msg string) string {
	r.T.Helper()
	r.Write(dir, path, content)
	r.GitIn(dir, "add", "--", path)
	r.GitAt(dir, "commit", "-q", "-m", msg)
	return r.GitIn(dir, "rev-parse", "HEAD")
}

// Write 는 필요하면 폴더를 만들고 dir 안에 파일을 쓴다.
func (r *Repo) Write(dir, path, content string) {
	r.T.Helper()
	p := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		r.T.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		r.T.Fatal(err)
	}
}

// Clone 은 다른 사람의 푸시를 재현하도록 origin을 새 폴더에 복제한다.
func (r *Repo) Clone() string {
	r.T.Helper()
	r.n++
	dir := filepath.Join(r.Root, fmt.Sprintf("clone%d", r.n))
	r.GitIn(r.Root, "clone", "-q", r.Origin, dir)
	return dir
}
