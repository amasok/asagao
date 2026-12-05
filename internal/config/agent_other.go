//go:build !unix

package config

import "io/fs"

// writableByOthers: the owner and the mode are not looked at here (the agent's command is
// not run on these systems: internal/agentask).
func writableByOthers(fs.FileInfo) bool { return false }
