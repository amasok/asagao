//go:build darwin || linux

package procid

import (
	"errors"
	"syscall"
)

// unread is what to make of the process pid, which could not be read: ErrGone only when the
// system says that there is none (signal 0 is not sent, it only asks).
func unread(pid int) error {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		return ErrGone
	}
	return ErrUnknown
}
