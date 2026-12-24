//go:build windows

package tokenstore

import (
	"errors"
	"os"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
)

// privateDir creates dir (0700) if needed and makes it 0700 (see file_unix.go; on Windows
// the mode only sets whether it is read-only).
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if fi.Mode().Perm() != 0o700 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}

// readPrivate reads the token file at path: a regular file of at most maxTokenFile.
func readPrivate(path string) ([]byte, error) {
	b, st, err := privfile.ReadLimited(path, privfile.FollowLink, maxTokenFile, nil)
	switch {
	case errors.Is(err, privfile.ErrNotRegular):
		return nil, i18n.Errorf(tFileNotRegular, path, st.Mode().Type())
	case errors.Is(err, privfile.ErrTooLarge):
		return nil, i18n.Errorf(tFileTooLarge, path)
	}
	return b, err
}
