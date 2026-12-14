// Package ime 는 실행 중 영문 입력을 유지하고 종료할 때 원래 입력기를 복원한다.
package ime

/*
#cgo LDFLAGS: -framework Carbon -framework CoreFoundation
#include <Carbon/Carbon.h>

static TISInputSourceRef saved = NULL;

static void imeSave(void) {
	if (saved == NULL) saved = TISCopyCurrentKeyboardInputSource();
}

// 이름을 고정하지 않고 가장 최근에 사용한 ASCII 자판을 선택한다.
static void imeASCII(void) {
	TISInputSourceRef s = TISCopyCurrentASCIICapableKeyboardLayoutInputSource();
	if (s == NULL) return;
	TISSelectInputSource(s);
	CFRelease(s);
}

static void imeRestore(void) {
	if (saved != NULL) TISSelectInputSource(saved);
}
*/
import "C"

import "sync"

var mu sync.Mutex // 화면 갱신과 신호 처리에서 동시에 호출할 수 있다.

// Save 는 처음 호출될 때만 현재 입력기를 기억한다.
func Save() { mu.Lock(); defer mu.Unlock(); C.imeSave() }

// ToASCII 는 영문 자판으로 전환한다.
func ToASCII() { mu.Lock(); defer mu.Unlock(); C.imeASCII() }

// Restore 는 저장한 입력기를 복원한다. Save 전에는 아무 작업도 하지 않는다.
func Restore() { mu.Lock(); defer mu.Unlock(); C.imeRestore() }
