//go:build unix

package privfile

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestWriteFileRefusesFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	if err := WriteFile(fifo, []byte("{}")); err == nil {
		t.Error("a FIFO accepted")
	}
	noTemps(t, dir)
}
