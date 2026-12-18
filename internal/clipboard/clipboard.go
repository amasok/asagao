// Package clipboard puts a text on the system clipboard with the OS's command (Issue #287,
// openspec copy-url design.md 4.2): pbcopy on macOS, wl-copy, xclip or xsel elsewhere. The
// entry points do not run commands themselves (os/exec): the TUI copies through Copy.
//
// What is copied came from Asana or GitHub (a task's name, its URL), so it is never put on
// a command line nor through a shell: it only goes to the command's standard input. The
// command is one of a few fixed names (macOS's at a fixed path), gets only the environment
// variables it needs (no token), and is stopped after Timeout with its process group (what
// it forked too; group_unix.go).
package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// Timeout is how long the command may take; WaitDelay how long Copy then waits for its
// standard input to be closed.
const (
	Timeout   = 2 * time.Second
	WaitDelay = time.Second
)

// MaxText is the most bytes copied.
const MaxText = 16 << 10

// ErrNoCommand: no clipboard command was found (or the OS has none Copy knows).
var ErrNoCommand = i18n.Errorf(tNoCommand)

// ErrTooLarge: the text is longer than MaxText; nothing was run.
var ErrTooLarge = i18n.Errorf(tTooLarge, MaxText)

// Result is what Copy did: the name of the command that took the text ("pbcopy").
type Result struct{ Command string }

// RunError is a command that was found but did not take the text: it failed (Code, -1 when
// it did not start or was stopped by a signal) or did not finish in Timeout.
type RunError struct {
	Command string
	Code    int
	Timeout bool
	Err     error
}

func (e *RunError) Error() string { return e.Localize(i18n.Default()) }

// Localize is the error in l.
func (e *RunError) Localize(l i18n.Lang) string {
	switch {
	case e.Timeout:
		return tTimeout.F(l, e.Command, int(Timeout/time.Second))
	case e.Code >= 0:
		return tFailedCode.F(l, e.Command, e.Code)
	}
	return tFailed.F(l, e.Command, i18n.Message(l, e.Err))
}

func (e *RunError) Unwrap() error { return e.Err }

// Copy puts text on the system clipboard with the first command found.
func Copy(ctx context.Context, text string) (Result, error) {
	return copyWith(ctx, text, system{goos: runtime.GOOS, getenv: os.Getenv, lookPath: exec.LookPath, environ: os.Environ()})
}

// system is what Copy reads of the computer (swapped in the tests).
type system struct {
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
	environ  []string
	pbcopy   string // macOS's command ("": /usr/bin/pbcopy)
}

// command is a clipboard command to run: name is what is told ("pbcopy").
type command struct {
	name string
	path string
	args []string
}

const pbcopyPath = "/usr/bin/pbcopy"

// findCommand is the command to run on s, in the order of design.md 4.2: macOS's own at a
// fixed path (not looked for in PATH, where direnv and the like may put another first);
// wl-copy under Wayland, else xclip or xsel under X.
func findCommand(s system) (command, error) {
	if s.goos == "darwin" {
		p := s.pbcopy
		if p == "" {
			p = pbcopyPath
		}
		if fi, err := os.Stat(p); err != nil || fi.IsDir() {
			return command{}, ErrNoCommand
		}
		return command{name: "pbcopy", path: p}, nil
	}
	if s.goos != "linux" && !strings.HasSuffix(s.goos, "bsd") && s.goos != "dragonfly" && s.goos != "illumos" && s.goos != "solaris" {
		return command{}, ErrNoCommand // Windows and the others: OSC 52 only
	}
	if s.getenv("WAYLAND_DISPLAY") != "" {
		if p, err := s.lookPath("wl-copy"); err == nil {
			return command{name: "wl-copy", path: p}, nil
		}
	}
	if s.getenv("DISPLAY") != "" {
		if p, err := s.lookPath("xclip"); err == nil {
			return command{name: "xclip", path: p, args: []string{"-selection", "clipboard", "-in"}}, nil
		}
		if p, err := s.lookPath("xsel"); err == nil {
			return command{name: "xsel", path: p, args: []string{"--clipboard", "--input"}}, nil
		}
	}
	return command{}, ErrNoCommand
}

func copyWith(ctx context.Context, text string, s system) (Result, error) {
	if len(text) > MaxText {
		return Result{}, ErrTooLarge
	}
	c, err := findCommand(s)
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.path, c.args...)
	cmd.Stdin = strings.NewReader(text)
	// Stdout and Stderr stay nil (/dev/null): wl-copy, xclip and xsel leave a child behind to
	// serve the text, which would hold a pipe open and keep Wait waiting.
	cmd.Env = childEnv(s.environ, s.goos)
	cmd.WaitDelay = WaitDelay
	inGroup(cmd)
	err = cmd.Run()
	if err == nil {
		return Result{Command: c.name}, nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return Result{}, &RunError{Command: c.name, Code: -1, Timeout: true, Err: context.DeadlineExceeded}
	}
	code := -1
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	return Result{}, &RunError{Command: c.name, Code: code, Err: err}
}

// passed are the environment variables the command gets; no other (the tokens of asagao,
// GitHub and the rest stay with asagao).
var passed = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LANG": true, "LC_ALL": true, "LC_CTYPE": true,
	"DISPLAY": true, "WAYLAND_DISPLAY": true, "XDG_RUNTIME_DIR": true, "XAUTHORITY": true, "TMPDIR": true,
}

// childEnv is the command's environment of environ on goos. On macOS pbcopy reads the
// text's encoding from the locale: LC_ALL is left out and LC_CTYPE=UTF-8 always given, so
// that a Japanese name is not garbled (LC_ALL=C would win over LC_CTYPE).
func childEnv(environ []string, goos string) []string {
	out := make([]string, 0, len(passed)+1)
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if !ok || !passed[k] {
			continue
		}
		if goos == "darwin" && (k == "LC_ALL" || k == "LC_CTYPE") {
			continue
		}
		out = append(out, kv)
	}
	if goos == "darwin" {
		out = append(out, "LC_CTYPE=UTF-8")
	}
	return out
}
