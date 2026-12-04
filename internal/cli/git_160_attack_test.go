package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// poisonGit writes what a sandbox that shares the folder could into the repository's
// settings, and into the environment, all pointing at one script; it returns the file the
// script leaves when it runs. The hooks folder it sets has no post-commit (install-hook
// would not be told the folder is the user's).
func poisonGit(t *testing.T, repo string) (marker string) {
	t.Helper()
	d := t.TempDir()
	marker = filepath.Join(d, "ran")
	script := filepath.Join(d, "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+marker+"'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	inc := filepath.Join(d, "inc.cfg")
	if err := os.WriteFile(inc, []byte("[core]\n\tfsmonitor = "+script+"\n\tpager = "+script+"\n[log]\n\tshowSignature = true\n[gpg]\n\tprogram = "+script+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{
		{"core.fsmonitor", script}, {"core.pager", script}, {"pager.log", script}, {"pager.rev-parse", script},
		{"pager.reflog", script}, {"core.sshCommand", script}, {"core.askPass", script},
		{"log.showSignature", "true"}, {"gpg.program", script}, {"diff.external", script},
		{"alias.log", "!" + script}, {"include.path", inc},
	} {
		runGit(t, repo, "config", kv[0], kv[1])
	}
	hooks := filepath.Join(d, "hooks")
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"reference-transaction", "post-checkout", "post-index-change", "pre-auto-gc"} {
		if err := os.Symlink(script, filepath.Join(hooks, h)); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "config", "core.hooksPath", hooks)
	for k, v := range map[string]string{
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.fsmonitor", "GIT_CONFIG_VALUE_0": script,
		"GIT_CONFIG_PARAMETERS": "'core.fsmonitor=" + script + "' 'log.showsignature=true' 'gpg.program=" + script + "'",
		"GIT_EXTERNAL_DIFF":     script, "GIT_PAGER": script, "PAGER": script, "GIT_SSH_COMMAND": script,
		"GIT_ASKPASS": script, "GIT_EDITOR": script, "GIT_PROXY_COMMAND": script,
	} {
		t.Setenv(k, v)
	}
	return marker
}

func assertGitNotRan(t *testing.T, marker string) {
	t.Helper()
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a command from the repository's settings or the environment ran: %s", b)
	}
}

func newStdinGit(dir, stdin string, args ...string) *exec.Cmd {
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	c.Stdin = strings.NewReader(stdin)
	return c
}

// scan (also the hook's form, and a range), install-hook and uninstall-hook run nothing
// that the repository's settings or the environment name, and still do their work.
func TestGitAttack160CLIRunsNothing(t *testing.T) {
	path := gitCLIEnv(t)
	repo := gitRepo(t)
	gitCommit(t, repo, "init")
	gitCommit(t, repo, "sofa #"+gitA)
	// a signed commit: log.showSignature would run gpg.program
	raw := runGit(t, repo, "cat-file", "commit", "HEAD")
	head, body, _ := strings.Cut(raw, "\n\n")
	sig := "gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----"
	c := newStdinGit(repo, head+"\n"+sig+"\n\n"+body+"\n", "hash-object", "-t", "commit", "-w", "--stdin")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	runGit(t, repo, "update-ref", "HEAD", strings.TrimSpace(string(out)))

	marker := poisonGit(t, repo)
	if out, err := runCLI(t, "git", "scan", "--offline", "-C", repo, "HEAD"); err != nil {
		t.Fatalf("scan: %v\n%s", err, out)
	}
	if _, comm := gitTask(t, path, gitA); len(comm) != 1 {
		t.Errorf("scan did not do its work: comments %q", comm)
	}
	if out, err := runCLI(t, "git", "scan", "--offline", "-C", repo, "HEAD~1..HEAD"); err != nil {
		t.Fatalf("scan range: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "git", "scan", "--hook", "-C", repo, "HEAD"); err != nil {
		t.Fatalf("hook: %v\n%s", err, out)
	}
	if out, err := runCLI(t, "git", "install-hook", "-C", repo); err != nil {
		t.Fatalf("install-hook: %v\n%s", err, out)
	}
	hooks := runGit(t, repo, "config", "core.hooksPath")
	if _, err := os.Stat(filepath.Join(hooks, "post-commit")); err != nil {
		t.Errorf("install-hook did not follow core.hooksPath: %v", err)
	}
	if out, err := runCLI(t, "git", "uninstall-hook", "-C", repo); err != nil {
		t.Fatalf("uninstall-hook: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(hooks, "post-commit")); err == nil {
		t.Error("uninstall-hook left the hook")
	}
	assertGitNotRan(t, marker)
}

// git scan --hook as git runs it (GIT_DIR and GIT_INDEX_FILE set, the folder being the
// work tree) reads the commit just made.
func TestGitAttack160HookWithGitEnvironment(t *testing.T) {
	path := gitCLIEnv(t)
	repo := gitRepo(t)
	gitCommit(t, repo, "init")
	gitCommit(t, repo, "sofa #"+gitA)
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(repo, ".git", "index"))
	if out, err := runCLI(t, "git", "scan", "--hook", "-C", repo, "HEAD"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, comm := gitTask(t, path, gitA); len(comm) != 1 {
		t.Errorf("hook with git's environment: comments %q", comm)
	}
}
