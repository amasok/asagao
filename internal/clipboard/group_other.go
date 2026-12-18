//go:build !unix

package clipboard

import "os/exec"

// inGroup: no process groups here (no command is run on Windows either: findCommand finds
// none); exec.CommandContext stops the command itself.
func inGroup(*exec.Cmd) {}
