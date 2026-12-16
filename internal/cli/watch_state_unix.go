//go:build unix

package cli

import (
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/amasok/asagao/internal/i18n"
)

// openNoFollow opens path with O_NOFOLLOW|O_NONBLOCK (a symbolic link is refused, a FIFO
// does not block) and checks that it is a regular file (design 4.2).
func openNoFollow(path string, flag int, perm os.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, perm)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK) { // (EMLINK: FreeBSD's)
			return nil, i18n.Errorf(tWatchStateLink, path)
		}
		if errors.Is(err, syscall.ENXIO) { // a FIFO without a reader, a socket
			return nil, i18n.Errorf(tWatchStateNotFile, path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, i18n.Errorf(tWatchStateNotFile, path)
	}
	return f, nil
}

// readWatchState reads the state file at path (fs.ErrNotExist when there is none).
func readWatchState(path string) ([]byte, error) {
	f, err := openNoFollow(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readAtMost(f, path)
}

// lockWatchState takes the flock of the lock file at path, made 0600 when not there:
// refused at once when another watch holds it.
func lockWatchState(path string) (io.Closer, error) {
	f, err := openNoFollow(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, i18n.Errorf(tWatchStateBusy, path)
		}
		return nil, err
	}
	return f, nil
}
