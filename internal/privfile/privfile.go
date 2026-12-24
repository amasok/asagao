// Package privfile writes the files asagao exports (local export, task list --output,
// MCP's out): readable by the user only (0600), never through a symbolic link, and
// replaced whole, so that a reader never sees one half written (#163, #164).
package privfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/amasok/asagao/internal/i18n"
)

// TempPrefix starts the name of the temporary file an export is written to before it
// replaces the file at its name.
const TempPrefix = ".asagao-tmp-"

// WriteFile writes b to path (a path the user gave): into a temporary file of the same
// folder, then renamed over path. A symbolic link at path, or what is not a regular file,
// is refused; the folders on the way may be links (the user chose the path). The file
// that was at path is replaced, not written into (a hard link's other names keep their
// contents). The folder must be there.
func WriteFile(path string, b []byte) error { return write(path, b, 0o600) }

// WriteExecutable is WriteFile for a program only the user may read, change and run (0700).
func WriteExecutable(path string, b []byte) error { return write(path, b, 0o700) }

func write(path string, b []byte, mode fs.FileMode) (err error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return i18n.Errorf(tSymlink, path)
		}
		if !fi.Mode().IsRegular() {
			return i18n.Errorf(tNotRegular, path)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), TempPrefix+"*") // O_EXCL, 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if err := writeAll(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeAll writes b to f, made mode, synced and closed.
func writeAll(f *os.File, b []byte, mode fs.FileMode) (err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}
