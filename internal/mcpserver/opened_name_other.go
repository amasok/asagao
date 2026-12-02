//go:build !darwin

package mcpserver

import "os"

// checkOpenedName: only macOS is known to answer a lookup with a file whose link count
// has already dropped (#126), and only it is asked (fgetattrlist).
func checkOpenedName(*os.File, string) error { return nil }
