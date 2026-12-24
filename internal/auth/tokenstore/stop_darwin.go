package tokenstore

import (
	"os"

	"golang.org/x/sys/unix"
)

// keychainProgram is what go-keyring reads and writes the keychain with, by the name the
// system lists it under (/usr/bin/security).
const keychainProgram = "security"

// StopKeychain ends the programs go-keyring started from this process that still run. With
// the keychain locked, one waits for the user's password, and goes on waiting when this
// process ends: go-keyring has no way to stop it (Issue #367, openspec/changes/
// chrome-extension-view design-pull.md 10.3). Only for a process that is about to end, or
// that does nothing else with the keychain: a save going on is ended too.
func StopKeychain() {
	ps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return
	}
	me := int32(os.Getpid())
	for _, p := range ps {
		if p.Eproc.Ppid == me && unix.ByteSliceToString(p.Proc.P_comm[:]) == keychainProgram {
			_ = unix.Kill(int(p.Proc.P_pid), unix.SIGKILL)
		}
	}
}
