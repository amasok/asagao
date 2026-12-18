//go:build unix

package clipboard

import (
	"os/exec"
	"syscall"
)

// inGroup runs cmd in a process group of its own, and makes stopping it (the time is up,
// or the caller cancelled) send SIGKILL to the whole group: a child that wl-copy, xclip or
// xsel forked before getting stuck goes too (Issue #289). When the command ends by itself
// the group is left alone: the child that keeps serving the clipboard is how they work.
func inGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// Setpgid: the group's id is the leader's pid.
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
