// Package gitrepo reads git repositories by running the git command: the commits a scan
// reads, and where the post-commit hook goes (#8). It is the adapter for git (#112): the
// entry points do not run git themselves.
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amasok/asagao/internal/domain/commitref"
)

// Commit is a commit as git gives it.
type Commit struct {
	SHA     string // the full object name
	Message string // the whole message (git log --format=%B)
	Repo    string // the repository's name ("" if git does not say)
	// Amends is set when the commit amends another one: that commit's message.
	Amends *string
}

// git runs git in dir and returns its output. Its error output goes into the error.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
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
// (core.hooksPath is followed; worktrees share the hooks of the main repository).
func HookPath(ctx context.Context, dir string) (string, error) {
	p, err := git(ctx, dir, "rev-parse", "--git-path", "hooks/post-commit")
	if err != nil {
		return "", err
	}
	p = strings.TrimSpace(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p, nil
}
