//go:build unix

package repoctx

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO is refused without blocking on it.
func TestLoadRefusesFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	if _, err := Load(fifo); err == nil || !strings.Contains(err.Error(), "通常のファイル") {
		t.Errorf("fifo: %v", err)
	}
}

// A FIFO put in the file's place while it is being opened does not block the read either.
func TestLoadSwappedForFIFO(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	put := func(i int) {
		tmp := filepath.Join(dir, "tmp")
		if i%2 == 0 {
			_ = os.WriteFile(tmp, []byte(`{"project":"1"}`), 0o600)
		} else {
			_ = syscall.Mkfifo(tmp, 0o600)
		}
		_ = os.Rename(tmp, path)
	}
	put(1)
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Skip("no FIFO here")
	}
	const rounds = 2000
	loaded := make(chan struct{})
	go func() {
		defer close(loaded)
		for range rounds {
			_, _ = Load(path)
		}
	}()
	limit := time.After(30 * time.Second)
	for i := 0; ; i++ {
		select {
		case <-loaded:
			return
		case <-limit:
			t.Fatal("Load hangs on the FIFO")
		default:
			put(i)
		}
	}
}

type statInfo struct {
	os.FileInfo
	st *syscall.Stat_t
}

func (s statInfo) Sys() any { return s.st }

// Someone else's file is refused (it could be in a shared folder such as /tmp).
func TestOwnedByMe(t *testing.T) {
	me := uint32(os.Getuid())
	if !ownedByMe(statInfo{st: &syscall.Stat_t{Uid: me}}) || ownedByMe(statInfo{st: &syscall.Stat_t{Uid: me + 1}}) {
		t.Error("ownedByMe")
	}
}
