//go:build !unix

package privfile

import (
	"errors"
	"os"
)

// checkOwner: the owner of a folder cannot be checked here, so none is used (#163: the
// MCP server's out is for unix only).
func checkOwner(os.FileInfo) error { return errors.New("この OS では使えません") }

func checkOwnFile(os.FileInfo) error { return errors.New("cannot be checked on this OS") }
