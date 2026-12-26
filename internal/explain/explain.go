// Package explain runs the user's own command of [explain] in the settings, which opens the
// explanation of a task (Issue #445, explain-command design.md 2・4・5 章). The command gets
// the task's gid in its arguments and nothing else of the task: no shell, no terminal, an
// empty standard input, its standard output dropped, and the environment without the
// tokens (childenv.Narrow). It is never stopped: asagao only stops waiting for it. The
// entry points run it through this package, not os/exec (archtest).
package explain

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

const (
	// Patience is how long the callers (the TUI, asagao explain) wait for the command
	// before they say that it is still running. The command is not stopped then.
	Patience = 10 * time.Second
	// MaxRunning is how many commands one Runner has running at once: those whose first
	// process has not ended, whether or not anyone still waits for them.
	MaxRunning = 4

	// placeholder is what the arguments have replaced by the gid.
	placeholder = "{gid}"
	// stderrRead is how much of the start of the command's standard error is read.
	stderrRead = 4 << 10
	// lineMax is how many characters of its first line are shown.
	lineMax = 200
)

var (
	// ErrBadGID is a gid that is not handed to the command (ValidGID).
	ErrBadGID = i18n.Errorf(tBadGID)
	// ErrBusy is a command not started because MaxRunning of them are running.
	ErrBusy = i18n.Errorf(tBusy, MaxRunning)
)

// ValidGID reports whether gid may be handed to the command: only digits (1 to 32 of
// them), or "desk:" and 16 lower-case hexadecimal digits. Neither starts with "-" (it is
// never read as an option) nor holds a space, "/", ".", "%", a quote or a control (put
// into a part of an argument, it cannot climb a path or split the argument). A task not
// sent yet (local:…), a GitHub item (gh:…) and anything else are refused.
func ValidGID(gid string) bool {
	if hex, ok := strings.CutPrefix(gid, "desk:"); ok {
		return len(hex) == 16 && only(hex, "0123456789abcdef")
	}
	return len(gid) >= 1 && len(gid) <= 32 && only(gid, "0123456789")
}

// only reports whether every byte of s is one of set.
func only(s, set string) bool {
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(set, s[i]) < 0 {
			return false
		}
	}
	return true
}

// Args is argv with every "{gid}" in its arguments replaced by gid, also inside an
// argument ("--task={gid}"). The first word (the command run) is left as it is, and so is
// any other "{…}". The result is not looked at again.
func Args(argv []string, gid string) []string {
	out := slices.Clone(argv)
	for i := 1; i < len(out); i++ {
		out[i] = strings.ReplaceAll(out[i], placeholder, gid)
	}
	return out
}

// Result is how a command ended: Err is nil when it ended with 0. Otherwise it says, in
// one line safe to show on a terminal, the first line of the command's standard error, or
// how it ended when there is none. It is made of the user's settings and the command's
// output only.
type Result struct{ Err error }

// Run is one command started. Done gets one Result, when the command's first process has
// ended (whatever its children still do).
type Run struct{ Done <-chan Result }

// Runner runs the command of [explain], at most MaxRunning at once.
type Runner struct {
	argv []string

	mu              sync.Mutex
	running         int
	requireApproval bool
}

// New is the Runner of argv: [explain] command as the settings checked it, with a leading
// "~/" of its first word already replaced (settings.ExplainConfig.ExpandedCommand).
func New(argv []string) *Runner { return &Runner{argv: slices.Clone(argv)} }

// RequireApproval has the commands started from now on get ASAGAO_REQUIRE_APPROVAL=1
// whatever asagao's own environment says: it was called with --require-approval.
func (r *Runner) RequireApproval() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.requireApproval = true
}

func (r *Runner) approvalRequired() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.requireApproval
}

// Name is the command's name as it is shown: its first word after the last "/", without
// terminal controls.
func (r *Runner) Name() string {
	if len(r.argv) == 0 {
		return ""
	}
	return termsafe.String(filepath.Base(r.argv[0]))
}

// take counts one more command running, unless MaxRunning are.
func (r *Runner) take() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running >= MaxRunning {
		return false
	}
	r.running++
	return true
}

func (r *Runner) release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running--
}

// lineError is a line of the command's own standard error (the same in both languages).
type lineError string

func (e lineError) Error() string { return string(e) }

// firstLine is the first line of b that is not empty, as it is shown: bytes that are not
// UTF-8 replaced, terminal controls dropped, a tab made a space, the spaces around it
// trimmed, and cut to
// lineMax characters ("…" at the end). "" when there is none.
func firstLine(b []byte) string {
	s := strings.ToValidUTF8(string(b), string(utf8.RuneError))
	for line := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		// (termsafe keeps a tab: one line of a status row has none)
		line = strings.TrimSpace(strings.ReplaceAll(termsafe.String(line), "\t", " "))
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > lineMax {
			line = string(r[:lineMax]) + "…"
		}
		return line
	}
	return ""
}
