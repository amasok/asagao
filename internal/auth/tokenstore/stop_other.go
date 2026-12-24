//go:build !darwin

package tokenstore

// StopKeychain has nothing to end: only on macOS does go-keyring start a program.
func StopKeychain() {}
