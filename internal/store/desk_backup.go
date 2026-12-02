package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
)

// The files the desk keeps what it deletes and what it overwrites in (Issue #99, design.md
// 5 章): backups/desk-deleted.jsonl and backups/desk-overwritten.jsonl, one JSON value per
// line, appended to. The use cases (internal/app) make the lines; the store only writes
// and reads the files, as it writes the reset's backup (ResetWithBackup).
//
// A file does not grow without end (Issue #119: an agent may create and delete, or
// overwrite, again and again): before a line is appended to a file that already has
// deskBackupMaxLines lines, or that the line would take past deskBackupMaxBytes, the file
// is renamed to its older one (desk-deleted.1.jsonl, replacing the one there) and a new
// file is begun. So the two files keep at least the newest deskBackupMaxLines lines (as
// many as 手元の動き keeps activity rows) unless the lines are large, and take at most about
// twice deskBackupMaxBytes (or twice the largest line, when a line alone is larger).
// DeskReadBackup reads both.

var (
	// deskBackupMaxLines is the most lines a backup file has before it is turned over.
	deskBackupMaxLines = desk.ActivityKept
	// deskBackupMaxBytes is the most bytes a backup file has before it is turned over.
	deskBackupMaxBytes int64 = 8 << 20
)

// deskBackupLock is the lock file in the backup dir that the writers and readers of the
// backup files take, so that a turn over (two renames' worth of state) is not seen half
// done nor done twice by two processes (TUI, CLI, MCP server).
const deskBackupLock = ".desk-backup.lock"

// DeskBackupOlder is the name of the older file of the backup file name: desk-deleted.jsonl
// → desk-deleted.1.jsonl.
func DeskBackupOlder(name string) string {
	ext := filepath.Ext(name)
	return strings.TrimSuffix(name, ext) + ".1" + ext
}

// lockDeskBackup takes the lock of the backup files in dir (made 0700 when need be).
func lockDeskBackup(dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, deskBackupLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = unlockFile(f)
		f.Close()
	}, nil
}

// regularBackup returns the size of the backup file at path, 0 when there is none. A
// symbolic link or anything else that is not a regular file is an error: what is kept is
// not written through it (nor read through it).
func regularBackup(path string) (int64, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() {
		return 0, fmt.Errorf("バックアップのファイル %s がふつうのファイルではありません (シンボリックリンクなど)。どけてからやり直してください", path)
	}
	return fi.Size(), nil
}

// turnOver renames the backup file at path to its older one when appending line would
// take it past deskBackupMaxLines or deskBackupMaxBytes. The caller holds the lock.
func turnOver(dir, name string, line []byte) error {
	path := filepath.Join(dir, name)
	size, err := regularBackup(path)
	if err != nil || size == 0 {
		return err
	}
	full := size+int64(len(line))+1 > deskBackupMaxBytes
	if !full {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		full = bytes.Count(data, []byte("\n")) >= deskBackupMaxLines
	}
	if !full {
		return nil
	}
	// The rename replaces the older file (a link there is replaced, not written through).
	return os.Rename(path, filepath.Join(dir, DeskBackupOlder(name)))
}

// DeskAppendBackup appends line (one JSON value, without a newline) to the file name in
// dir, creating dir (0700) and the file (0600) when need be, and syncs it to the disk
// before it returns the file's path. The file is turned over first when it is full (see
// above). A line that is not written whole is an error: the caller then does not delete
// (or overwrite) what it was to keep.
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
	unlock, err := lockDeskBackup(dir)
	if err != nil {
		return "", err
	}
	defer unlock()
	if err := turnOver(dir, name, line); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if _, err := regularBackup(path); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	// What was opened is what was checked (no link put there since).
	if fi, err := f.Stat(); err != nil {
		f.Close()
		return "", err
	} else if li, err := os.Lstat(path); err != nil || !os.SameFile(fi, li) {
		f.Close()
		return "", fmt.Errorf("バックアップのファイル %s が書く間に差し替えられました", path)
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

// DeskReadBackup returns the lines of the file name in dir and of its older one, oldest
// first (none when there is no such file yet). Empty lines are left out.
func (s *Store) DeskReadBackup(dir, name string) ([][]byte, error) {
	if dir == "" {
		return nil, errors.New("バックアップ先 (backups) が決まっていません")
	}
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return nil, fmt.Errorf("backup file %q: not a file name", name)
	}
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // nothing kept yet; the dir is not made only to read
	}
	unlock, err := lockDeskBackup(dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var out [][]byte
	for _, n := range []string{DeskBackupOlder(name), name} {
		path := filepath.Join(dir, n)
		if size, err := regularBackup(path); err != nil {
			return nil, err
		} else if size == 0 {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		for _, l := range bytes.Split(data, []byte("\n")) {
			if l = bytes.TrimSpace(l); len(l) > 0 {
				out = append(out, l)
			}
		}
	}
	return out, nil
}
