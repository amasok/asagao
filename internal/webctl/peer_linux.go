//go:build linux

package webctl

import "golang.org/x/sys/unix"

const (
	peerCheckable    = true
	peerPIDCheckable = true
)

// peerUIDOf is the uid of the other end of the unix socket fd (SO_PEERCRED).
func peerUIDOf(fd int) (int, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return -1, err
	}
	return int(cred.Uid), nil
}

// peerPIDOf is the pid of the other end of the unix socket fd (SO_PEERCRED).
func peerPIDOf(fd int) (int, error) {
	cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil {
		return -1, err
	}
	return int(cred.Pid), nil
}
