//go:build !unix

package cli

import "os"

// openNoBlock opens path to read (batch run checks before and after that it is a regular
// file).
func openNoBlock(path string) (*os.File, error) { return os.Open(path) }
