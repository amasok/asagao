package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/asagao/internal/privfile"
)

// The TOML files that asagao rewrites itself (searches.toml, views.toml) are written the
// same way: one change at a time under a lock file next to them, replaced whole
// (replaceFile), following a symbolic link to the file it points to.

// tomlLockWait is how long a change of such a file waits for another one (another
// `asagao searches save`, say) to finish. A change takes milliseconds.
var tomlLockWait = 10 * time.Second

// errLockHeld is what tryLockFile returns while another process (or goroutine) holds it.
var errLockHeld = errors.New("lock held")

// lockTOML takes the lock file at path, waiting up to tomlLockWait, so that one change at
// a time reads and rewrites the file it guards; what names that file's contents in the
// error when the wait is over ("the saved searches"). The lock is released by unlock, or
// when the process exits.
func lockTOML(path, what string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(tomlLockWait)
	for {
		err := tryLockFile(f)
		if err == nil {
			return func() { _ = unlockFile(f); _ = f.Close() }, nil
		}
		if !errors.Is(err, errLockHeld) {
			_ = f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("%s: another change of %s is in progress", path, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// replaceFile replaces the file at path, or the one a symbolic link there points to (its
// folder is made when missing), with header and then body. It does not take the lock.
func replaceFile(path, header string, body []byte) error {
	return privfile.Replace(path, privfile.FollowLink, append([]byte(header), body...))
}

// readLimited reads the regular file at path (following symbolic links), at most limit
// bytes: a longer file is privfile.ErrTooLarge. No file is fs.ErrNotExist.
func readLimited(path string, limit int64) ([]byte, error) {
	b, _, err := privfile.ReadLimited(path, privfile.FollowLink, limit, nil)
	return b, err
}
