package tokenstore

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// StopKeychain ends the children named as the keychain's program, and no other. The program
// here is a stand-in that runs until its input ends, answering with what it reads: a copy
// of this test under that name (the real one is never run).
func TestStopKeychain(t *testing.T) {
	if os.Getenv("ASAGAO_TEST_ECHO") != "" {
		_, _ = io.Copy(os.Stdout, os.Stdin)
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
	type child struct {
		cmd *exec.Cmd
		in  io.Writer
		out io.Reader
	}
	start := func(name string) child {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, b, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(path, "-test.run=^TestStopKeychain$")
		cmd.Env = append(os.Environ(), "ASAGAO_TEST_ECHO=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return child{cmd, in, out}
	}
	keychain, other := start(keychainProgram), start("another")
	defer func() { _ = other.cmd.Process.Kill(); _ = other.cmd.Wait() }()
	StopKeychain()
	ended := make(chan error, 1)
	go func() { ended <- keychain.cmd.Wait() }()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("it ended by itself")
		}
	case <-time.After(10 * time.Second):
		t.Error("it still runs")
		_ = keychain.cmd.Process.Kill()
		<-ended
	}
	// The other one still answers.
	answer := make([]byte, len("ping\n"))
	if _, err := io.WriteString(other.in, "ping\n"); err != nil {
		t.Errorf("another program was ended: %v", err)
	} else if _, err := io.ReadFull(other.out, answer); err != nil || string(answer) != "ping\n" {
		t.Errorf("another program was ended: %q, %v", answer, err)
	}
}
