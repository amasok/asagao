//go:build unix

package mcpserver

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
)

// openNoFollow opens path (absolute, with no symlink in it when it was checked) for
// reading, one folder at a time from /: each element is opened with openat(O_NOFOLLOW)
// in the folder opened before it, so a symlink anywhere in the path at the moment it is
// walked fails the open (#114, #124). A path walked as a string by the kernel follows a
// folder above the file replaced by a symlink to ~/.ssh after the check, and checking the
// path again afterwards is made at another moment, which a swap back can slip between.
// The folders are opened for search only where the system can (searchDirFlag), so a
// folder that may be passed through but not listed (0711) still works.
// O_NONBLOCK: a FIFO swapped in does not make the open wait for a writer (it is refused
// as not a regular file afterwards).
func openNoFollow(path string) (*os.File, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return nil, &os.PathError{Op: "open", Path: path, Err: i18n.Errorf(tErrNotAbsoluteTo)}
	}
	dir, err := openDir(unix.AT_FDCWD, "/")
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: "/", Err: err}
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	for i, name := range parts {
		var fd int
		if i < len(parts)-1 {
			fd, err = openDir(dir, name)
		} else {
			fd, err = openat(dir, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK)
		}
		unix.Close(dir)
		if err != nil {
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		}
		dir = fd
	}
	// A regular file is read as an ordinary blocking file (os.NewFile would register a
	// non-blocking one with the poller).
	var st unix.Stat_t
	if err := unix.Fstat(dir, &st); err != nil {
		unix.Close(dir)
		return nil, &os.PathError{Op: "stat", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT == unix.S_IFREG {
		if err := unix.SetNonblock(dir, false); err != nil {
			unix.Close(dir)
			return nil, &os.PathError{Op: "open", Path: path, Err: err}
		}
	}
	return os.NewFile(uintptr(dir), path), nil
}

// openDir opens the folder name in dir, not following a symlink, for search only where
// the system has such a flag (else for reading). What is opened must be a folder.
func openDir(dir int, name string) (int, error) {
	const flags = unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := openat(dir, name, searchDirFlag|flags)
	if err == unix.EINVAL && searchDirFlag != unix.O_RDONLY { // an older kernel without it
		fd, err = openat(dir, name, unix.O_RDONLY|flags)
	}
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		unix.Close(fd)
		return -1, unix.ENOTDIR
	}
	return fd, nil
}

func openat(dir int, name string, flags int) (int, error) {
	for {
		fd, err := unix.Openat(dir, name, flags, 0)
		if err != unix.EINTR {
			return fd, err
		}
	}
}

// hitSymlink reports whether an open by openNoFollow failed on a symlink in the path
// (O_NOFOLLOW: ELOOP; a symlink where a folder was: ENOTDIR; EMLINK on some BSDs).
func hitSymlink(err error) bool {
	return errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EMLINK)
}
