package privfile

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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
	return OpenDirAs(path, own, OutDir)
}

// Called is how the errors of OpenDirAs call the folder, and what they tell to do instead.
type Called struct {
	Name   string // "書き出しのフォルダ"
	Advice string // "書き出し専用のフォルダを作って渡してください"
}

// OutDir is the folder of asagao mcp --out-dir.
var OutDir = Called{Name: "書き出しのフォルダ", Advice: "書き出し専用のフォルダを作って渡してください"}

// OpenDirAs is OpenDir with the folder called as c says in its errors (#173: [agent]
// exchange_dir is checked the same way).
func OpenDirAs(path string, own []string, c Called) (*Dir, error) {
	name, advice := c.Name, c.Advice
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("%s %s が見つかりません: %w", name, path, err)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s %s はフォルダではありません", name, path)
	}
	if real == filepath.Dir(real) {
		return nil, fmt.Errorf("%sに / は使えません。%s", name, advice)
	}
	// compared as files, not as names: a case-insensitive file system has many names for one
	if home, err := os.UserHomeDir(); err == nil && under(home, fi) {
		return nil, fmt.Errorf("%sに、ホームフォルダとその上のフォルダは使えません。%s", name, advice)
	}
	for _, o := range own {
		if of, err := os.Stat(o); err == nil && under(real, of) {
			return nil, fmt.Errorf("%sに、asagao の設定・データのフォルダ (%s) は使えません", name, o)
		}
	}
	// not in a hidden folder at any level (~/.config/<tool>, <repo>/.claude, ...): other
	// tools' settings and keys are there, some of them 0600 .json files of the user's
	for _, c := range strings.Split(real, string(filepath.Separator)) {
		if strings.HasPrefix(c, ".") {
			return nil, fmt.Errorf("%sに、. で始まるフォルダ (ほかの道具の設定のフォルダなど) とその中は使えません。%s", name, advice)
		}
	}
	if inLibrary(real) {
		return nil, fmt.Errorf("%sに、~/Library とその中 (アプリの設定とデータ) は使えません。%s", name, advice)
	}
	if err := checkOwner(fi); err != nil {
		return nil, fmt.Errorf("%s %s: %w", name, path, err)
	}
	if _, err := os.Lstat(filepath.Join(real, ".git")); err == nil {
		return nil, fmt.Errorf("%sに .git があります (ワークスペースの根のようです)。中のファイルを書き換えないよう、%s", name, advice)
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
	if !d.same(root) {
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

// The files of a shared folder (#173, [agent] exchange_dir, openspec/changes/archive/2026-12-05-ask-agent
// design-folder.md): asagao writes a question into it, and whatever is on the other side
// writes the answer, so nothing found there is trusted. Each call opens the folder anew,
// must find it still the one checked, and stays inside it (os.Root). The names are the
// caller's to check.

// ErrMoved is a folder that is not the one checked any more.
var ErrMoved = errors.New("フォルダが、確かめたときのものではありません (動かされたか、置き換えられました)")

// ErrNotRegular is a file that is not a regular file: a symbolic link, a FIFO, a folder,
// also one put in place of the file between looking at it and opening it.
var ErrNotRegular = errors.New("not a regular file")

// ErrChanged is a file that changed between looking at it and opening it: another file
// put at its name, or one still being written. It may be read again later.
var ErrChanged = errors.New("the file changed while it was opened")

// betweenLookAndOpen, when set (tests only), runs in ReadFile between the look and the open.
var betweenLookAndOpen func()

// same reports whether root is still the folder checked.
func (d *Dir) same(root *os.Root) bool {
	now, err := root.Stat(".")
	return err == nil && os.SameFile(now, d.info)
}

func (d *Dir) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(d.path)
	if err != nil {
		return nil, err
	}
	if !d.same(root) {
		root.Close()
		return nil, ErrMoved
	}
	return root, nil
}

// Create writes b to a new file name in the folder (0600): into a temporary file, synced,
// then given the name. A name that is there already is not replaced (fs.ErrExist).
func (d *Dir) Create(name string, b []byte) (err error) {
	root, err := d.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmp := TempPrefix + hex.EncodeToString(rnd[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	// After a link the temporary name goes; after a rename there is none.
	defer func() { _ = root.Remove(tmp) }()
	if err := writeAll(f, b); err != nil {
		return err
	}
	// A link fails when the name is there, at once (a rename would replace it).
	err = root.Link(tmp, name)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// A file system without hard links: the name is looked at first, then renamed to.
	if _, lerr := root.Lstat(name); lerr == nil {
		return &os.PathError{Op: "create", Path: name, Err: fs.ErrExist}
	} else if !errors.Is(lerr, fs.ErrNotExist) {
		return lerr
	}
	return root.Rename(tmp, name)
}

// Lstat is the file name in the folder, a symbolic link not followed.
func (d *Dir) Lstat(name string) (os.FileInfo, error) {
	root, err := d.openRoot()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Lstat(name)
}

// ReadFile reads the regular file name in the folder: at most max+1 bytes (more than max
// means it was bigger), and what it was when opened. A symbolic link, or what is not a
// regular file, is refused (ErrNotRegular): it is opened without waiting (a FIFO put in
// its place after the look does not stop the read). What was opened must be the regular
// file looked at, of the same size, else nothing is read (ErrChanged).
func (d *Dir) ReadFile(name string, max int64) ([]byte, os.FileInfo, error) {
	root, err := d.openRoot()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	before, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	if betweenLookAndOpen != nil {
		betweenLookAndOpen()
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	if !os.SameFile(fi, before) || fi.Size() != before.Size() {
		return nil, nil, ErrChanged
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, nil, err
	}
	return b, fi, nil
}

// Remove removes the file name from the folder (a symbolic link itself, not what it
// points at).
func (d *Dir) Remove(name string) error {
	root, err := d.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(name)
}

// Sweep removes the files whose names match and that were last changed before before,
// and returns how many matching names are left. Folders are neither removed nor counted.
func (d *Dir) Sweep(match func(string) bool, before time.Time) (left int, err error) {
	root, err := d.openRoot()
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	names, err := dir.Readdirnames(-1)
	dir.Close()
	if err != nil {
		return 0, err
	}
	for _, nm := range names {
		if !match(nm) {
			continue
		}
		fi, err := root.Lstat(nm)
		if err != nil || fi.IsDir() {
			continue
		}
		if fi.ModTime().Before(before) && root.Remove(nm) == nil {
			continue
		}
		left++
	}
	return left, nil
}
