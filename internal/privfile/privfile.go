// Package privfile writes the files asagao exports (local export, task list --output,
// MCP's out) and its own (settings, tokens, downloads; file.go): readable by the user only
// (0600) and replaced whole, so that a reader never sees one half written (#163, #164). An
// export never goes through a symbolic link; for asagao's own files the caller says what to
// do with one (Link).
package privfile

import (
	"errors"
	"io/fs"
	"os"
)

// TempPrefix starts the name of the temporary file a file is written to before it
// replaces the file at its name.
const TempPrefix = ".asagao-tmp-"

// WriteFile writes b to path (a path the user gave): into a temporary file of the same
// folder, then renamed over path. A symbolic link at path, or what is not a regular file,
// is refused; the folders on the way may be links (the user chose the path). The file
// that was at path is replaced, not written into (a hard link's other names keep their
// contents). The folder must be there.
func WriteFile(path string, b []byte) error { return replace(path, RefuseLink, b, 0o600) }

// WriteExecutable is WriteFile for a program only the user may read, change and run (0700).
func WriteExecutable(path string, b []byte) error { return replace(path, RefuseLink, b, 0o700) }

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
