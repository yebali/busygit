package ime

import "testing"

// It doesn't hang even if the IME API is missing or fails, and Restore may be called any number of times.
func TestRestoreIsIdempotent(t *testing.T) {
	Restore() // before Save
	Save()
	Save() // the second is ignored
	Restore()
	Restore()
}
