package mcpserver

import "golang.org/x/sys/unix"

// searchDirFlag opens a folder for walking through only (no read permission needed); an
// O_PATH descriptor works as the folder of openat.
const searchDirFlag = unix.O_PATH
