// Package procid tells whether a process that ran before still runs, also when its number
// was given to another one since (Issue #372): agent wait --parent ends with the agent that
// started it. It only looks: it sends no signal and does not read the arguments of a process;
// the names, read to pass over the shells (Caller), stay in here.
package procid

import "errors"

var (
	// ErrGone: the process does not run (or is a zombie).
	ErrGone = errors.New("procid: no such process")
	// ErrUnknown: whether the process runs, or which one it is, cannot be told here.
	ErrUnknown = errors.New("procid: cannot tell whether the process runs")
)

// Process is a process as Find or Caller saw it: its number and when it started, which
// together no other one has.
type Process struct {
	pid int
	// start is when it started, in the unit of the system: only compared.
	start uint64
}

// PID is the number of the process.
func (p Process) PID() int { return p.pid }

// seen is what look reads of a process that runs. name is what the process chose.
type seen struct {
	start uint64
	ppid  int
	name  string
}

// Find is the process pid as it is now: ErrGone when it does not run (or is a zombie),
// ErrUnknown when that cannot be told here.
func Find(pid int) (Process, error) {
	if pid <= 0 { // (kill takes these for groups of processes)
		return Process{}, ErrUnknown
	}
	if err := readable(); err != nil {
		return Process{}, err
	}
	p, err := look(pid)
	if err != nil {
		return Process{}, err
	}
	return Process{pid: pid, start: p.start}, nil
}

// Gone reports whether p ended: what cannot be read now is not taken as an end.
func (p Process) Gone() bool {
	now, err := look(p.pid)
	if err != nil {
		return errors.Is(err, ErrGone)
	}
	return now.start != p.start
}
