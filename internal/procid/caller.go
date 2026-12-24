package procid

import (
	"os"
	"strings"
)

// maxClimb is how many processes up Caller looks for one that is no shell.
const maxClimb = 16

// Caller is the process that had this one run: the nearest one above it that is no shell
// (agent wait --parent auto). ErrUnknown when it cannot be told, also when a process on the
// way ended meanwhile: none is guessed.
func Caller() (Process, error) {
	if err := readable(); err != nil {
		return Process{}, err
	}
	return climb(os.Getpid(), look, image)
}

// climb is Caller from the process pid, as look and image read the processes.
func climb(pid int, look func(int) (seen, error), image func(int) string) (Process, error) {
	child, err := look(pid)
	if err != nil {
		return Process{}, ErrUnknown
	}
	for range maxClimb {
		up := child.ppid
		if up <= 1 { // (the one that started it ended, or is outside of the container)
			return Process{}, ErrUnknown
		}
		p, err := look(up)
		if err != nil {
			return Process{}, ErrUnknown
		}
		what := max(kindOf(p.name), kindOf(image(up)))
		// The children of a process that ends get another parent before its number is free: when
		// the child has still the same one, what was read is of its parent and of no later process.
		if again, err := look(pid); err != nil || again.start != child.start || again.ppid != up {
			return Process{}, ErrUnknown
		}
		switch what {
		case other:
			return Process{pid: up, start: p.start}, nil
		case system:
			return Process{}, ErrUnknown
		}
		pid, child = up, p
	}
	return Process{}, ErrUnknown
}

// kind is all that is made of a process' name, which anyone may choose: the name itself does
// not leave this package.
type kind int

const (
	other  kind = iota
	shell       // passed over
	system      // starts the system's processes, and takes those whose parent ended
)

func kindOf(name string) kind {
	switch strings.TrimPrefix(name, "-") { // (a login shell's)
	case "sh", "bash", "rbash", "zsh", "dash", "ash", "busybox", "fish", "ksh", "ksh93", "mksh", "oksh", "yash",
		"csh", "tcsh", "nu", "elvish", "pwsh":
		return shell
	case "systemd", "init", "launchd":
		return system
	}
	return other
}
