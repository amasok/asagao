//go:build !unix

package imageview

import (
	"os"

	"golang.org/x/term"
)

// stdoutSize is the size of the terminal on the standard output, without its pixels (they
// cannot be asked here).
func stdoutSize() (winsize, error) {
	cols, rows, err := term.GetSize(int(os.Stdout.Fd()))
	return winsize{cols: cols, rows: rows}, err
}
