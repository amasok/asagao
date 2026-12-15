//go:build unix

package approvalkey

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"
)

// openFlags make opening a link fail, and do not wait to open a FIFO (the file opened is
// checked to be a regular one).
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// checkPerms is whether the permission bits are checked.
const checkPerms = true

// ownedBy reports whether the file fi describes belongs to the user uid.
func ownedBy(fi fs.FileInfo, uid int) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// isLinkErr is the error of opening a link with O_NOFOLLOW (ELOOP; EMLINK on FreeBSD).
func isLinkErr(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}

// lockWait is how long lockFile waits for another process's lock.
const lockWait = 5 * time.Second

// lockFile takes the exclusive lock of f, waiting up to lockWait.
func lockFile(f *os.File) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			return nil, errBusy
		}
		time.Sleep(20 * time.Millisecond)
	}
}
