// Package privfile writes the files asagao exports (local export, task list --output,
// MCP's out): readable by the user only (0600), never through a symbolic link, and
// replaced whole, so that a reader never sees one half written (#163, #164).
package privfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// TempPrefix starts the name of the temporary file an export is written to before it
// replaces the file at its name.
const TempPrefix = ".asagao-tmp-"

// WriteFile writes b to path (a path the user gave): into a temporary file of the same
// folder, then renamed over path. A symbolic link at path, or what is not a regular file,
// is refused; the folders on the way may be links (the user chose the path). The file
// that was at path is replaced, not written into (a hard link's other names keep their
// contents). The folder must be there.
func WriteFile(path string, b []byte) (err error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s はシンボリックリンクです。リンク先を書き換えないよう、書き出しません（別のファイル名を指定してください）", path)
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s はふつうのファイルではないため、書き出しません", path)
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
	if err := writeAll(tmp, b); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// writeAll writes b to f, made 0600, synced and closed.
func writeAll(f *os.File, b []byte) (err error) {
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}
