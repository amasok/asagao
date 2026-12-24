//go:build unix

package cli

import (
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Stopped by a signal (Ctrl-C), a dry run removes its copy before the process ends.
func TestDryRunRemovesCopyOnSignal(t *testing.T) {
	exited := make(chan struct{})
	old := exitOnSignal
	exitOnSignal = func() { close(exited) }
	t.Cleanup(func() { exitOnSignal = old })

	dir := t.TempDir()
	cp := filepath.Join(dir, dryRunPrefix+"x")
	if err := os.MkdirAll(filepath.Join(cp, "store.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	unwatch := removeOnSignal(cp)
	defer unwatch()
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the signal was not handled")
	}
	if _, err := os.Stat(cp); !os.IsNotExist(err) {
		t.Errorf("the copy is still there: %v", err)
	}
}

// Once the dry run is over, a signal is no longer taken by it.
func TestDryRunUnwatch(t *testing.T) {
	called := make(chan struct{}, 1)
	old := exitOnSignal
	exitOnSignal = func() { called <- struct{}{} }
	t.Cleanup(func() { exitOnSignal = old })
	// (the signal below must not end the tests)
	got := make(chan os.Signal, 1)
	signal.Notify(got, syscall.SIGINT)
	defer signal.Stop(got)
	cp := t.TempDir()
	unwatch := removeOnSignal(cp)
	const watching = "cli.removeOnSignal.func"
	poll.Until(t, "it watches", func() bool { return running(watching) })
	unwatch()
	unwatch() // twice is fine
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	<-got
	waitEnded(t, watching)
	select {
	case <-called:
		t.Fatal("exited")
	default:
	}
	if _, err := os.Stat(cp); err != nil {
		t.Errorf("removed after unwatch: %v", err)
	}
}
