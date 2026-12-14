//go:build unix

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// placeUnsafe reports whether someone else could put another config.toml at path, or take
// it away: config.toml is a symbolic link, the settings folder is a link, or the folder (as
// approvalkey's checkDir: where it really is, the folders above it may be links) is not the
// user's or can be written by its group or by anyone, or a folder above it can be changed by
// someone else (renaming the settings folder away). Anything that cannot be looked at counts
// as unsafe. A folder that does not exist yet is not: the nearest one above it is looked at.
func placeUnsafe(path string) bool {
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return true
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true
	}
	dir := filepath.Dir(path)
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return aboveUnsafe(dir)
	}
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return true
	}
	if fi, err = os.Stat(real); err != nil || !fi.IsDir() || !ownedByUser(fi) || fi.Mode().Perm()&0o022 != 0 {
		return true
	}
	return chainUnsafe(filepath.Dir(real))
}

// aboveUnsafe looks at the nearest folder above dir that exists (where it really is) and
// the folders above that.
func aboveUnsafe(dir string) bool {
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return true
		}
		dir = parent
		_, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return true
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return true
		}
		return chainUnsafe(real)
	}
}

// chainUnsafe reports whether dir (a real path, without links) or a folder above it can be
// changed by someone else: not a folder of the user's or of root, or writable by its group
// or by anyone without the sticky bit (/tmp's: others cannot rename what is not theirs).
func chainUnsafe(dir string) bool {
	for {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			return true
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || (int(st.Uid) != os.Getuid() && st.Uid != 0) {
			return true
		}
		if fi.Mode().Perm()&0o022 != 0 && fi.Mode()&fs.ModeSticky == 0 {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// ownedByUser reports whether fi is the user's own.
func ownedByUser(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
