//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// #114: the CLI's `task attach PATH` is typed by the user and not limited by the MCP
// policy: a symlink and a hard link still work, a FIFO is refused without waiting, and
// what is queued is the file's content.
func TestTaskAttachAttackPathKinds(t *testing.T) {
	path := relationsCLIEnv(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // the attachment copies must not land in the cache the dry-run tests check
	dir := t.TempDir()
	real := filepath.Join(dir, "real.txt")
	must(t, os.WriteFile(real, []byte("content"), 0o600))
	link := filepath.Join(dir, "link.txt")
	must(t, os.Symlink(real, link))
	hard := filepath.Join(dir, "hard.txt")
	must(t, os.Link(real, hard))
	for _, f := range []string{link, hard, filepath.Join(dir, ".hidden")} {
		if f == filepath.Join(dir, ".hidden") {
			must(t, os.WriteFile(f, []byte("h"), 0o600))
		}
		if out, err := runCLI(t, "task", "attach", "t1", f); err != nil {
			t.Errorf("attach %s: %v\n%s", f, err, out)
		}
	}
	if n := len(cliOps(t, path)); n != 3 {
		t.Errorf("queued %d, want 3", n)
	}
	fifo := filepath.Join(dir, "pipe")
	must(t, syscall.Mkfifo(fifo, 0o600))
	done := make(chan error, 1)
	go func() {
		_, err := runCLI(t, "task", "attach", "t1", fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was attached")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("attach of a FIFO waits")
	}
	if n := len(cliOps(t, path)); n != 3 {
		t.Errorf("queued %d after the FIFO, want 3", n)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
