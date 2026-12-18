//go:build unix

package cli

import (
	"os"
	"syscall"
)

// openNoBlock opens path to read without following a symbolic link at its end and without
// waiting on a FIFO (batch run checks it is a regular file once it is open).
func openNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
}
