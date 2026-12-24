package tokenstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// StopKeychain ends the children named as the keychain's program, and no other. The program
// here is a slow stand-in: a copy of this test under that name (the real one is never run).
func TestStopKeychain(t *testing.T) {
	if os.Getenv("ASAGAO_TEST_SLOW") != "" {
		time.Sleep(time.Minute)
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	start := func(name string) (*exec.Cmd, chan error) {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, b, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(path, "-test.run=^TestStopKeychain$")
		cmd.Env = append(os.Environ(), "ASAGAO_TEST_SLOW=1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		return cmd, done
	}
	_, slow := start(keychainProgram)
	other, stays := start("another")
	defer func() { _ = other.Process.Kill(); <-stays }()
	StopKeychain()
	select {
	case err := <-slow:
		if err == nil {
			t.Error("it ended by itself")
		}
	case <-time.After(10 * time.Second):
		t.Error("it still runs")
	}
	select {
	case err := <-stays:
		t.Errorf("another program was ended: %v", err)
		stays <- nil
	case <-time.After(200 * time.Millisecond):
	}
}
