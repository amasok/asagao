package procid

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readable is ErrUnknown when /proc is not that of this process' pid namespace: the numbers
// in it would be of other processes.
func readable() error {
	if self, err := os.Readlink("/proc/self"); err != nil || self != strconv.Itoa(os.Getpid()) {
		return ErrUnknown
	}
	return nil
}

// look is the process pid as it is now (its start in clock ticks since the boot); ErrGone or
// ErrUnknown.
func look(pid int) (seen, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return seen{}, unread(pid)
	}
	p, ended, ok := parseStat(b)
	switch {
	case !ok:
		return seen{}, unread(pid)
	case ended:
		return seen{}, ErrGone
	}
	return p, nil
}

// image is the name of the file the process pid runs, "" when that cannot be read (another
// user's): a script's process has the name of the script, and its shell is only seen here.
func image(pid int) string {
	path, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return filepath.Base(strings.TrimSuffix(path, " (deleted)")) // (replaced since, by an update)
}

// parseStat reads a line of /proc/<pid>/stat (proc_pid_stat(5)): the process, and whether it
// ended (a zombie). One whose first thread ended while others run says Z too: it has more
// than one thread.
func parseStat(b []byte) (p seen, ended, ok bool) {
	// the name, in parentheses, may have spaces and parentheses itself
	from, to := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if from < 0 || to < from {
		return seen{}, false, false
	}
	f := bytes.Fields(b[to+1:]) // from the 3rd field, the state, on
	const state, parent, threads, started = 3 - 3, 4 - 3, 20 - 3, 22 - 3
	// (one more: the last field of a line cut short may be cut itself)
	if len(f) <= started+1 {
		return seen{}, false, false
	}
	n, err := strconv.Atoi(string(f[threads]))
	if err != nil {
		return seen{}, false, false
	}
	p.name = string(b[from+1 : to])
	if p.ppid, err = strconv.Atoi(string(f[parent])); err != nil {
		return seen{}, false, false
	}
	if p.start, err = strconv.ParseUint(string(f[started]), 10, 64); err != nil {
		return seen{}, false, false
	}
	switch string(f[state]) {
	case "Z", "X", "x":
		ended = n <= 1
	}
	return p, ended, true
}
