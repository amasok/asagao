//go:build unix

package privfile

import (
	"errors"
	"syscall"
)

const (
	// openNoWait opens a FIFO without waiting for a writer, and a terminal without making
	// it the controlling one (ReadLimited then refuses them).
	openNoWait = syscall.O_NONBLOCK | syscall.O_NOCTTY
	// openNoFollow makes opening a symbolic link fail (isLinkErr).
	openNoFollow = syscall.O_NOFOLLOW
)

// isLinkErr is the error of opening a link with openNoFollow (ELOOP; EMLINK on FreeBSD).
func isLinkErr(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
