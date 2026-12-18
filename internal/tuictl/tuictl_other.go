//go:build !unix

package tuictl

import (
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// A running TUI is reached through a unix socket (design-socket.md 4 章): everything refuses
// here. The TUI runs without a socket, and asagao open ends with KindNotRunning.

func Dir() (string, error) { return "", i18n.Errorf(tNotUnix) }

type NameLock struct{}

func (l *NameLock) Name() string { return "" }
func (l *NameLock) Release()     {}

func TryLockName(string, string) (*NameLock, int, error) { return nil, 0, i18n.Errorf(tNotUnix) }

type Deliver func(req Request, at time.Time, reply chan<- string)

type Options struct {
	Dir       string
	Info      Info
	LastInput func() time.Time
	Deliver   Deliver
	Lock      *NameLock
	OnEvent   func(Event)
}

type Listener struct{}

func Listen(Options) (*Listener, error) { return nil, i18n.Errorf(tNotUnix) }
func (l *Listener) Path() string        { return "" }
func (l *Listener) Close()              {}

func List(string, string) ([]Running, error) { return nil, i18n.Errorf(tNotUnix) }
func Send(Running, Request) Kind             { return KindNotRunning }
func SendNamed(string, string, string, Request) (Outcome, error) {
	return Outcome{}, i18n.Errorf(tNotUnix)
}
