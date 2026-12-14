package ui

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"github.com/yebali/busygit/internal/git"
)

// WatchChanges 는 현재 탭의 작업 트리와 Git 관리 폴더를 감시한다. 프로그램 종료 시 반환된 함수를 호출한다.
func (m *Model) WatchChanges(send func(tea.Msg)) func() {
	var stop context.CancelFunc
	m.watch = func(s *git.Snapshot) {
		if stop != nil {
			stop()
		}
		ctx, cancel := context.WithCancel(context.Background())
		stop = cancel
		go watchRepo(ctx, s, send)
	}
	m.watch(m.d.Snap)
	return func() { stop() }
}

const watchDelay = 80 * time.Millisecond

// watchRepo 는 연속된 쓰기를 하나의 검사로 모은다. 감시할 수 없는 경로는 주기 검사로 처리한다.
func watchRepo(ctx context.Context, s *git.Snapshot, send func(tea.Msg)) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	defer func() { _ = w.Close() }()
	_ = w.Add(s.GitDir)
	if s.GitDir != s.CommonDir {
		_ = w.Add(s.CommonDir)
	}
	refs := filepath.Join(s.CommonDir, "refs")
	watchRefs(ctx, w, refs)
	_ = w.Add(s.Dir)
	// 감시를 등록하는 동안 발생한 변경도 한 번 확인한다.
	changes := time.NewTimer(watchDelay)
	defer changes.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if !repoEvent(e, s.Dir) {
				continue
			}
			if e.Has(fsnotify.Create) && (e.Name == refs || strings.HasPrefix(e.Name, refs+string(filepath.Separator))) {
				watchRefs(ctx, w, e.Name)
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		case <-changes.C:
			send(repoChanged{})
			continue
		}
		changes.Reset(watchDelay)
	}
}

// repoEvent 는 Git 잠금 파일을 거르고 작업 트리 루트의 yarn.lock 같은 파일은 포함한다.
func repoEvent(e fsnotify.Event, dir string) bool {
	return e.Has(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) &&
		(!strings.HasSuffix(e.Name, ".lock") || filepath.Dir(e.Name) == dir)
}

// watchRefs 는 feature/foo 같은 하위 참조도 감시한다. 작업 트리 전체는 재귀 탐색하지 않는다.
func watchRefs(ctx context.Context, w *fsnotify.Watcher, root string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err == nil && d.IsDir() {
			if err := w.Add(path); err != nil {
				return filepath.SkipDir
			}
		}
		return nil
	})
}
