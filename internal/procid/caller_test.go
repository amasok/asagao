package procid

import (
	"errors"
	"testing"
)

// tree is the processes of a test, by number. on is called before each look, with how many
// there were.
type tree struct {
	procs  map[int]seen
	images map[int]string
	on     func(n int)
	looks  int
}

func (t *tree) look(pid int) (seen, error) {
	t.looks++
	if t.on != nil {
		t.on(t.looks)
	}
	p, ok := t.procs[pid]
	if !ok {
		return seen{}, ErrGone
	}
	return p, nil
}

func (t *tree) climb(pid int) (Process, error) {
	return climb(pid, t.look, func(pid int) string { return t.images[pid] })
}

// asagao is 100, run by the shell 90, run by the agent 80.
func newTree() *tree {
	return &tree{procs: map[int]seen{
		100: {start: 1000, ppid: 90, name: "asagao"},
		90:  {start: 900, ppid: 80, name: "zsh"},
		80:  {start: 800, ppid: 70, name: "claude"},
		70:  {start: 700, ppid: 1, name: "tmux"},
	}, images: map[int]string{}}
}

func TestClimb(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*tree)
		want   int // 0: not found
	}{
		"a shell between": {func(*tree) {}, 80},
		"none between":    {func(tr *tree) { tr.procs[100] = seen{start: 1000, ppid: 80} }, 80},
		"shells in shells": {func(tr *tree) {
			tr.procs[90] = seen{start: 900, ppid: 89, name: "sh"}
			tr.procs[89] = seen{start: 890, ppid: 88, name: "dash"}
			tr.procs[88] = seen{start: 880, ppid: 80, name: "-zsh"}
		}, 80},
		"a script (Linux)": {func(tr *tree) {
			tr.procs[90] = seen{start: 900, ppid: 80, name: "run.sh"}
			tr.images[90] = "bash"
		}, 80},
		"a shell under another file's name": {func(tr *tree) { tr.images[90] = "busybox-1.36" }, 80},
		"no shell":                          {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 80, name: "timeout"} }, 90},
		// (a name is the process' own choice: only a shell's as a whole is one)
		"spaces":        {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 80, name: "zsh "} }, 90},
		"parentheses":   {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 80, name: "x) S 1 (sh"} }, 90},
		"control codes": {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 80, name: "\x1b[2Jsh"} }, 90},
		"no name":       {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 80} }, 90},

		"the parent is 1":     {func(tr *tree) { tr.procs[100] = seen{start: 1000, ppid: 1} }, 0},
		"the parent is 0":     {func(tr *tree) { tr.procs[100] = seen{start: 1000, ppid: 0} }, 0},
		"the shell's is 1":    {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 1, name: "zsh"} }, 0},
		"the shell's is 0":    {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 0, name: "zsh"} }, 0},
		"the user's systemd":  {func(tr *tree) { tr.procs[80] = seen{start: 800, ppid: 1, name: "systemd"} }, 0},
		"init of busybox":     {func(tr *tree) { tr.procs[80] = seen{start: 800, ppid: 1, name: "init"}; tr.images[80] = "busybox" }, 0},
		"itself not readable": {func(tr *tree) { delete(tr.procs, 100) }, 0},
		"one not readable":    {func(tr *tree) { delete(tr.procs, 80) }, 0},
		"a loop":              {func(tr *tree) { tr.procs[90] = seen{start: 900, ppid: 90, name: "zsh"} }, 0},
	} {
		tr := newTree()
		tr.procs[1] = seen{start: 1, name: "tini"} // (never taken)
		tr.procs[0] = seen{name: "kernel_task"}
		c.change(tr)
		p, err := tr.climb(100)
		if c.want == 0 {
			if !errors.Is(err, ErrUnknown) || p != (Process{}) {
				t.Errorf("%s: %+v, %v", name, p, err)
			}
			continue
		}
		if err != nil || p != (Process{pid: c.want, start: tr.procs[c.want].start}) {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
}

func TestClimbDepth(t *testing.T) {
	for shells, found := range map[int]bool{maxClimb - 1: true, maxClimb: false} {
		tr := &tree{procs: map[int]seen{1000: {start: 1, ppid: 999}}}
		for i := range shells {
			tr.procs[999-i] = seen{start: 1, ppid: 998 - i, name: "sh"}
		}
		agent := 999 - shells
		tr.procs[agent] = seen{start: 1, ppid: 1, name: "claude"}
		if p, err := tr.climb(1000); (err == nil) != found || found && p.pid != agent {
			t.Errorf("%d shells: %+v, %v", shells, p, err)
		}
	}
}

// A process on the way ends between two looks: its number may be another's already, and its
// child has another parent. Whenever that is, the other one is never taken.
func TestClimbRaces(t *testing.T) {
	stranger := seen{start: 5000, ppid: 1, name: "stranger"}
	for name, change := range map[string]func(*tree){
		"the shell ended": func(tr *tree) {
			delete(tr.procs, 90)
			tr.procs[100] = seen{start: 1000, ppid: 1}
		},
		"the shell's number is another's": func(tr *tree) {
			tr.procs[90] = stranger
			tr.procs[100] = seen{start: 1000, ppid: 1}
		},
		"the agent's number is another's": func(tr *tree) {
			tr.procs[80] = stranger
			tr.procs[90] = seen{start: 900, ppid: 1, name: "zsh"}
		},
		"both are": func(tr *tree) {
			tr.procs[80], tr.procs[90] = stranger, seen{start: 5000, ppid: 80, name: "zsh"}
			tr.procs[100] = seen{start: 1000, ppid: 1}
		},
	} {
		for at := 1; at <= 6; at++ { // (more looks than it takes)
			tr := newTree()
			tr.on = func(n int) {
				if n == at {
					change(tr)
				}
			}
			p, err := tr.climb(100)
			if err != nil && !errors.Is(err, ErrUnknown) || err == nil && p != (Process{pid: 80, start: 800}) {
				t.Errorf("%s at %d: %+v, %v", name, at, p, err)
			}
			if at == 1 && err == nil {
				t.Errorf("%s before it starts: found", name)
			}
		}
	}
}
