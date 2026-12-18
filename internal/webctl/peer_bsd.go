//go:build freebsd

package webctl

import (
	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
)

const (
	peerCheckable = true
	// The pid of the other end is not taken here (LOCAL_PEERPID is darwin's): the uid is
	// checked, the pid is not (design-socket.md 2.1).
	peerPIDCheckable = false
)

// peerUIDOf is the uid of the other end of the unix socket fd (LOCAL_PEERCRED).
func peerUIDOf(fd int) (int, error) {
	cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return -1, err
	}
	return int(cred.Uid), nil
}

func peerPIDOf(int) (int, error) { return -1, i18n.Errorf(tNoPeerPID) }
