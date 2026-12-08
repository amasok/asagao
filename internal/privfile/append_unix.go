//go:build unix

package privfile

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// AppendLockWait is how long AppendLine waits for the lock of the file: past it, the line
// is not written (another process holds the lock too long).
var AppendLockWait = 2 * time.Second

// appendLockPoll is how often the lock is tried again while AppendLine waits for it.
const appendLockPoll = 10 * time.Millisecond

// AppendLine appends line and a newline to the file at path (a path the user chose, such
// as [audit] file; Issue #190, design-file.md 6.1). The file is made 0600 if it is not
// there; the folder must be. It is written only when the name is not a symbolic link (the
// folders on the way may be), and the open file is a regular file of the user's, that no
// one else may read or write, that is not executable (Issue #204), with one name (a hard
// link's other name could be a file such as a shell's settings, which would get the line). Writers of other processes are kept
// apart by flock (waited for AppendLockWait), and the line goes out in one write, synced.
// line must not hold a newline. Nothing is ever truncated or removed.
func AppendLine(path string, line []byte) (err error) {
	if bytes.ContainsAny(line, "\n\r") {
		return i18n.Errorf(tAppendNewline)
	}
	// O_NONBLOCK: a FIFO with no reader fails to open, rather than waiting for one.
	// O_NOCTTY: a terminal named there does not become the process's (it is refused
	// after). os.OpenFile adds O_CLOEXEC.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0o600)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK) || isSymlink(path) {
			return i18n.Errorf(tAppendSymlink, path)
		}
		return err
	}
	defer func() {
		// joined only when closing fails: errors.Join(err, nil) would hide err's language
		if cerr := f.Close(); cerr != nil {
			err = errors.Join(err, cerr)
		}
	}()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if err := checkAppendFile(fi); err != nil {
		return i18n.Errorf(tAppendRefused, path, err)
	}
	if err := lockAppend(f); err != nil {
		return err
	}
	buf := make([]byte, 0, len(line)+1)
	buf = append(append(buf, line...), '\n')
	if err := writeOnce(f, buf); err != nil {
		return err
	}
	return f.Sync() // the lock goes with the close
}

// CheckAppend says whether AppendLine could write to path, without writing or making the
// file: the folder is there, and the file, if it is there, passes AppendLine's checks.
func CheckAppend(path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		dir, err := os.Stat(filepath.Dir(path))
		if err != nil {
			return err
		}
		if !dir.IsDir() {
			return i18n.Errorf(tDirNotDir, phrase{tAppendDirName}, filepath.Dir(path))
		}
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return i18n.Errorf(tAppendSymlink, path)
	}
	if err := checkAppendFile(fi); err != nil {
		return i18n.Errorf(tAppendRefused, path, err)
	}
	return nil
}

// checkAppendFile: a regular file, the user's, no one else's permissions, not executable,
// one name.
func checkAppendFile(fi os.FileInfo) error {
	if !fi.Mode().IsRegular() {
		return phrase{tAppendNotRegular}
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return phrase{tOwnerUnknown}
	case int(st.Uid) != os.Geteuid():
		return phrase{tAppendNotMine}
	case fi.Mode().Perm()&0o077 != 0:
		return phrase{tAppendOpen}
	case fi.Mode().Perm()&0o111 != 0:
		return phrase{tAppendExec} // a script, not a record (Issue #204)
	case st.Nlink != 1:
		return phrase{tAppendLinks}
	}
	return nil
}

// lockAppend takes f's exclusive flock, trying again until AppendLockWait has passed.
func lockAppend(f *os.File) error {
	deadline := time.Now().Add(AppendLockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, syscall.EINTR):
			continue
		case !errors.Is(err, syscall.EWOULDBLOCK):
			return err
		case time.Now().After(deadline):
			return i18n.Errorf(tAppendBusy)
		}
		time.Sleep(appendLockPoll)
	}
}

// writeOnce writes b with one write(2): a line is never split between two writes, so
// writers that do not lock (or a lock lost) cannot cut into it.
func writeOnce(f *os.File, b []byte) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var n int
	var werr error
	if err := rc.Write(func(fd uintptr) bool {
		for {
			n, werr = syscall.Write(int(fd), b)
			if !errors.Is(werr, syscall.EINTR) {
				return true
			}
		}
	}); err != nil {
		return err
	}
	if werr != nil {
		return werr
	}
	if n != len(b) {
		return i18n.Errorf(tAppendShort, n, len(b))
	}
	return nil
}

func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}
