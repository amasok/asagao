package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The files the desk keeps what it deletes and what it overwrites in (Issue #99, design.md
// 5 章): backups/desk-deleted.jsonl and backups/desk-overwritten.jsonl, one JSON value per
// line, appended to. The use cases (internal/app) make the lines; the store only writes
// and reads the files, as it writes the reset's backup (ResetWithBackup).

// DeskAppendBackup appends line (one JSON value, without a newline) to the file name in
// dir, creating dir (0700) and the file (0600) when need be, and syncs it to the disk
// before it returns the file's path. A line that is not written whole is an error: the
// caller then does not delete (or overwrite) what it was to keep.
func (s *Store) DeskAppendBackup(dir, name string, line []byte) (string, error) {
	if dir == "" {
		return "", errors.New("バックアップ先 (backups) が決まっていません")
	}
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("backup file %q: not a file name", name)
	}
	if bytes.ContainsAny(line, "\n\r") || len(line) == 0 {
		return "", errors.New("a backup line must be one line")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	if err := f.Chmod(0o600); err != nil { // a file made by hand keeps no wider mode
		f.Close()
		return "", err
	}
	if _, err := f.Write(append(append([]byte{}, line...), '\n')); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

// DeskReadBackup returns the lines of the file name in dir, oldest first (none when there
// is no such file yet). Empty lines are left out.
func (s *Store) DeskReadBackup(dir, name string) ([][]byte, error) {
	if dir == "" {
		return nil, errors.New("バックアップ先 (backups) が決まっていません")
	}
	if name == "" || name != filepath.Base(name) {
		return nil, fmt.Errorf("backup file %q: not a file name", name)
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out [][]byte
	for _, l := range bytes.Split(data, []byte("\n")) {
		if l = bytes.TrimSpace(l); len(l) > 0 {
			out = append(out, l)
		}
	}
	return out, nil
}
