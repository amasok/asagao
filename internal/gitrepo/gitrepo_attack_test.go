package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newRepo makes a repository with one commit in a temporary folder, with git's settings
// kept away from the user's, and returns its folder.
func newRepo(t *testing.T, msg string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "T")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "T")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	dir := filepath.Join(t.TempDir(), "web")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, dir, "", "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rawGit(t, dir, "", "add", "a.txt")
	rawGit(t, dir, "", "commit", "-q", "-m", msg)
	return dir
}

// rawGit runs git in dir as the test itself does, with stdin, and returns its output.
func rawGit(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Stdin = strings.NewReader(stdin)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// evilScript is a script that leaves a file behind when it runs, and the file.
func evilScript(t *testing.T) (script, marker string) {
	t.Helper()
	d := t.TempDir()
	marker = filepath.Join(d, "ran")
	script = filepath.Join(d, "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, marker
}

func assertNotRan(t *testing.T, marker string) {
	t.Helper()
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a command from the repository's settings or the environment ran: %s", b)
	}
}

// signHead makes HEAD a commit with a (made-up) signature: git log runs gpg.program on it
// when log.showSignature is set.
func signHead(t *testing.T, dir string) {
	t.Helper()
	raw := rawGit(t, dir, "", "cat-file", "commit", "HEAD")
	head, body, _ := strings.Cut(raw, "\n\n")
	sig := "gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----"
	sha := rawGit(t, dir, head+"\n"+sig+"\n\n"+body+"\n", "hash-object", "-t", "commit", "-w", "--stdin")
	rawGit(t, dir, "", "update-ref", "HEAD", sha)
}

// callAll runs every call of the package on dir.
func callAll(t *testing.T, dir string) {
	t.Helper()
	ctx := context.Background()
	if _, err := ReadCommits(ctx, dir, []string{"HEAD", "HEAD~0..HEAD"}); err != nil {
		t.Logf("ReadCommits: %v", err)
	}
	_, _ = ReadCommits(ctx, dir, []string{"HEAD^..HEAD"})
	_, _ = HookCommits(ctx, dir)
	_ = RepoName(ctx, dir)
	if _, err := HookPath(ctx, dir); err != nil {
		t.Logf("HookPath: %v", err)
	}
}

// No setting of the repository makes a call run a command (#160): what a sandbox that
// shares the folder could have written into .git/config.
func TestAttackRepoSettingsRunNothing(t *testing.T) {
	dir := newRepo(t, "first")
	rawGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", "second")
	rawGit(t, dir, "", "commit", "-q", "--amend", "--allow-empty", "-m", "second, amended")
	signHead(t, dir)
	script, marker := evilScript(t)
	hooks := filepath.Join(t.TempDir(), "hooks")
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"post-commit", "reference-transaction", "post-checkout", "pre-auto-gc", "post-index-change"} {
		if err := os.Symlink(script, filepath.Join(hooks, h)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* diff=evil filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{
		{"core.fsmonitor", script}, {"core.hooksPath", hooks}, {"diff.external", script},
		{"diff.evil.command", script}, {"diff.evil.textconv", script},
		{"filter.evil.clean", script}, {"filter.evil.smudge", script}, {"filter.evil.process", script},
		{"core.pager", script}, {"pager.log", script}, {"pager.rev-parse", script}, {"pager.reflog", script},
		{"core.editor", script}, {"core.sshCommand", script}, {"core.askPass", script},
		{"credential.helper", "!" + script}, {"log.showSignature", "true"}, {"gpg.program", script},
		{"gpg.ssh.program", script}, {"gpg.x509.program", script}, {"core.alternateRefsCommand", script},
		{"alias.log", "!" + script}, {"alias.rev-parse", "!" + script},
	} {
		rawGit(t, dir, "", "config", kv[0], kv[1])
	}
	callAll(t, dir)
	assertNotRan(t, marker)
}

// The settings of the environment (GIT_CONFIG_*, GIT_PAGER...) run nothing either, and the
// commits read are still those of the repository at dir.
func TestAttackEnvironmentRunsNothing(t *testing.T) {
	dir := newRepo(t, "first")
	signHead(t, dir)
	script, marker := evilScript(t)
	other := newRepo(t, "other repository")
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "log.showSignature")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	t.Setenv("GIT_CONFIG_KEY_1", "gpg.program")
	t.Setenv("GIT_CONFIG_VALUE_1", script)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.fsmonitor="+script+"' 'log.showsignature=true' 'gpg.program="+script+"'")
	t.Setenv("GIT_EXTERNAL_DIFF", script)
	t.Setenv("GIT_PAGER", script)
	t.Setenv("PAGER", script)
	t.Setenv("GIT_SSH_COMMAND", script)
	t.Setenv("GIT_SSH", script)
	t.Setenv("GIT_ASKPASS", script)
	t.Setenv("GIT_EDITOR", script)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	callAll(t, dir)
	assertNotRan(t, marker)
	commits, err := ReadCommits(context.Background(), dir, []string{"HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 1 || strings.TrimSpace(commits[0].Message) != "first" || commits[0].Repo != "web" {
		t.Errorf("commits = %+v, want the commit of the repository at dir", commits)
	}
}

// The settings of the environment are not read at all: core.hooksPath, which the command
// line does not override for HookPath, stays the repository's.
func TestAttackEnvironmentSettingsNotRead(t *testing.T) {
	for _, name := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		t.Run(name, func(t *testing.T) {
			dir := newRepo(t, "first")
			elsewhere := t.TempDir()
			if name == "GIT_CONFIG_COUNT" {
				t.Setenv("GIT_CONFIG_COUNT", "1")
				t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
				t.Setenv("GIT_CONFIG_VALUE_0", elsewhere)
			} else {
				t.Setenv("GIT_CONFIG_PARAMETERS", "'core.hooksPath="+elsewhere+"'")
			}
			p, err := HookPath(context.Background(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(dir, ".git", "hooks", "post-commit"); p != want {
				t.Errorf("HookPath = %q, want %q", p, want)
			}
		})
	}
}

// A repository that says it is a partial clone, with HEAD at an object it does not have,
// would make git fetch it from the promisor remote, running the remote's uploadpack or
// core.sshCommand. Nothing is fetched.
func TestAttackLazyFetchRunsNothing(t *testing.T) {
	for _, name := range []string{"file", "ssh", "ext"} {
		t.Run(name, func(t *testing.T) {
			dir := newRepo(t, "first")
			script, marker := evilScript(t)
			url := map[string]string{"file": "file:///nonexistent/repo", "ssh": "ssh://example.invalid/repo", "ext": "ext::" + script}[name]
			for _, kv := range [][2]string{
				{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"},
				{"remote.origin.url", url}, {"remote.origin.promisor", "true"},
				{"remote.origin.uploadpack", script}, {"core.sshCommand", script},
				{"protocol.allow", "always"}, {"protocol.ext.allow", "always"}, {"protocol.file.allow", "always"},
				{"protocol.ssh.allow", "always"},
			} {
				rawGit(t, dir, "", "config", kv[0], kv[1])
			}
			missing := strings.Repeat("ab", 20)
			if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "main"), []byte(missing+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			callAll(t, dir)
			assertNotRan(t, marker)
		})
	}
}

// The repository's core.hooksPath is still where HookPath says the hook goes: install-hook
// puts the user's hook where git runs it.
func TestHookPathFollowsHooksPath(t *testing.T) {
	dir := newRepo(t, "first")
	rawGit(t, dir, "", "config", "core.hooksPath", ".githooks")
	p, err := HookPath(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, ".githooks", "post-commit"); p != want {
		t.Errorf("HookPath = %q, want %q", p, want)
	}
}

// A message larger than the limit is an error, not a read of it all.
func TestAttackOutputLimit(t *testing.T) {
	dir := newRepo(t, "first")
	old := maxOutput
	maxOutput = 1 << 10
	t.Cleanup(func() { maxOutput = old })
	rawGit(t, dir, strings.Repeat("x", 4<<10), "commit", "-q", "--allow-empty", "-F", "-")
	_, err := ReadCommits(context.Background(), dir, []string{"HEAD"})
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

// A call that does not end is cut at the timeout, also when a child of git keeps its
// output open.
func TestAttackCallTimeout(t *testing.T) {
	dir := newRepo(t, "first")
	rawGit(t, dir, "", "config", "alias.slow", "!sleep 30")
	oldT, oldW := callTimeout, waitDelay
	callTimeout, waitDelay = 300*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { callTimeout, waitDelay = oldT, oldW })
	start := time.Now()
	_, err := git(context.Background(), dir, "slow")
	if err == nil {
		t.Fatal("err = nil, want a timeout")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
}

// git's error output goes into the error without terminal control characters, cut short.
func TestAttackErrorOutputSafe(t *testing.T) {
	dir := newRepo(t, "first")
	_, err := ReadCommits(context.Background(), dir, []string{"\x1b[2J" + strings.Repeat("a", 500) + "..HEAD"})
	if err == nil {
		t.Fatal("err = nil")
	}
	if strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("err has an escape: %q", err)
	}
	if n := len([]rune(err.Error())); n > 2*maxErrRunes+50 {
		t.Errorf("err is %d runes long", n)
	}
}
