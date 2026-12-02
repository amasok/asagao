//go:build !unix

package mcpserver

import "os"

// openNoFollow opens path for reading. There is no O_NOFOLLOW here: UploadPolicy.Open
// still compares the file opened with the one at the checked path.
func openNoFollow(path string) (*os.File, error) { return os.Open(path) }

// hitSymlink: os.Open follows symlinks here, so no open fails on one.
func hitSymlink(error) bool { return false }
