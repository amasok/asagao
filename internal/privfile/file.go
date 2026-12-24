package privfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// Replacing a file whole and reading one up to a limit, for asagao's own files (settings,
// tokens, approvals, downloads; Issue #384). The other packages do not do it themselves
// (archtest, files_test.go), so that all of them are as strong.

// Link says what Replace and ReadLimited do when the name is a symbolic link. There is no
// default: the zero value is an error.
type Link int

const (
	// FollowLink works on the file the link points to (settings kept in a dotfiles folder).
	FollowLink Link = iota + 1
	// RefuseLink does nothing and fails.
	RefuseLink
	// ReplaceLink puts the file in place of the link itself; what it points to is not
	// touched. Only for Replace.
	ReplaceLink
)

var errLinkChoice = errors.New("privfile: say what to do with a symbolic link")

// Replace replaces the file at path with b (0600), whole: b is written to a new temporary
// file of the same folder (a random name, made exclusively, so nothing there is reused or
// followed), synced, and renamed over the file, so that a reader or a crash finds the old
// file or the new one, and of writers at the same time one wins. The folder must be there,
// but with FollowLink the folder of the file written is made (0700). With RefuseLink, what
// is not a regular file is refused too.
func Replace(path string, link Link, b []byte) error { return replace(path, link, b, 0o600) }

func replace(path string, link Link, b []byte, mode fs.FileMode) (err error) {
	switch link {
	case FollowLink:
		if path, err = linkTarget(path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
	case RefuseLink:
		if err := checkReplaced(path); err != nil {
			return err
		}
	case ReplaceLink:
	default:
		return errLinkChoice
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, TempPrefix+"*") // O_EXCL, 0600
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// checkReplaced refuses a symbolic link at path, and what is not a regular file.
func checkReplaced(path string) error {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tSymlink, path)
	case !fi.Mode().IsRegular():
		return i18n.Errorf(tNotRegular, path)
	}
	return nil
}

// syncDir makes the rename in dir durable where the OS allows it (not on Windows).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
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

// RemoveTemps removes the temporary files that writes into dir (Replace, WriteFile) left
// when they were stopped; a young one may be a write going on, and stays.
func RemoveTemps(dir string) { (&Dir{path: dir}).removeTemps(time.Now().Add(-staleTemp)) }

// ErrTooLarge is a file longer than the limit it is read with.
var ErrTooLarge = errors.New("file too large")

// ErrSymlink is a symbolic link where none is followed (RefuseLink).
var ErrSymlink = errors.New("a symbolic link")

// ReadLimited reads the regular file at path whole, at most max bytes: a longer file is
// ErrTooLarge. What is not a regular file (a FIFO, a device, a folder) is ErrNotRegular,
// without waiting on it: it is looked at, opened without blocking, and looked at again. A
// symbolic link is followed (FollowLink) or is ErrSymlink (RefuseLink; where the system
// cannot open a file without following a link, only the look before finds it). No file is
// fs.ErrNotExist.
//
// check, when not nil, is asked about the open file before it is read (its owner and mode,
// say); its error is returned as it is. The FileInfo is the open file's; with ErrNotRegular
// it is what was found.
func ReadLimited(path string, link Link, max int64, check func(fs.FileInfo) error) ([]byte, fs.FileInfo, error) {
	return ReadLimitedHead(path, link, max, 0, check)
}

// ReadLimitedHead is ReadLimited, but with ErrTooLarge it also returns the first head bytes
// of the file, to say what the file is: of the same open file, as the path may name another
// by then (Issue #427).
func ReadLimitedHead(path string, link Link, max int64, head int, check func(fs.FileInfo) error) ([]byte, fs.FileInfo, error) {
	look, flags := os.Stat, os.O_RDONLY|openNoWait
	switch link {
	case FollowLink:
	case RefuseLink:
		look, flags = os.Lstat, flags|openNoFollow
	default:
		return nil, nil, errLinkChoice
	}
	// (looked at before it is opened too: opening a device may do something)
	fi, err := look(path)
	if err != nil {
		return nil, nil, err
	}
	if err := regular(path, fi); err != nil {
		return nil, fi, err
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		if link == RefuseLink && isLinkErr(err) {
			return nil, nil, fmt.Errorf("%s: %w", path, ErrSymlink)
		}
		return nil, nil, err
	}
	defer f.Close()
	if fi, err = f.Stat(); err != nil {
		return nil, nil, err
	}
	if err := regular(path, fi); err != nil {
		return nil, fi, err
	}
	if check != nil {
		if err := check(fi); err != nil {
			return nil, fi, err
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, fi, err
	}
	if int64(len(b)) > max {
		start := append([]byte(nil), b[:min(head, len(b))]...)
		clear(b) // (it may hold a secret)
		return start, fi, fmt.Errorf("%s: %w", path, ErrTooLarge)
	}
	return b, fi, nil
}

func regular(path string, fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%s: %w", path, ErrSymlink)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s: %w", path, ErrNotRegular)
	}
	return nil
}
