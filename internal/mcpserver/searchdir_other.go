//go:build unix && !linux && !darwin

package mcpserver

import "golang.org/x/sys/unix"

// searchDirFlag: folders are opened for reading here.
const searchDirFlag = unix.O_RDONLY
