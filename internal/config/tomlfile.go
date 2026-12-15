package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// The TOML files that asagao rewrites itself (searches.toml, views.toml) are written the
// same way: one change at a time under a lock file next to them, through a temporary file
// in the same folder that is renamed over the file, following a symbolic link to the file
// it points to.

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

// maxLinkHops is how many symbolic links linkTarget follows to the file.
const maxLinkHops = 40

// linkTarget is the file path names, following symbolic links (also one that points to a
// file not made yet).
func linkTarget(path string) (string, error) {
	for range maxLinkHops {
		fi, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		to, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	return "", fmt.Errorf("%s: too many symbolic links", path)
}

// replaceFile replaces the file at path (following symbolic links, linkTarget) with
// header and then body: it writes a temporary file (0600, named after pattern, as
// os.CreateTemp takes it) in the same folder, syncs it, and renames it over the file, so
// a crash leaves the old file or the new one. It does not take the lock.
func replaceFile(path, pattern, header string, body []byte) error {
	path, err := linkTarget(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.WriteString(header); err != nil {
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	done = true
	syncDir(dir)
	return nil
}

// errFileTooLarge is what readLimited returns for a file longer than its limit.
var errFileTooLarge = errors.New("file too large")

// readLimited reads the regular file at path (following symbolic links), at most limit
// bytes: a longer file is errFileTooLarge. A file that is not a regular file (a FIFO, a
// device, a folder) is an error, without waiting on it: it is opened without blocking and
// checked before it is read. No file is fs.ErrNotExist.
func readLimited(path string, limit int64) ([]byte, error) {
	// (checked before it is opened too: opening a device may do something)
	if fi, err := os.Stat(path); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoBlock, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: %w", path, errFileTooLarge)
	}
	return b, nil
}

// syncDir makes the rename in dir durable where the OS allows it (not on Windows).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
