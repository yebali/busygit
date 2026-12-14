//go:build !darwin

// Package ime 는 macOS 이외의 환경에서 아무 작업도 하지 않는다.
package ime

// Save 는 macOS 이외의 환경에서는 아무 작업도 하지 않는다.
func Save() {}

// ToASCII 는 macOS 이외의 환경에서는 아무 작업도 하지 않는다.
func ToASCII() {}

// Restore 는 macOS 이외의 환경에서는 아무 작업도 하지 않는다.
func Restore() {}
