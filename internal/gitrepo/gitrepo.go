// Package gitrepo reads git repositories by running the git command: the commits a scan
// reads, and where the post-commit hook goes (#8). It is the adapter for git (#112): the
// entry points do not run git themselves.
//
// The repository may have been written by someone else (an agent in a sandbox that shares
// the folder, say), and git is run with the user's rights (#160). So git is run without a
// shell, with at most callTimeout and a limit on its output for each call, without the
// environment variables that would point it at another repository or run a command of
// their own, and with what the repository's settings could make it run (a file system
// monitor, a pager, a signature program, hooks, a transport for a lazy fetch) turned off on
// the command line, which wins over the repository's settings.
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/commitref"
	"github.com/amasok/asagao/internal/termsafe"
)

// Commit is a commit as git gives it.
type Commit struct {
	SHA     string // the full object name
	Message string // the whole message (git log --format=%B)
	Repo    string // the repository's name ("" if git does not say)
	// Amends is set when the commit amends another one: that commit's message.
	Amends *string
}

// Limits of one git call (variables for the tests).
var (
	// callTimeout is the longest one git call may take.
	callTimeout = 30 * time.Second
	// waitDelay is how long a child that keeps git's output open may outlast git.
	waitDelay = 2 * time.Second
	// maxOutput is the most output read from one git call.
	maxOutput = 4 << 20
)

const (
	// maxStderr is the most error output read from one git call.
	maxStderr = 64 << 10
	// maxErrRunes is how much of git's error output (and of its arguments) goes into an error.
	maxErrRunes = 200
)

// ErrTooLarge is what a call whose output passes its limit returns.
var ErrTooLarge = errors.New("git の出力が大きすぎます")

// strippedEnv are the variables taken out of git's environment: they would point git at
// another repository, work tree, index or object store, add settings, or run a command of
// their own.
var strippedEnv = []string{
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_EXTERNAL_DIFF",
	"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS", "GIT_PROXY_COMMAND", "GIT_EXEC_PATH", "GIT_CONFIG",
	"GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE", "GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER",
}

// env is the environment git runs with: this process's, without strippedEnv (and the
// GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n pairs), never prompting or fetching.
func env() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if keepEnv(k) {
			out = append(out, kv)
		}
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1")
}

func keepEnv(k string) bool {
	for _, s := range strippedEnv {
		if k == s {
			return false
		}
	}
	return !strings.HasPrefix(k, "GIT_CONFIG_KEY_") && !strings.HasPrefix(k, "GIT_CONFIG_VALUE_") &&
		!strings.HasPrefix(k, "GIT_TRACE")
}

// safetyArgs come before every git command: settings of the repository that would run a
// command or change the output's form are overridden. No call here needs a transport, so
// none is allowed (a promisor remote's lazy fetch would run one, and core.sshCommand or a
// remote's uploadpack with it). Replace refs are not followed: the message read is the
// commit's own, not one put in its place.
var safetyArgs = []string{"--no-pager", "--no-replace-objects",
	"-c", "core.fsmonitor=false", "-c", "core.quotepath=off", "-c", "color.ui=false",
	"-c", "log.showSignature=false", "-c", "core.sshCommand=false", "-c", "credential.helper=",
	"-c", "protocol.allow=never", "-c", "protocol.file.allow=never", "-c", "protocol.ext.allow=never",
	"-c", "protocol.ssh.allow=never", "-c", "protocol.git.allow=never",
	"-c", "protocol.http.allow=never", "-c", "protocol.https.allow=never",
}

// noHooksArgs come after safetyArgs in the calls that read: no hook is run from the
// repository's settings. HookPath goes without them, as it asks where the hooks are.
var noHooksArgs = []string{"-c", "core.hooksPath=" + os.DevNull}

// limitedBuffer keeps at most max bytes and records that more came.
type limitedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.over || b.buf.Len()+len(p) > b.max {
		b.over = true
		return 0, ErrTooLarge
	}
	return b.buf.Write(p)
}

// run runs git in dir with args after safetyArgs (and noHooksArgs unless hooks is set),
// reading at most maxOutput bytes of output. Its error output, terminal-safe and cut short,
// goes into the error.
func run(ctx context.Context, dir string, hooks bool, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	full := append([]string{}, safetyArgs...)
	if !hooks {
		full = append(full, noHooksArgs...)
	}
	full = append(append(full, "-C", dir), args...)
	c := exec.CommandContext(ctx, "git", full...)
	c.Env = env()
	c.WaitDelay = waitDelay // a child that keeps the output open does not outlast the timeout
	stdout := &limitedBuffer{max: maxOutput}
	stderr := &limitedBuffer{max: maxStderr}
	c.Stdout, c.Stderr = stdout, stderr
	err := c.Run()
	cmd := clip(termsafe.String(strings.Join(args, " ")))
	if stdout.over {
		return "", fmt.Errorf("git %s: %w", cmd, ErrTooLarge)
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("git %s: %s で打ち切りました", cmd, callTimeout)
		}
		msg := strings.TrimSpace(stderr.buf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", cmd, clip(termsafe.String(msg)))
	}
	return stdout.buf.String(), nil
}

func clip(s string) string {
	r := []rune(s)
	if len(r) > maxErrRunes {
		return string(r[:maxErrRunes]) + "…"
	}
	return s
}

// git runs git in dir, with no hooks, and returns its output.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return run(ctx, dir, false, args...)
}

// ReadCommits reads the commits revs name, each once, oldest first within a range. A rev
// with ".." is a range (git rev-list); any other names one commit.
func ReadCommits(ctx context.Context, dir string, revs []string) ([]Commit, error) {
	var shas []string
	seen := map[string]bool{}
	for _, rev := range revs {
		if strings.HasPrefix(rev, "-") || rev == "" {
			return nil, fmt.Errorf("コミットの指定が正しくありません: %q", rev)
		}
		var out string
		var err error
		if strings.Contains(rev, "..") {
			out, err = git(ctx, dir, "rev-list", "--reverse", rev, "--")
		} else {
			out, err = git(ctx, dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
			if err != nil {
				err = fmt.Errorf("コミットが見つかりません: %q", rev)
			}
		}
		if err != nil {
			return nil, err
		}
		for _, sha := range strings.Fields(out) {
			if !seen[sha] {
				seen[sha] = true
				shas = append(shas, sha)
			}
		}
	}
	repo := RepoName(ctx, dir)
	commits := make([]Commit, 0, len(shas))
	for _, sha := range shas {
		msg, err := git(ctx, dir, "log", "-1", "--format=%B", sha, "--")
		if err != nil {
			return nil, err
		}
		commits = append(commits, Commit{SHA: sha, Message: msg, Repo: repo})
	}
	return commits, nil
}

// HookCommits is the commit the post-commit hook is run for: HEAD, when it was made by
// `git commit` (HEAD's reflog says "commit", "commit (amend)", "commit (merge)"...).
// Commits that rebase, cherry-pick or revert make run the hook too; they repeat messages
// that were handled already, and are left out. An amend handles only the references the
// amended commit did not have. Without a reflog for HEAD (core.logAllRefUpdates=false, or
// a reflog whose newest entry is not HEAD) a new commit cannot be told from an amend or a
// rebase: a commit with references is left out with ErrNoReflog, which says how to read it.
func HookCommits(ctx context.Context, dir string) ([]Commit, error) {
	commits, err := ReadCommits(ctx, dir, []string{"HEAD"})
	if err != nil || len(commits) == 0 {
		return commits, err
	}
	entry, err := git(ctx, dir, "reflog", "-1", "--format=%H%x00%gs", "HEAD", "--")
	sha, action, _ := strings.Cut(strings.TrimSpace(entry), "\x00")
	if err != nil || sha != commits[0].SHA {
		// the references of the commit (app.GitCommit.Refs: Amends is not set yet)
		if len(commitref.Parse(commits[0].Message)) == 0 {
			return nil, nil
		}
		return nil, ErrNoReflog
	}
	if !strings.HasPrefix(action, "commit") {
		return nil, nil
	}
	if strings.HasPrefix(action, "commit (amend)") {
		if prev, err := git(ctx, dir, "log", "-1", "--format=%B", "HEAD@{1}", "--"); err == nil {
			commits[0].Amends = &prev
		}
	}
	return commits, nil
}

// ErrNoReflog is HookCommits' error for a commit with references that it cannot tell from
// an amend or a rebase.
var ErrNoReflog = errors.New("HEAD の reflog がないため（core.logAllRefUpdates）、新しいコミットか amend・rebase かを見分けられません。" +
	"このコミットは読みませんでした。読むには `asagao git scan HEAD` を実行してください")

// RepoName is the name of the repository's folder ("" if git does not say).
func RepoName(ctx context.Context, dir string) string {
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return filepath.Base(strings.TrimSpace(top))
}

// HookPath is where git looks for the post-commit hook of the repository at dir
// (core.hooksPath is followed; worktrees share the hooks of the main repository). It runs
// nothing from the hooks: it only asks where they are.
func HookPath(ctx context.Context, dir string) (string, error) {
	p, err := run(ctx, dir, true, "rev-parse", "--git-path", "hooks/post-commit")
	if err != nil {
		return "", err
	}
	p = strings.TrimSpace(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p, nil
}
