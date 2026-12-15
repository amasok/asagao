//go:build !unix

package webctl

import (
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

func RequestURL(string, string) (string, error)             { return "", i18n.Errorf(tNotUnix) }
func WaitURL(string, string, time.Duration) (string, error) { return "", i18n.Errorf(tNotUnix) }
func Spawn() error                                          { return i18n.Errorf(tNotUnix) }
