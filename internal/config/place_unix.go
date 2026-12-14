//go:build unix

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxLinks is how many symbolic links placeUnsafe follows on the way to the settings.
const maxLinks = 40

// placeUnsafe reports whether someone else could put another config.toml at path, or take
// it away: config.toml is a symbolic link, the settings folder is a link, or, walking the
// path from / one name at a time (following the links on the way, as approvalkey's
// checkDir lets the folders above be links), a folder a name is looked up in can be
// changed by someone else, or the settings folder (where it really is) is not the user's
// or can be written by its group or by anyone. Anything that cannot be looked at counts as
// unsafe. A folder that does not exist yet is not: the walk stops at the first name that
// is not there, the folders before it having been looked at.
func placeUnsafe(path string) bool {
	path, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	for _, p := range []string{path, filepath.Dir(path)} {
		fi, err := os.Lstat(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) || err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	real, unsafe := walk(filepath.Dir(path))
	if unsafe || real == "" {
		return unsafe
	}
	fi, err := os.Stat(real)
	return err != nil || !fi.IsDir() || !ownedByUser(fi) || fi.Mode().Perm()&0o022 != 0
}

// walk goes down dir (an absolute path) from / a name at a time, checking each folder a
// name is looked up in (lookupUnsafe) and following links. It returns where dir really is
// ("" when a name on the way does not exist), or unsafe.
func walk(dir string) (real string, unsafe bool) {
	names := split(dir)
	cur, links := "/", 0
	for len(names) > 0 {
		name := names[0]
		names = names[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		if lookupUnsafe(cur) {
			return "", true
		}
		next := filepath.Join(cur, name)
		fi, err := os.Lstat(next)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", false
		case err != nil:
			return "", true
		case fi.Mode()&fs.ModeSymlink != 0:
			links++
			if links > maxLinks {
				return "", true
			}
			to, err := os.Readlink(next)
			if err != nil {
				return "", true
			}
			if filepath.IsAbs(to) {
				cur = "/"
			}
			names = append(split(to), names...)
		case fi.IsDir():
			cur = next
		default:
			return "", true
		}
	}
	return cur, false
}

func split(p string) []string { return strings.Split(p, string(filepath.Separator)) }

// lookupUnsafe reports whether dir (a real path, without links) can be changed by someone
// else: not a folder of the user's or of root, or writable by its group or by anyone
// without the sticky bit (/tmp's: others cannot rename what is not theirs).
func lookupUnsafe(dir string) bool {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return true
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || (int(st.Uid) != os.Getuid() && st.Uid != 0) {
		return true
	}
	return fi.Mode().Perm()&0o022 != 0 && fi.Mode()&fs.ModeSticky == 0
}

// ownedByUser reports whether fi is the user's own.
func ownedByUser(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
