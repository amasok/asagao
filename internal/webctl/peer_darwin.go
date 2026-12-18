//go:build darwin

package webctl

import "golang.org/x/sys/unix"

const (
	peerCheckable    = true
	peerPIDCheckable = true
)

// peerUIDOf is the uid of the other end of the unix socket fd (LOCAL_PEERCRED).
func peerUIDOf(fd int) (int, error) {
	cred, err := unix.GetsockoptXucred(fd, unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	if err != nil {
		return -1, err
	}
	return int(cred.Uid), nil
}

// peerPIDOf is the pid of the other end of the unix socket fd (LOCAL_PEERPID, darwin only).
func peerPIDOf(fd int) (int, error) {
	return unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
}
