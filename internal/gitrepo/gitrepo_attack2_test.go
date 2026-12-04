package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Settings that reach git through another file (include.path, includeIf, the config of a
// work tree) are overridden on the command line like those of .git/config itself.
func TestAttackIncludedConfigRunsNothing(t *testing.T) {
	dir := newRepo(t, "first")
	signHead(t, dir)
	script, marker := evilScript(t)
	hooks := filepath.Join(t.TempDir(), "hooks")
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"post-commit", "reference-transaction", "post-checkout"} {
		if err := os.Symlink(script, filepath.Join(hooks, h)); err != nil {
			t.Fatal(err)
		}
	}
	inc := filepath.Join(t.TempDir(), "inc.cfg")
	body := "[core]\n\tfsmonitor = " + script + "\n\thooksPath = " + hooks + "\n\tpager = " + script +
		"\n[log]\n\tshowSignature = true\n[gpg]\n\tprogram = " + script + "\n[diff]\n\texternal = " + script + "\n"
	if err := os.WriteFile(inc, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rawGit(t, dir, "", "config", "include.path", inc)
	rawGit(t, dir, "", "config", "includeIf.gitdir:"+dir+"/.path", inc)
	rawGit(t, dir, "", "config", "includeIf.onbranch:main.path", inc)
	rawGit(t, dir, "", "config", "extensions.worktreeConfig", "true")
	rawGit(t, dir, "", "config", "core.repositoryformatversion", "1")
	if err := os.WriteFile(filepath.Join(dir, ".git", "config.worktree"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	callAll(t, dir)
	assertNotRan(t, marker)
}

// A repository that points git at another work tree, or asks for gc, runs nothing.
func TestAttackWorktreeSettingsRunNothing(t *testing.T) {
	dir := newRepo(t, "first")
	script, marker := evilScript(t)
	for _, kv := range [][2]string{
		{"core.worktree", t.TempDir()}, {"core.fsmonitor", script}, {"core.untrackedCache", "true"},
		{"gc.auto", "1"}, {"gc.autoDetach", "false"}, {"maintenance.auto", "true"},
	} {
		rawGit(t, dir, "", "config", kv[0], kv[1])
	}
	callAll(t, dir)
	assertNotRan(t, marker)
}

// What git sets for a hook (GIT_DIR, GIT_INDEX_FILE...) does not misdirect the call: the
// commit read is HEAD of dir.
func TestHookEnvironmentReadsHead(t *testing.T) {
	dir := newRepo(t, "first")
	rawGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", "second")
	other := newRepo(t, "other repository")
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	t.Setenv("GIT_PREFIX", "")
	commits, err := HookCommits(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 1 || !strings.HasPrefix(commits[0].Message, "second") {
		t.Errorf("commits = %+v", commits)
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	commits, err = HookCommits(context.Background(), dir)
	if err != nil || len(commits) != 1 || !strings.HasPrefix(commits[0].Message, "second") {
		t.Errorf("commits = %+v, err = %v", commits, err)
	}
}

// A revision that looks like an option, alone or as an end of a range, makes no file.
func TestAttackRevisionAsOption(t *testing.T) {
	dir := newRepo(t, "first")
	out := filepath.Join(t.TempDir(), "out")
	for _, rev := range []string{
		"--output=" + out, "-1", "--upload-pack=x", "--exec=x",
		"HEAD..--output=" + out, "--output=" + out + "..HEAD", "HEAD^..--all", "..--output=" + out,
	} {
		_, _ = ReadCommits(context.Background(), dir, []string{rev})
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("a revision made git write %s", out)
	}
}

// A replace ref (made by whoever wrote the folder) must not change the commit read, and
// runs nothing.
func TestAttackReplaceRefsIgnored(t *testing.T) {
	dir := newRepo(t, "first")
	rawGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", "second")
	script, marker := evilScript(t)
	rawGit(t, dir, "", "replace", "HEAD", "HEAD~1")
	rawGit(t, dir, "", "config", "core.fsmonitor", script)
	callAll(t, dir)
	assertNotRan(t, marker)
	commits, err := ReadCommits(context.Background(), dir, []string{"HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) == 1 && strings.TrimSpace(commits[0].Message) != "second" {
		t.Errorf("message = %q: a replace ref changed what was read", commits[0].Message)
	}
}

// The output of a range over the limit stops the call.
func TestAttackRangeOutputLimit(t *testing.T) {
	dir := newRepo(t, "first")
	for i := 0; i < 10; i++ {
		rawGit(t, dir, "", "commit", "-q", "--allow-empty", "-m", "c")
	}
	old := maxOutput
	maxOutput = 200
	t.Cleanup(func() { maxOutput = old })
	if _, err := ReadCommits(context.Background(), dir, []string{"HEAD~10..HEAD"}); err == nil {
		t.Error("err = nil, want ErrTooLarge")
	}
}

// Control characters in a git argument (the revision) or in git's error never reach the
// error, the C1 ones and an OSC included.
func TestAttackErrorControlChars(t *testing.T) {
	dir := newRepo(t, "first")
	for _, rev := range []string{"\x1b]0;title\x07nope", "\u009b2Jnope", "no\rpe\x01x", "\x1b[31mred..HEAD"} {
		_, err := ReadCommits(context.Background(), dir, []string{rev})
		if err == nil {
			t.Fatalf("%q: err = nil", rev)
		}
		for _, r := range err.Error() {
			if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
				t.Errorf("%q: error has control %U: %q", rev, r, err)
				break
			}
		}
	}
}
