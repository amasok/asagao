package procid

import "golang.org/x/sys/unix"

// zombie is SZOMB of <sys/proc.h>.
const zombie = 5

func readable() error { return nil }

// look is when the process pid started, in microseconds; ErrGone or ErrUnknown.
func look(pid int) (uint64, error) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || int(k.Proc.P_pid) != pid { // (EIO when there is none)
		return 0, unread(pid)
	}
	if k.Proc.P_stat == zombie {
		return 0, ErrGone
	}
	return uint64(k.Proc.P_starttime.Sec)*1e6 + uint64(k.Proc.P_starttime.Usec), nil
}
