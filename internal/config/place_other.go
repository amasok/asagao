//go:build !unix

package config

// placeUnsafe: owners and modes are not looked at here (as writableByOthers).
func placeUnsafe(string) bool { return false }
