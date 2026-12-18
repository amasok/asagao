//go:build !unix

package webctl

import (
	"io/fs"
	"net"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// asagao web is unix only (design.md 1 章): everything refuses here.

func Dir() (string, error) { return "", i18n.Errorf(tNotUnix) }

type Lock struct{}

func TryLock(string) (*Lock, bool, error) { return nil, false, i18n.Errorf(tNotUnix) }
func (l *Lock) Release()                  {}

type Listener struct{}

func Listen(string, func(string) (string, error)) (*Listener, error) {
	return nil, i18n.Errorf(tNotUnix)
}
func (l *Listener) Path() string { return "" }
func (l *Listener) Close()       {}

func OwnedByMe(fs.FileInfo) bool                            { return false }
func PrivateSubdir(string, string) (string, error)          { return "", i18n.Errorf(tNotUnix) }
func RemoveStaleSocket(string) error                        { return i18n.Errorf(tNotUnix) }
func PeerCheckable() bool                                   { return false }
func PeerPIDCheckable() bool                                { return false }
func PeerUID(*net.UnixConn) (int, error)                    { return -1, i18n.Errorf(tNoPeerCheck) }
func PeerPID(*net.UnixConn) (int, error)                    { return -1, i18n.Errorf(tNoPeerPID) }
func RequestURL(string, string) (string, error)             { return "", i18n.Errorf(tNotUnix) }
func WaitURL(string, string, time.Duration) (string, error) { return "", i18n.Errorf(tNotUnix) }
func Spawn() error                                          { return i18n.Errorf(tNotUnix) }
