package privfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Dir is the folder the MCP server writes out's files into (#163, design.md 5 章): the one
// the user named when starting it (asagao mcp --out-dir), and only by a plain file name,
// which comes from an agent and is not trusted.
type Dir struct {
	path  string      // its real path
	shown string      // as it was named (absolute)
	info  os.FileInfo // what it was when checked, so a folder put in its place is noticed
}

// MaxSize is the most a file written into a Dir may hold.
const MaxSize = 64 << 20

// MaxFiles is how many .json files a Dir may hold before a new name is refused (a name
// written before can still be written again).
const MaxFiles = 200

// OpenDir checks path for writing into (asagao mcp --out-dir): an existing folder, not /,
// the home folder or a folder above it, nor in (or at) any of own (asagao's own folders),
// owned by the user and writable by no one else, its name not starting with ".", without
// .git in it. It removes the temporary files a write that was stopped left there.
func OpenDir(path string, own []string) (*Dir, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("書き出しのフォルダ %s が見つかりません: %w", path, err)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("書き出しのフォルダ %s はフォルダではありません", path)
	}
	if real == filepath.Dir(real) {
		return nil, errors.New("書き出しのフォルダに / は使えません。書き出し専用のフォルダを作って渡してください")
	}
	// compared as files, not as names: a case-insensitive file system has many names for one
	if home, err := os.UserHomeDir(); err == nil && under(home, fi) {
		return nil, errors.New("書き出しのフォルダに、ホームフォルダとその上のフォルダは使えません。書き出し専用のフォルダを作って渡してください")
	}
	for _, o := range own {
		if of, err := os.Stat(o); err == nil && under(real, of) {
			return nil, fmt.Errorf("書き出しのフォルダに、asagao の設定・データのフォルダ (%s) は使えません", o)
		}
	}
	// not in a hidden folder at any level (~/.config/<tool>, <repo>/.claude, ...): other
	// tools' settings and keys are there, some of them 0600 .json files of the user's
	for _, c := range strings.Split(real, string(filepath.Separator)) {
		if strings.HasPrefix(c, ".") {
			return nil, errors.New("書き出しのフォルダに、. で始まるフォルダ (ほかの道具の設定のフォルダなど) とその中は使えません。書き出し専用のフォルダを作って渡してください")
		}
	}
	if inLibrary(real) {
		return nil, errors.New("書き出しのフォルダに、~/Library とその中 (アプリの設定とデータ) は使えません。書き出し専用のフォルダを作って渡してください")
	}
	if err := checkOwner(fi); err != nil {
		return nil, fmt.Errorf("書き出しのフォルダ %s: %w", path, err)
	}
	if _, err := os.Lstat(filepath.Join(real, ".git")); err == nil {
		return nil, errors.New("書き出しのフォルダに .git があります (ワークスペースの根のようです)。中のファイルを書き換えないよう、書き出し専用のフォルダを作って渡してください")
	}
	d := &Dir{path: real, shown: filepath.Clean(abs), info: fi}
	d.removeTemps(time.Now().Add(-staleTemp))
	return d, nil
}

// staleTemp is how old a temporary file is before OpenDir takes it for one a stopped write
// left (a younger one may be another server's write going on).
const staleTemp = 10 * time.Minute

// inLibrary reports whether real is ~/Library or in it (macOS's apps' settings and data).
func inLibrary(real string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	h, err := filepath.EvalSymlinks(home)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(h, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return strings.EqualFold(first, "Library")
}

// Path is the folder as --out-dir named it (made absolute): the path the files are told
// at, which a container sharing it sees.
func (d *Dir) Path() string { return d.shown }

// ErrName is a name Write does not take.
var ErrName = errors.New(`not a usable file name: use letters, digits, ".", "_" and "-" only (up to 100), ending in .json, not starting with "."`)

// ValidName reports whether name is one Write takes: [A-Za-z0-9._-], 1 to 100 of them,
// ending in .json, not starting with "." and without "..".
func ValidName(name string) error {
	if len(name) == 0 || len(name) > 100 || !strings.HasSuffix(name, ".json") ||
		strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return ErrName
	}
	for _, c := range name {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
		default:
			return ErrName
		}
	}
	return nil
}

// Write writes b to the file name in the folder, as WriteFile does (0600, replaced whole),
// and returns its path. Only a file asagao wrote is replaced (a regular file of the user's,
// 0600): the user's own files are not. The folder is opened anew each time
// and must still be the one checked; it may hold at most MaxFiles .json files.
func (d *Dir) Write(name string, b []byte) (_ string, err error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	if len(b) > MaxSize {
		return "", fmt.Errorf("the output is %d MiB, more than %d MiB: narrow the list (limit, project, section)", len(b)>>20, MaxSize>>20)
	}
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return "", fmt.Errorf("the output folder cannot be opened: %w", err)
	}
	defer root.Close()
	if now, err := root.Stat("."); err != nil || !os.SameFile(now, d.info) {
		return "", errors.New("the output folder is not the one asagao mcp --out-dir named any more (it was moved or replaced): nothing was written")
	}
	if fi, err := root.Lstat(name); err == nil {
		if err := ownExport(fi); err != nil {
			return "", fmt.Errorf("%s is there and %w: it is not replaced; use another name", name, err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	} else if n, err := countJSON(root); err != nil {
		return "", err
	} else if n >= MaxFiles {
		return "", fmt.Errorf("the output folder has %d .json files already: write over one of them, or remove some", n)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := TempPrefix + hex.EncodeToString(rnd[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	if err := writeAll(f, b); err != nil {
		return "", err
	}
	if err := root.Rename(tmp, name); err != nil {
		return "", err
	}
	return filepath.Join(d.shown, name), nil
}

// ownExport says why fi is not a file Write may replace.
func ownExport(fi os.FileInfo) error {
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return errors.New("is a symbolic link")
	case !fi.Mode().IsRegular():
		return errors.New("is not a regular file")
	case fi.Mode().Perm() != 0o600:
		return errors.New("is not 0600 (not a file asagao wrote)")
	}
	return checkOwnFile(fi)
}

func countJSON(root *os.Root) (int, error) {
	dir, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, nm := range names {
		if strings.HasSuffix(nm, ".json") {
			n++
		}
	}
	return n, nil
}

// removeTemps removes the temporary files of writes that were stopped: regular files last
// changed before before.
func (d *Dir) removeTemps(before time.Time) {
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return
	}
	names, _ := dir.Readdirnames(-1)
	dir.Close()
	for _, nm := range names {
		if strings.HasPrefix(nm, TempPrefix) {
			if fi, err := root.Lstat(nm); err == nil && fi.Mode().IsRegular() && fi.ModTime().Before(before) {
				_ = root.Remove(nm)
			}
		}
	}
}

// under reports whether the folder dir is p or one of the folders p is in (p's real path
// walked up to /).
func under(p string, dir os.FileInfo) bool {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return false
	}
	for {
		if fi, err := os.Stat(r); err == nil && os.SameFile(fi, dir) {
			return true
		}
		up := filepath.Dir(r)
		if up == r {
			return false
		}
		r = up
	}
}
