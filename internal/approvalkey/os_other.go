//go:build !unix

package approvalkey

import (
	"io/fs"
	"os"
)

// openFlags is nothing here (the file is checked with Lstat first, and the open file is
// compared with it).
const openFlags = 0

// checkPerms is false where the mode's permission bits say nothing of who may read.
const checkPerms = false

// ownedBy is always true where the file's mode has no owner.
func ownedBy(fs.FileInfo, int) bool { return true }

func isLinkErr(error) bool { return false }

// lockFile does not lock here: the list is written by one process at a time in practice.
func lockFile(*os.File) (func(), error) { return func() {}, nil }
