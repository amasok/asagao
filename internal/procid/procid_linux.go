package procid

import (
	"bytes"
	"os"
	"strconv"
)

// readable is ErrUnknown when /proc is not that of this process' pid namespace: the numbers
// in it would be of other processes.
func readable() error {
	if self, err := os.Readlink("/proc/self"); err != nil || self != strconv.Itoa(os.Getpid()) {
		return ErrUnknown
	}
	return nil
}

// look is when the process pid started, in clock ticks since the boot; ErrGone or
// ErrUnknown.
func look(pid int) (uint64, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, unread(pid)
	}
	start, ended, ok := parseStat(b)
	switch {
	case !ok:
		return 0, unread(pid)
	case ended:
		return 0, ErrGone
	}
	return start, nil
}

// parseStat reads a line of /proc/<pid>/stat (proc_pid_stat(5)): when the process started,
// and whether it ended (a zombie). One whose first thread ended while others run says Z too:
// it has more than one thread.
func parseStat(b []byte) (start uint64, ended, ok bool) {
	// the name, in parentheses, may have spaces and parentheses itself
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, false, false
	}
	f := bytes.Fields(b[i+1:]) // from the 3rd field, the state, on
	const state, threads, started = 3 - 3, 20 - 3, 22 - 3
	// (one more: the last field of a line cut short may be cut itself)
	if len(f) <= started+1 {
		return 0, false, false
	}
	n, err := strconv.Atoi(string(f[threads]))
	if err != nil {
		return 0, false, false
	}
	if start, err = strconv.ParseUint(string(f[started]), 10, 64); err != nil {
		return 0, false, false
	}
	switch string(f[state]) {
	case "Z", "X", "x":
		ended = n <= 1
	}
	return start, ended, true
}
