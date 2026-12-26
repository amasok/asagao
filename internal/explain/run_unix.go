//go:build unix

package explain

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/amasok/asagao/internal/childenv"
	"github.com/amasok/asagao/internal/i18n"
)

// Start runs the command for the task gid and returns at once. It refuses a gid that is
// not ValidGID (ErrBadGID) and a command over MaxRunning (ErrBusy), and says when the
// command is not found or cannot be started.
//
// The command runs in a new session (no controlling terminal: it cannot open /dev/tty),
// in the folder asagao was started in, with /dev/null as its standard input and output.
// Its standard error is a temporary file whose name is removed at once, not a pipe: the
// command and what it starts can go on writing after asagao stopped waiting or ended,
// where the write to a pipe without a reader would end them with SIGPIPE. When the first
// process ends, the first stderrRead bytes of the file are read for the Result and
// asagao's end of it is closed; what the command left running is neither waited for nor
// stopped.
func (r *Runner) Start(gid string) (*Run, error) {
	if len(r.argv) == 0 || r.argv[0] == "" {
		return nil, i18n.Errorf(tEmpty)
	}
	if !ValidGID(gid) {
		return nil, ErrBadGID
	}
	if !r.take() {
		return nil, ErrBusy
	}
	started := false
	defer func() {
		if !started {
			r.release()
		}
	}()
	name := r.Name()
	path, err := exec.LookPath(r.argv[0])
	if err != nil {
		return nil, i18n.Errorf(tMissing, name)
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return nil, i18n.Errorf(tStart, name, err)
	}
	defer null.Close()
	stderr, err := os.CreateTemp("", "asagao-explain-") // 0600
	if err != nil {
		return nil, i18n.Errorf(tStart, name, err)
	}
	// Without a name, no other process can open it, and the system removes it when the
	// last process holding it ends.
	if err := os.Remove(stderr.Name()); err != nil {
		stderr.Close()
		return nil, i18n.Errorf(tStart, name, err)
	}

	cmd := exec.Command(path, Args(r.argv, gid)[1:]...)
	environ := childenv.Environ()
	if r.approvalRequired() {
		environ = append(environ, requireApprovalName+"=1")
	}
	cmd.Env = env(environ)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = null, null, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		stderr.Close()
		return nil, i18n.Errorf(tStart, name, err)
	}
	started = true

	done := make(chan Result, 1) // (buffered: nobody may be waiting any more)
	go func() {
		// Every file of the command is an *os.File: Wait returns when the first process
		// ends, whatever its children still hold.
		werr := cmd.Wait()
		var head []byte
		if werr != nil {
			// ReadAt, not Seek: the position is shared with the command and its children.
			buf := make([]byte, stderrRead)
			n, _ := stderr.ReadAt(buf, 0)
			head = buf[:n]
		}
		stderr.Close()
		r.release()
		done <- Result{Err: failure(name, werr, head)}
	}()
	return &Run{Done: done}, nil
}

// failure is the error of a command that ended as Wait said (nil: with 0), with the start
// of its standard error.
func failure(name string, err error, stderr []byte) error {
	if err == nil {
		return nil
	}
	if line := firstLine(stderr); line != "" {
		return lineError(line)
	}
	var ee *exec.ExitError
	switch {
	case !errors.As(err, &ee):
		return i18n.Errorf(tFailed, name, err)
	case ee.ExitCode() < 0:
		return i18n.Errorf(tEndedSignal, name)
	}
	return i18n.Errorf(tEndedCode, name, ee.ExitCode())
}

// requireApprovalName tells the asagao a command runs to queue its writes awaiting the
// user's approval (Issue #250).
const requireApprovalName = "ASAGAO_REQUIRE_APPROVAL"

// env is environ as the command gets it (design.md 6 章): narrowed as for the agent of
// [agent] (childenv.Narrow: no ASANA_, ASAGAO_ or OP_ names, no tokens, keys or passwords,
// no URL with a password) and without the agents' own keys too (Issue #453: a command that
// asks an AI reads its key itself), PWD as it is (the folder is not changed). Narrow drops
// ASAGAO_REQUIRE_APPROVAL with the rest: when asagao's own environment has it on (or Start
// added it for --require-approval), "=1" is put back, so that the writes of an asagao run
// by the command still wait for approval.
func env(environ []string) []string {
	out := childenv.WithoutAgentKeys(childenv.Narrow(environ))
	for _, kv := range environ {
		if k, v, _ := strings.Cut(kv, "="); k == requireApprovalName && approvalOn(v) {
			return append(out, requireApprovalName+"=1")
		}
	}
	return out
}

// approvalOn reads a value of ASAGAO_REQUIRE_APPROVAL as the CLI does (requireApprovalEnv):
// "", 0, false, no and off are off, anything else (a misspelling too) is on.
func approvalOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}
