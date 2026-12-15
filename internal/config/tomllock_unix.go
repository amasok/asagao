//go:build unix

package config

import (
	"errors"
	"os"
	"syscall"
)

// openNoBlock opens a FIFO without waiting for a writer (readLimited then refuses it).
const openNoBlock = syscall.O_NONBLOCK

func tryLockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errLockHeld
	}
	return err
}

func unlockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
