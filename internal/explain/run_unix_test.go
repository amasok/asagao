//go:build unix

package explain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/poll"
)

// The tests of running the command (explain-command design.md 10 章の 4): the fake
// commands are small shell scripts written by the tests. Nothing waits a fixed time: a
// command that must not end yet reads a FIFO, which the test writes to let it go.

// script writes a shell script (the fake command) and returns its path.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "my-explain")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// fifo makes a FIFO a fake command reads to wait for the test. If the test ends before it
// let the command go, the command is let go then (when it is reading).
func fifo(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_, _ = f.WriteString("\n")
			f.Close()
		}
	})
	return p
}

// letGo lets the command reading the FIFO go on (it waits until the command reads it).
func letGo(t *testing.T, fifo string) {
	t.Helper()
	f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
}

// run starts argv for gid and waits for how it ended.
func run(t *testing.T, argv []string, gid string) error {
	t.Helper()
	r, err := New(argv).Start(gid)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return (<-r.Done).Err
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The arguments reach the command as they are, with the gid in them, and no shell reads
// them.
func TestRunArguments(t *testing.T) {
	out := filepath.Join(t.TempDir(), "args")
	cmd := script(t, `for a in "$@"; do printf '%s\n' "$a"; done > `+out)
	argv := []string{cmd, "open", "{gid}", "--task={gid}", "/p/{gid}.html", "{name}", "a b", "$(touch " + out + ".pwned)", "; echo x", "*", "~/x"}
	if err := run(t, argv, "desk:0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	want := "open\ndesk:0123456789abcdef\n--task=desk:0123456789abcdef\n/p/desk:0123456789abcdef.html\n{name}\na b\n$(touch " + out + ".pwned)\n; echo x\n*\n~/x\n"
	if got := read(t, out); got != want {
		t.Errorf("arguments:\n%s\nwant:\n%s", got, want)
	}
	if _, err := os.Stat(out + ".pwned"); err == nil {
		t.Error("an argument was run by a shell")
	}
}

// The standard input is empty and the standard output dropped (both /dev/null); the
// command leads its own session (it has no controlling terminal, so /dev/tty cannot be
// opened); the folder is the one asagao runs in.
func TestRunHasNoTerminal(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	cmd := script(t, `if [ /dev/stdout -ef /dev/null ]; then out=null; else out=other; fi
{
if read x; then echo "stdin: got $x"; else echo "stdin: end"; fi
if [ /dev/stdin -ef /dev/null ]; then echo "stdin: null"; fi
echo "stdout: $out"
if (: < /dev/tty) 2>/dev/null; then echo "tty: open"; else echo "tty: none"; fi
if [ "$(ps -o pgid= -p $$ | tr -d ' ')" = "$$" ]; then echo "group: own"; else echo "group: parent's"; fi
echo "pwd: $(pwd -P)"
} > `+out+`
echo "this goes nowhere"`)
	if err := run(t, []string{cmd, "{gid}"}, "1"); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if wd, err = filepath.EvalSymlinks(wd); err != nil {
		t.Fatal(err)
	}
	want := "stdin: end\nstdin: null\nstdout: null\ntty: none\ngroup: own\npwd: " + wd + "\n"
	if got := read(t, out); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// The environment has no token (asagao's, another service's), nothing of ASAGAO_, and
// keeps PATH and HOME; PWD is not rewritten.
func TestRunEnvironment(t *testing.T) {
	t.Setenv("ASANA_TOKEN", "secret-asana")
	t.Setenv("ASANA_CLIENT_SECRET", "secret-client")
	t.Setenv("ASAGAO_ACTOR", "cli")
	t.Setenv("ASAGAO_LANG", "en")
	t.Setenv("GH_TOKEN", "secret-gh")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret-aws")
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "secret-op")
	t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.sock")
	t.Setenv("DATABASE_URL", "postgres://u:secret-db@db/x")
	t.Setenv("PGPASSWORD", "secret-pg")
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(k, "secret-ai") // (Issue #453: [agent] gets them, this command does not)
	}
	t.Setenv("EXPLAIN_TEST_PLAIN", "kept")
	out := filepath.Join(t.TempDir(), "env")
	cmd := script(t, "env > "+out)
	if err := run(t, []string{cmd, "{gid}"}, "1"); err != nil {
		t.Fatal(err)
	}
	got := read(t, out)
	for _, no := range []string{"secret-", "ASANA_", "ASAGAO_", "GH_TOKEN", "OP_SERVICE", "SSH_AUTH_SOCK", "DATABASE_URL"} {
		if strings.Contains(got, no) {
			t.Errorf("the environment has %s:\n%s", no, got)
		}
	}
	lines := strings.Split(got, "\n")
	for _, yes := range []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "EXPLAIN_TEST_PLAIN=kept"} {
		if !slices.Contains(lines, yes) {
			t.Errorf("the environment lacks %s:\n%s", yes, got)
		}
	}
}

// ASAGAO_REQUIRE_APPROVAL is put back as 1 when asagao's own environment has it on, and
// only then: the value itself never reaches the command.
func TestEnvRequireApproval(t *testing.T) {
	base := []string{"PATH=/bin", "ASAGAO_LANG=en", "PWD=/here", "GH_TOKEN=g"}
	for v, on := range map[string]bool{"1": true, "true": true, " Yes ": true, "on": true, "maybe": true, "2": true,
		"": false, "0": false, "false": false, "No": false, " off ": false} {
		got := env(append(slices.Clone(base), "ASAGAO_REQUIRE_APPROVAL="+v))
		want := []string{"PATH=/bin", "PWD=/here"}
		if on {
			want = append(want, "ASAGAO_REQUIRE_APPROVAL=1")
		}
		if !slices.Equal(got, want) {
			t.Errorf("ASAGAO_REQUIRE_APPROVAL=%q: %q, want %q", v, got, want)
		}
	}
	if got := env(base); !slices.Equal(got, []string{"PATH=/bin", "PWD=/here"}) {
		t.Errorf("not set: %q", got)
	}
	// a look-alike name is not it
	if got := env(append(slices.Clone(base), "XASAGAO_REQUIRE_APPROVAL=1", "asagao_require_approval=1")); slices.Contains(got, "ASAGAO_REQUIRE_APPROVAL=1") {
		t.Errorf("look-alike: %q", got)
	}
}

func TestRunEnvironmentRequireApproval(t *testing.T) {
	t.Setenv("ASAGAO_REQUIRE_APPROVAL", "yes")
	out := filepath.Join(t.TempDir(), "env")
	cmd := script(t, "env > "+out)
	if err := run(t, []string{cmd, "{gid}"}, "1"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, out); !slices.Contains(strings.Split(got, "\n"), "ASAGAO_REQUIRE_APPROVAL=1") || strings.Contains(got, "=yes") {
		t.Errorf("%s", got)
	}
}

// A command that ends other than with 0 gives the first line of its standard error that
// is not empty, safe to show; with none, its name and how it ended.
func TestRunFailureLine(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"first line only", `echo "page for $1 not found" >&2; echo more >&2; echo and more >&2; exit 1`, "page for 1210512345678901 not found"},
		{"controls", `printf '\033[2J\033[Hpage\007 not found\n' >&2; exit 1`, "[2J[Hpage not found"},
		{"starts with empty lines", `printf '\n\n   \n\t\nreal line\nnext\n' >&2; exit 2`, "real line"},
		{"not UTF-8", `printf 'bad \377 byte\n' >&2; exit 1`, "bad \uFFFD byte"},
		{"long line", `printf '%0300d\n' 0 >&2; exit 1`, strings.Repeat("0", 200) + "…"},
		{"standard output is not it", `echo "on stdout"; exit 3`, "my-explain が 3 で終わりました"},
		{"empty", `exit 3`, "my-explain が 3 で終わりました"},
		{"only empty lines", `printf '\n \n' >&2; exit 4`, "my-explain が 4 で終わりました"},
		{"signal", `kill -KILL $$`, "my-explain がシグナルで終わりました"},
		{"signal with a line", `echo dying >&2; kill -TERM $$`, "dying"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := run(t, []string{script(t, tc.body), "{gid}"}, "1210512345678901")
			if err == nil || i18n.Message(i18n.Ja, err) != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
	// in English too
	err := run(t, []string{script(t, "exit 3"), "{gid}"}, "1")
	if got := i18n.Message(i18n.En, err); got != "my-explain ended with 3" {
		t.Errorf("English: %q", got)
	}
}

// With 0, whatever was written to the standard error is not shown.
func TestRunSuccessIgnoresStderr(t *testing.T) {
	if err := run(t, []string{script(t, `echo "a warning" >&2; exit 0`), "{gid}"}, "1"); err != nil {
		t.Errorf("err = %v", err)
	}
}

// A megabyte on the standard error does not block the command (a file, not a pipe), and
// only its start is read.
func TestRunHugeStderr(t *testing.T) {
	done := filepath.Join(t.TempDir(), "done")
	cmd := script(t, `echo "the first line" >&2
head -c 1048576 /dev/zero | tr '\0' 'x' >&2
echo wrote > `+done+`
exit 1`)
	err := run(t, []string{cmd, "{gid}"}, "1")
	if err == nil || err.Error() != "the first line" {
		t.Errorf("err = %.300v", err)
	}
	if read(t, done) != "wrote\n" {
		t.Error("the command did not write it all")
	}
	// one line of a megabyte: read to 4 KiB, shown to 200 characters
	cmd = script(t, `head -c 1048576 /dev/zero | tr '\0' 'x' >&2; exit 1`)
	err = run(t, []string{cmd, "{gid}"}, "1")
	if want := strings.Repeat("x", lineMax) + "…"; err == nil || err.Error() != want {
		t.Errorf("err = %.300v", err)
	}
}

// A grandchild that keeps the standard error open does not hold the result back; and
// when it writes there after asagao closed its own end (as when asagao has ended), it is
// not ended by the write: it goes on to its next line.
func TestRunGrandchildOutlivesTheResult(t *testing.T) {
	dir := t.TempDir()
	gate := fifo(t, dir, "gate")
	marker := filepath.Join(dir, "marker")
	cmd := script(t, `( read x < `+gate+`; echo "late line" >&2; echo "second late line" >&2; echo next > `+marker+` ) &
echo "first line" >&2
exit 1`)
	r := New([]string{cmd, "{gid}"})
	started, err := r.Start("1")
	if err != nil {
		t.Fatal(err)
	}
	// the result comes while the grandchild still waits at the gate
	if err := (<-started.Done).Err; err == nil || err.Error() != "first line" {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the grandchild went on before the gate was opened")
	}
	letGo(t, gate)
	poll.Until(t, "the grandchild wrote to the standard error and went on", func() bool {
		b, err := os.ReadFile(marker)
		return err == nil && string(b) == "next\n"
	})
}

// The file of the standard error has no name: nothing is left in the temporary folder,
// while the command runs or after.
func TestRunLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	gate := fifo(t, dir, "gate")
	cmd := script(t, `echo "line" >&2; read x < `+gate+`; exit 1`)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	empty := func(when string) {
		t.Helper()
		es, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			t.Errorf("%s: %s is left in the temporary folder", when, e.Name())
		}
	}
	started, err := New([]string{cmd, "{gid}"}).Start("1")
	if err != nil {
		t.Fatal(err)
	}
	empty("while it runs")
	letGo(t, gate)
	if err := (<-started.Done).Err; err == nil || err.Error() != "line" {
		t.Errorf("err = %v", err)
	}
	empty("after it ended")
}

// At most MaxRunning commands run at once: the next is not started (ErrBusy), also when
// nobody waits for the others any more; one that ended makes room.
func TestRunBusy(t *testing.T) {
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	cmd := script(t, `echo "$1" >> `+ran+`; read x < `+dir+`/gate-$1`)
	r := New([]string{cmd, "{gid}"})
	var runs []*Run
	for i := 1; i <= MaxRunning; i++ {
		fifo(t, dir, fmt.Sprintf("gate-%d", i))
		started, err := r.Start(fmt.Sprint(i))
		if err != nil {
			t.Fatalf("command %d: %v", i, err)
		}
		runs = append(runs, started)
	}
	fifo(t, dir, "gate-5")
	for range 3 {
		if _, err := r.Start("5"); !errors.Is(err, ErrBusy) {
			t.Fatalf("one more: %v", err)
		}
	}
	// another Runner (another asagao) counts its own
	other := New([]string{script(t, "exit 0"), "{gid}"})
	if started, err := other.Start("1"); err != nil {
		t.Errorf("another Runner: %v", err)
	} else {
		<-started.Done
	}
	letGo(t, filepath.Join(dir, "gate-2"))
	if err := (<-runs[1].Done).Err; err != nil {
		t.Errorf("command 2: %v", err)
	}
	started, err := r.Start("5")
	if err != nil {
		t.Fatalf("after one ended: %v", err)
	}
	if _, err := r.Start("6"); !errors.Is(err, ErrBusy) {
		t.Fatalf("full again: %v", err)
	}
	for _, i := range []int{1, 3, 4, 5} {
		letGo(t, filepath.Join(dir, fmt.Sprintf("gate-%d", i)))
	}
	for _, x := range []*Run{runs[0], runs[2], runs[3], started} {
		if err := (<-x.Done).Err; err != nil {
			t.Errorf("%v", err)
		}
	}
	got := strings.Fields(read(t, ran))
	slices.Sort(got)
	if want := []string{"1", "2", "3", "4", "5"}; !slices.Equal(got, want) {
		t.Errorf("ran for %q, want %q", got, want)
	}
}

// A gid of another form runs nothing, and a command that is not there says so; neither
// takes one of the MaxRunning places.
func TestRunRefusals(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	r := New([]string{script(t, `echo "$1" >> `+ran), "{gid}"})
	for _, g := range []string{"", "--help", "../1", "local:abc", "gh:PVTI_x", "1 2", "1\n2", "t1", "desk:XYZ"} {
		if _, err := r.Start(g); !errors.Is(err, ErrBadGID) {
			t.Errorf("Start(%q): %v", g, err)
		}
	}
	started, err := r.Start("42")
	if err != nil {
		t.Fatal(err)
	}
	<-started.Done
	if got := read(t, ran); got != "42\n" {
		t.Errorf("ran for %q", got)
	}

	missing := New([]string{filepath.Join(t.TempDir(), "no-such-explain"), "{gid}"})
	for range MaxRunning + 2 {
		_, err := missing.Start("1")
		if err == nil || errors.Is(err, ErrBusy) || i18n.Message(i18n.Ja, err) != "no-such-explain が見つかりません" {
			t.Fatalf("missing command: %v", err)
		}
	}
	// a bare name that is not in PATH, and a file that cannot be run
	t.Setenv("PATH", t.TempDir())
	if _, err := New([]string{"no-such-explain", "{gid}"}).Start("1"); err == nil || !strings.Contains(err.Error(), "no-such-explain が見つかりません") {
		t.Errorf("not in PATH: %v", err)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(plain, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New([]string{plain, "{gid}"}).Start("1"); err == nil || !strings.Contains(err.Error(), "plain が見つかりません") {
		t.Errorf("not executable: %v", err)
	}
	if _, err := New(nil).Start("1"); err == nil {
		t.Error("no command: no error")
	}
}

// A bare name is looked for in PATH, never in the current folder.
func TestRunBareNameFromPath(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	cmd := script(t, "echo ran > "+out)
	t.Setenv("PATH", filepath.Dir(cmd)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := run(t, []string{"my-explain", "{gid}"}, "1"); err != nil {
		t.Fatal(err)
	}
	if read(t, out) != "ran\n" {
		t.Error("not run")
	}
	t.Chdir(filepath.Dir(cmd))
	t.Setenv("PATH", t.TempDir())
	if _, err := New([]string{"my-explain", "{gid}"}).Start("1"); err == nil {
		t.Error("a bare name was run from the current folder")
	}
}
