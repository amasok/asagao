//go:build unix

package mcpserver

import (
	"os"
	"syscall"
)

// openNoFollow opens path for reading, failing if its last element is a symlink
// (O_NOFOLLOW): a file checked by UploadPolicy and then replaced by a symlink to
// ~/.ssh/id_ed25519 is not opened. O_NONBLOCK: a FIFO swapped in does not make the open
// wait for a writer (it is refused as not a regular file afterwards).
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
