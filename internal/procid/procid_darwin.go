package procid

import "golang.org/x/sys/unix"

// zombie is SZOMB of <sys/proc.h>.
const zombie = 5

func readable() error { return nil }

// look is the process pid as it is now (its start in microseconds); ErrGone or ErrUnknown.
func look(pid int) (seen, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid { // (EIO when there is none)
		return seen{}, unread(pid)
	}
	if k.Proc.P_stat == zombie {
		return seen{}, ErrGone
	}
	return seen{
		start: uint64(k.Proc.P_starttime.Sec)*1e6 + uint64(k.Proc.P_starttime.Usec),
		ppid:  int(k.Eproc.Ppid),
		name:  unix.ByteSliceToString(k.Proc.P_comm[:]),
	}, nil
}

// image is not needed here: the name of a script's process is that of its shell already.
func image(int) string { return "" }
