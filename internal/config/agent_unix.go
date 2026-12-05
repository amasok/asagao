//go:build unix

package config

import (
	"io/fs"
	"os"
	"syscall"
)

// writableByOthers reports whether config.toml (fi, from the open file) is not the user's
// own, or can be written by its group or by anyone (design.md 2 章): then [agent] command,
// which asagao runs, could have been put there by someone else.
func writableByOthers(fi fs.FileInfo) bool {
	if fi.Mode().Perm()&0o022 != 0 {
		return true
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !ok || int(st.Uid) != os.Getuid()
}
