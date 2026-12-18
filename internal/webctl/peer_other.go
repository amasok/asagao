//go:build unix && !linux && !darwin && !freebsd

package webctl

import "github.com/amasok/asagao/internal/i18n"

// The other end of a socket is not checked here: the socket is not made (Listen refuses).
const (
	peerCheckable    = false
	peerPIDCheckable = false
)

func peerUIDOf(int) (int, error) { return -1, i18n.Errorf(tNoPeerCheck) }
func peerPIDOf(int) (int, error) { return -1, i18n.Errorf(tNoPeerPID) }
