//go:build unix

package agentask

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/amasok/asagao/internal/childenv"
	"github.com/amasok/asagao/internal/i18n"
)

// stderrKeep is how much of the end of the standard error is kept, stderrLines how many of
// its last lines a failure shows.
const (
	stderrKeep  = 4 << 10
	stderrLines = 20
)

// command asks by running argv (design-command.md): the text on its standard input, the
// answer on its standard output.
type command struct {
	argv    []string
	timeout time.Duration
	// grace is how long SIGTERM is given before SIGKILL, and how long the pipes and the
	// process group are waited for once the command has ended.
	grace time.Duration
	// requireApproval hands ASAGAO_REQUIRE_APPROVAL=1 to the command (Issue #250).
	requireApproval bool
}

// NewCommand is the Asker that runs argv (no shell; argv[0] a bare name looked for in
// PATH, or an absolute path) for each question, giving up after timeout. With
// requireApproval, the command's environment has ASAGAO_REQUIRE_APPROVAL=1, so that the
// asagao it runs queues its writes awaiting the user's approval (Issue #250).
func NewCommand(argv []string, timeout time.Duration, requireApproval bool) Asker {
	return &command{argv: slices.Clone(argv), timeout: timeout, grace: 3 * time.Second, requireApproval: requireApproval}
}

type stopReason int

const (
	notStopped stopReason = iota
	stoppedByCaller
	stoppedByTimeout
	stoppedByFull
)

// Ask runs the command in a new session (its own process group, no controlling terminal)
// in an empty temporary folder, with the environment without the tokens (env), and
// returns once its process group has been stopped.
//
// The pipes are asagao's own (os.Pipe), not exec's copying goroutines: Wait returns as soon
// as the command (the group's leader) ends, whatever its children still hold. The group is
// then sent SIGKILL, after Wait has reaped the leader: waitid's WNOWAIT (waiting without
// reaping) is not in the standard library for every unix. A process id is not reused while
// a process group of that id is left, so the signal reaches the command's own children;
// only when the group is already empty can a new group of the same id get it (rare, and
// accepted: design-command.md, 止め方と後始末).
func (c *command) Ask(ctx context.Context, text string) (Answer, error) {
	start := time.Now()
	if len(c.argv) == 0 || c.argv[0] == "" {
		return Answer{}, i18n.Errorf(tCommandEmpty)
	}
	if err := ctx.Err(); err != nil {
		return Answer{}, i18n.Errorf(tStopped, err)
	}
	name := c.argv[0]
	path, err := exec.LookPath(name)
	if err != nil {
		return Answer{}, i18n.Errorf(tCommandMissing, name)
	}
	dir, err := os.MkdirTemp("", "asagao-ask-") // 0700
	if err != nil {
		return Answer{}, err
	}
	defer os.RemoveAll(dir)

	var files []*os.File
	pipe := func() (r, w *os.File) {
		if err != nil {
			return nil, nil
		}
		if r, w, err = os.Pipe(); err == nil {
			files = append(files, r, w)
		}
		return r, w
	}
	inR, inW := pipe()
	outR, outW := pipe()
	errR, errW := pipe()
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	if err != nil {
		return Answer{}, err
	}

	cmd := exec.Command(path, c.argv[1:]...)
	cmd.Dir = dir
	cmd.Env = childEnv(childenv.Environ(), dir, c.requireApproval)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	// The child's ends are the child's: closing them here lets the reads end when it ends.
	inR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		return Answer{}, i18n.Errorf(tCommandStart, name, err)
	}
	pgid := cmd.Process.Pid

	var writer sync.WaitGroup
	writer.Go(func() {
		_, _ = io.WriteString(inW, text) // EPIPE (it did not read it all) is not a failure
		inW.Close()
	})
	out := &capped{max: MaxAnswer, full: make(chan struct{})}
	errTail := &tail{max: stderrKeep}
	var readers sync.WaitGroup
	readers.Go(func() { _, _ = io.Copy(out, outR) })
	readers.Go(func() { _, _ = io.Copy(errTail, errR) })
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	timer := time.NewTimer(c.timeout)
	defer timer.Stop()
	var waitErr error
	stopped := notStopped
	select {
	case waitErr = <-waited:
	case <-ctx.Done():
		stopped = stoppedByCaller
	case <-timer.C:
		stopped = stoppedByTimeout
	case <-out.full:
		stopped = stoppedByFull
	}
	if stopped != notStopped {
		waitErr = c.stop(pgid, waited)
	}
	// What the command left behind in its group goes too.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	inW.Close() // a write still waiting for a reader
	writer.Wait()
	c.drain(&readers, outR, errR)
	c.waitGroupGone(pgid)

	switch stopped {
	case stoppedByCaller:
		return Answer{}, i18n.Errorf(tStopped, ctx.Err())
	case stoppedByTimeout:
		return Answer{}, i18n.Errorf(tCommandTimeout, minutes(c.timeout))
	}
	answer, truncated := clean(out.bytes())
	ans := Answer{Text: answer, Truncated: truncated || out.over(), Took: time.Since(start)}
	if stopped == stoppedByFull { // stopped by asagao: how it ended is not a failure
		return ans, nil
	}
	if waitErr != nil {
		return Answer{}, failure(name, waitErr, errTail.bytes())
	}
	if strings.TrimSpace(ans.Text) == "" {
		return Answer{}, i18n.Errorf(tEmpty)
	}
	return ans, nil
}

// stop sends the process group SIGTERM, and SIGKILL after grace, and returns how the
// command (the leader) ended.
func (c *command) stop(pgid int, waited <-chan error) error {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	t := time.NewTimer(c.grace)
	defer t.Stop()
	select {
	case err := <-waited:
		return err
	case <-t.C:
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return <-waited
	}
}

// drain waits for the reads of the output to end (the group was sent SIGKILL: its ends
// close), at most grace: then a process that left the group still holds them, and asagao
// closes its own ends.
func (c *command) drain(readers *sync.WaitGroup, files ...*os.File) {
	done := make(chan struct{})
	go func() { readers.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(c.grace):
	}
	for _, f := range files {
		f.Close()
	}
	<-done
}

// waitGroupGone waits, at most grace, until no process of the group is left (SIGKILL is
// delivered, and the processes reaped by their new parent, a moment after it is sent).
func (c *command) waitGroupGone(pgid int) {
	deadline := time.Now().Add(c.grace)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err != nil { // ESRCH: gone (EPERM: another's now)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// failure is the error of a command that ended other than with 0: its status, what that
// means for sbx, and the last lines of its standard error.
func failure(name string, err error, stderr []byte) error {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return i18n.Errorf(tFailed, name, err)
	}
	e := &failedError{}
	code := ee.ExitCode()
	switch {
	case code < 0:
		e.head = i18n.Errorf(tFailedSignal, name)
	case filepath.Base(name) == "sbx" && code == 125:
		e.head = i18n.Errorf(tFailedSbx125, name, code)
	case filepath.Base(name) == "sbx" && code == 127:
		e.head = i18n.Errorf(tFailedSbx127, name, code)
	default:
		e.head = i18n.Errorf(tFailedCode, name, code)
	}
	if s, _ := clean(stderr); strings.TrimSpace(s) != "" {
		lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
		if len(lines) > stderrLines {
			lines = lines[len(lines)-stderrLines:]
		}
		e.stderr = strings.Join(lines, "\n")
	}
	return e
}

// env is environ without what would hand asagao's tokens to the agent (design-command.md,
// 環境変数): names starting with ASANA_, ASAGAO_ or OP_, and the names of tokens, keys and
// passwords (secretSuffixes, secretNames) other than the agents' own (agentKeys), and values
// holding a URL with a password (dropEnv). PWD is dir
// (the command's working folder: exec does not set it when Env is given) and OLDPWD is
// left out, so that neither points the agent at the folder asagao was started in.
func env(environ []string, dir string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			v = kv // a line without "=": its whole text is also looked at for a URL password
		}
		if !dropEnv(k, v) && k != "PWD" && k != "OLDPWD" {
			out = append(out, kv)
		}
	}
	return append(out, "PWD="+dir)
}

// childEnv is env, with ASAGAO_REQUIRE_APPROVAL=1 added when requireApproval (Issue #250,
// design.md 2.4): env drops every ASAGAO_ variable, so the parent's own value (0, or a
// wrong one) never reaches the command; only this one does.
func childEnv(environ []string, dir string, requireApproval bool) []string {
	out := env(environ, dir)
	if requireApproval {
		out = append(out, "ASAGAO_REQUIRE_APPROVAL=1")
	}
	return out
}

// agentKeys are the agents' own credentials, kept although their names end like a token's
// (secretSuffixes): the command asked is an agent, which needs its key to answer. The
// CLAUDE_CODE_SKIP_*_AUTH flags (no secret, "1") tell Claude Code that a gateway signs in
// for it on Bedrock, Vertex or Foundry; without them it would ask for the cloud's keys.
var agentKeys = map[string]bool{
	"ANTHROPIC_API_KEY": true, "ANTHROPIC_AUTH_TOKEN": true, "CLAUDE_CODE_OAUTH_TOKEN": true,
	"OPENAI_API_KEY": true, "GEMINI_API_KEY": true,
	"CLAUDE_CODE_SKIP_BEDROCK_AUTH": true, "CLAUDE_CODE_SKIP_VERTEX_AUTH": true, "CLAUDE_CODE_SKIP_FOUNDRY_AUTH": true,
}

// secretSuffixes end the names of other services' tokens and keys (GITHUB_PERSONAL_ACCESS_TOKEN,
// NPM_TOKEN, GITLAB_PAT, AWS_SECRET_ACCESS_KEY, STRIPE_KEY, NPM_AUTH…): they are not handed
// to the agent either (Issues #183, #205).
var secretSuffixes = []string{"_TOKEN", "_PAT", "_KEY", "_API_KEY", "_APIKEY", "_ACCESS_KEY", "_SECRET", "_SECRET_KEY",
	"_PASSWORD", "_PASSWD", "_CREDENTIALS", "_AUTH"}

// secretNames are dropped by their whole name: SSH_AUTH_SOCK lets the agent sign with the
// keys in ssh-agent (Issue #205).
var secretNames = map[string]bool{"SSH_AUTH_SOCK": true}

// dropEnv reports whether the variable k=v is kept from the agent: by its name, or because
// its value holds a URL with a password (DATABASE_URL, HTTPS_PROXY=http://u:p@proxy…), whatever
// the name (Issue #205).
func dropEnv(k, v string) bool {
	k = strings.ToUpper(k)
	for _, p := range []string{"ASANA_", "ASAGAO_", "OP_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	if agentKeys[k] {
		return false
	}
	if secretNames[k] {
		return true
	}
	for _, s := range secretSuffixes {
		if strings.HasSuffix(k, s) {
			return true
		}
	}
	return hasURLPassword(v)
}

// hasURLPassword reports whether any URL in v has a password in its authority
// (scheme://user:pass@host). Each "://" in v starts an authority, which ends at the first
// "/", "?", "#" or white space; it has a password when the part before its last "@" holds
// a ":". "https://user@host" (no password) and "https://example.com/a@b" (an "@" in the
// path) do not count.
func hasURLPassword(v string) bool {
	for {
		i := strings.Index(v, "://")
		if i < 0 {
			return false
		}
		v = v[i+3:]
		auth := v
		if j := strings.IndexAny(auth, "/?# \t\n\r\v\f"); j >= 0 {
			auth = auth[:j]
		}
		if at := strings.LastIndex(auth, "@"); at >= 0 && strings.Contains(auth[:at], ":") {
			return true
		}
	}
}

// capped keeps the first max+1 bytes written (one more, to know it was over), and closes
// full once it has them: the command is then stopped. What comes after is read and
// dropped, so that the command is not left blocked on a full pipe.
type capped struct {
	mu   sync.Mutex
	max  int
	buf  []byte
	full chan struct{}
	once sync.Once
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max + 1 - len(c.buf); room > 0 {
		c.buf = append(c.buf, p[:min(room, len(p))]...)
	}
	if len(c.buf) > c.max {
		c.once.Do(func() { close(c.full) })
	}
	return len(p), nil
}

func (c *capped) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.buf)
}

func (c *capped) over() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.buf) > c.max
}

// tail keeps the last max bytes written.
type tail struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = slices.Clone(t.buf[len(t.buf)-t.max:])
	}
	return len(p), nil
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.buf)
}
