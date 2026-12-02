//go:build unix

package mcpserver

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// openNoFollow opens path (absolute, with no symlink in it when it was checked) for
// reading, one folder at a time from /: each element is opened with openat(O_NOFOLLOW)
// in the folder opened before it, so a symlink anywhere in the path at the moment it is
// walked fails the open (#114, #124). A path walked as a string by the kernel follows a
// folder above the file replaced by a symlink to ~/.ssh after the check, and checking the
// path again afterwards is made at another moment, which a swap back can slip between.
// O_NONBLOCK: a FIFO swapped in does not make the open wait for a writer (it is refused
// as not a regular file afterwards).
func openNoFollow(path string) (*os.File, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) || clean == "/" {
		return nil, &os.PathError{Op: "open", Path: path, Err: errors.New("not an absolute path to a file")}
	}
	dir, err := openat(unix.AT_FDCWD, "/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: "/", Err: err}
	}
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	for i, name := range parts {
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		} else {
			flags |= unix.O_NONBLOCK
		}
		fd, err := openat(dir, name, flags)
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

func openat(dir int, name string, flags int) (int, error) {
	for {
		fd, err := unix.Openat(dir, name, flags, 0)
		if err != unix.EINTR {
			return fd, err
		}
	}
}
