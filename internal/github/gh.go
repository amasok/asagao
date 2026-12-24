package github

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/childenv"
)

// The limits of running `gh auth token` (design 1 章).
const (
	ghTimeout   = 10 * time.Second
	ghMaxStdout = 4 << 10
	ghMaxStderr = 4 << 10
)

var (
	// ErrGHNotFound is gh not being installed (not on PATH).
	ErrGHNotFound = errors.New("github: gh is not installed (not found on PATH)")
	// ErrGHOutput is gh printing something that is not one token: nothing, more than 4 KiB,
	// or text with spaces. The output itself is never put in an error.
	ErrGHOutput = errors.New("github: gh auth token printed something that is not a token")
)

// GHError is gh failing (not logged in, for example). Message is its error output,
// terminal-safe and at most 200 characters.
type GHError struct{ Message string }

func (e *GHError) Error() string {
	if e.Message == "" {
		return "github: gh auth token failed"
	}
	return "github: gh auth token failed: " + e.Message
}

// runner runs a command and returns what it printed. A var, so that the tests run no gh.
type runner func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)

var runGH runner = execRun

// GHToken is the token gh keeps for github.com (`gh auth token --hostname github.com`):
// run without a shell, stopped after 10 seconds, its output at most 4 KiB and one token
// (no spaces) once its ends are trimmed. The token is not kept anywhere by asagao.
func GHToken(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	out, errOut, err := runGH(ctx, "gh", "auth", "token", "--hostname", "github.com")
	if err != nil {
		switch {
		case errors.Is(err, exec.ErrNotFound):
			return "", ErrGHNotFound
		case errors.Is(err, errOutputTooLong):
			return "", ErrGHOutput
		case ctx.Err() != nil:
			return "", &GHError{Message: "timed out"}
		}
		return "", &GHError{Message: clip(string(errOut), maxMessage)}
	}
	t := strings.TrimSpace(string(out))
	if !validToken(t) {
		return "", ErrGHOutput
	}
	return t, nil
}

var errOutputTooLong = errors.New("output too long")

// capped keeps up to max bytes. Past them, a strict one fails the write (the command then
// stops); another drops the rest.
type capped struct {
	buf    bytes.Buffer
	max    int
	strict bool
	over   bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		c.over = true
		if c.strict {
			return 0, errOutputTooLong
		}
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

func execRun(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, nil, exec.ErrNotFound
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = childenv.Environ() // (GH_TOKEN, GH_CONFIG_DIR and the like stay)
	out := &capped{max: ghMaxStdout, strict: true}
	errOut := &capped{max: ghMaxStderr}
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if out.over {
		return nil, nil, errOutputTooLong
	}
	return out.buf.Bytes(), errOut.buf.Bytes(), err
}
