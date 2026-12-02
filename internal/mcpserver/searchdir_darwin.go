package mcpserver

import "golang.org/x/sys/unix"

// searchDirFlag opens a folder for searching only (no read permission needed).
const searchDirFlag = unix.O_SEARCH
