package cli

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// ptyName makes the terminal of the pty m usable, and gives its path.
func ptyName(m *os.File) (string, error) {
	fd := int(m.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		return "", err
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	return "/dev/pts/" + strconv.Itoa(n), err
}
