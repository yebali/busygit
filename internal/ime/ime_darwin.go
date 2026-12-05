// Package ime keeps the input method on English while busygit is running and restores the original input method on exit.
package ime

/*
#cgo LDFLAGS: -framework Carbon -framework CoreFoundation
#include <Carbon/Carbon.h>

static TISInputSourceRef saved = NULL;

static void imeSave(void) {
	if (saved == NULL) saved = TISCopyCurrentKeyboardInputSource();
}

// Don't hardcode the English input method by name (ABC, etc.); pick the most recently used ASCII layout.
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

var mu sync.Mutex // screen updates and signal handling can call it concurrently

// Save remembers the current input method. Calls after the first are ignored.
func Save() { mu.Lock(); defer mu.Unlock(); C.imeSave() }

// ToASCII switches to the English keyboard layout.
func ToASCII() { mu.Lock(); defer mu.Unlock(); C.imeASCII() }

// Restore switches back to the remembered input method. It does nothing before Save.
func Restore() { mu.Lock(); defer mu.Unlock(); C.imeRestore() }
