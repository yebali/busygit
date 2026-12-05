//go:build !darwin

// Package ime does nothing when not on macOS.
package ime

func Save()    {}
func ToASCII() {}
func Restore() {}
