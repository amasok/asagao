//go:build unix

package imageview

import (
	"os"

	"golang.org/x/sys/unix"
)

// stdoutSize is the size of the terminal on the standard output.
func stdoutSize() (winsize, error) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return winsize{}, err
	}
	return winsize{cols: int(ws.Col), rows: int(ws.Row), xpixel: int(ws.Xpixel), ypixel: int(ws.Ypixel)}, nil
}
