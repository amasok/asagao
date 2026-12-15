//go:build unix

package agentask

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

// The attack tests of Issue #173 stage 1 (design-command.md): the fake agents are small
// shell scripts written by the tests.

// attackCmd is a command with a short grace (the tests wait for it on purpose).
func attackCmd(argv []string, timeout time.Duration) *command {
	return &command{argv: argv, timeout: timeout, grace: 700 * time.Millisecond}
}

func readPid(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 0 {
		t.Fatalf("pid %q", b)
	}
	return pid
}

func mustBeGone(t *testing.T, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("process %d is left behind: %v", pid, err)
	}
}

// A grandchild that ignores SIGTERM (and a leader that does too) is gone, and Ask does
// not return before that, on a timeout.
func TestAttackTimeoutKillsTermIgnoringGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "trap '' TERM\n(trap '' TERM; exec sleep 60) &\necho $! > " + pidFile + "\nwhile :; do sleep 1; done"
	// The timeout leaves room for the script to write the pid file under -race and a
	// loaded machine (300ms was flaky in the full test run).
	c := attackCmd([]string{script(t, body)}, 2*time.Second)
	start := time.Now()
	_, err := c.Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Fatalf("err = %v", err)
	}
	mustBeGone(t, readPid(t, pidFile))
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("took %v", d)
	}
}

// The same when the context is cancelled.
func TestAttackCancelKillsTermIgnoringGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "trap '' TERM\n(trap '' TERM; exec sleep 60) &\necho $! > " + pidFile + "\nwhile :; do sleep 1; done"
	ctx, cancel := context.WithCancel(context.Background())
	c := attackCmd([]string{script(t, body)}, time.Minute)
	// Cancel once the grandchild exists, not after a fixed sleep (flaky under load).
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if b, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(b)) != "" {
				break
			}
		}
		cancel()
	}()
	_, err := c.Ask(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	mustBeGone(t, readPid(t, pidFile))
}

// A context that is already done starts nothing.
func TestAttackCancelledBeforeStartRunsNothing(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := attackCmd([]string{script(t, "touch "+marker+"; echo hi")}, time.Minute).Ask(ctx, "q")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the command was run")
	}
}

// An answer over 64 KiB stops the command: the group (a sleeping grandchild, and the
// leader that goes on) is gone, and the answer is cut without an error.
func TestAttackOverflowStopsGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	body := "(trap '' TERM; exec sleep 60) >/dev/null 2>&1 &\necho $! > " + pidFile + "\nyes xxxxxxxxx | head -c 300000\nsleep 60"
	c := attackCmd([]string{script(t, body)}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Truncated || len(ans.Text) > MaxAnswer || len(ans.Text) < MaxAnswer-8 {
		t.Fatalf("truncated=%v len=%d", ans.Truncated, len(ans.Text))
	}
	mustBeGone(t, readPid(t, pidFile))
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

// A command that ends well while its background child still holds the output: Ask comes
// back at once with the answer, and the child is gone.
func TestAttackNormalEndWithGrandchildHoldingOutput(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	c := attackCmd([]string{script(t, "sleep 60 &\necho $! > "+pidFile+"\necho answer\nexit 0")}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(ans.Text) != "answer" {
		t.Fatalf("answer %q", ans.Text)
	}
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Errorf("took %v: waited for the grandchild", d)
	}
	mustBeGone(t, readPid(t, pidFile))
}

// A child that does not hold the output but lives on after the end is killed as well, also
// when the command failed.
func TestAttackSilentGrandchildKilledAfterEnd(t *testing.T) {
	for _, exit := range []string{"0", "3"} {
		pidFile := filepath.Join(t.TempDir(), "pid")
		body := "sleep 60 >/dev/null 2>&1 </dev/null &\necho $! > " + pidFile + "\necho answer\nexit " + exit
		_, _ = attackCmd([]string{script(t, body)}, time.Minute).Ask(context.Background(), "")
		mustBeGone(t, readPid(t, pidFile))
	}
}

// A process that left the group (its own session) and holds the output does not keep Ask
// waiting for longer than the grace.
func TestAttackEscapedHolderDoesNotBlock(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("no perl to start a new session with")
	}
	c := attackCmd([]string{script(t, "perl -MPOSIX -e 'POSIX::setsid(); sleep 3' &\necho answer\nexit 0")}, time.Minute)
	start := time.Now()
	ans, err := c.Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(ans.Text) != "answer" {
		t.Fatalf("answer %q", ans.Text)
	}
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Errorf("took %v", d)
	}
}

// 200 KiB to a command that never reads its input does not stop it, and the same text is
// whole for one that does.
func TestAttackLargeInput(t *testing.T) {
	big := strings.Repeat("あいう\n", 200<<10/10)
	ans, err := attackCmd([]string{script(t, "echo hi")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != "hi" {
		t.Fatalf("unread: %q %v", ans.Text, err)
	}
	ans, err = attackCmd([]string{script(t, "cat | wc -c")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != strconv.Itoa(len(big)) {
		t.Fatalf("read: %q (want %d) %v", ans.Text, len(big), err)
	}
	// It reads a little and goes on without reading the rest.
	ans, err = attackCmd([]string{script(t, "head -c 10 >/dev/null; sleep 0.3; echo done")}, 20*time.Second).Ask(context.Background(), big)
	if err != nil || strings.TrimSpace(ans.Text) != "done" {
		t.Fatalf("partly read: %q %v", ans.Text, err)
	}
}

// The tokens of asagao and GitHub do not reach the command; ordinary variables do.
func TestAttackEnvAllNames(t *testing.T) {
	dropped := []string{"ASANA_ACCESS_TOKEN", "ASANA_CLIENT_ID", "ASAGAO_TOKEN", "ASAGAO_X", "OP_SESSION_my", "OP_SERVICE_ACCOUNT_TOKEN",
		"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "asana_lower",
		// other services' tokens and keys (Issue #183)
		"GITHUB_PERSONAL_ACCESS_TOKEN", "NPM_TOKEN", "gitlab_pat", "SLACK_API_KEY", "AWS_SECRET_ACCESS_KEY",
		"AWS_SESSION_TOKEN", "STRIPE_SECRET", "DB_PASSWORD", "MAPS_APIKEY", "SOME_CREDENTIALS",
		// names and values that do not say "token" (Issue #205)
		"STRIPE_KEY", "NPM_AUTH", "SSH_AUTH_SOCK", "DATABASE_URL", "HTTPS_PROXY"}
	kept := []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "CLAUDE_CODE_OAUTH_TOKEN", "GEMINI_API_KEY", "ANTHROPIC_AUTH_TOKEN",
		"GITHUB_ACTIONS", "ASANA", "MY_ASANA_X", "GH_HOST", "LANG_X", "TOKEN_X", "PLAIN_URL", "HTTP_PROXY"}
	for _, k := range append(append([]string{}, dropped...), kept...) {
		t.Setenv(k, "secretvalue")
	}
	t.Setenv("DATABASE_URL", "postgres://user:pass@db.example.com/app")
	t.Setenv("HTTPS_PROXY", "http://u:p@proxy:8080")
	t.Setenv("PLAIN_URL", "https://user@example.com/a@b")
	t.Setenv("HTTP_PROXY", "http://proxy:8080")
	ans, err := attackCmd([]string{script(t, "env")}, 10*time.Second).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, l := range strings.Split(ans.Text, "\n") {
		k, _, _ := strings.Cut(l, "=")
		have[k] = true
	}
	for _, k := range dropped {
		if have[k] {
			t.Errorf("%s reached the command", k)
		}
	}
	for _, k := range append(kept, "PATH", "HOME") {
		if !have[k] {
			t.Errorf("%s did not reach the command", k)
		}
	}
}

// The working folder is a new empty temporary folder, and it is gone afterwards (also
// after a timeout).
func TestAttackWorkDirIsEmptyAndRemoved(t *testing.T) {
	for _, slow := range []bool{false, true} {
		body := "pwd -P; ls -A | wc -l; touch leftover"
		if slow {
			body += "; sleep 30"
		}
		c := attackCmd([]string{script(t, body)}, 10*time.Second)
		ctx := context.Background()
		if slow {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 800*time.Millisecond)
			defer cancel()
		}
		ans, err := c.Ask(ctx, "")
		if !slow && err != nil {
			t.Fatal(err)
		}
		if slow && err == nil {
			t.Fatal("no error for a stopped command")
		}
		if slow {
			continue // the output is not returned for a stopped command: see below
		}
		lines := strings.Fields(ans.Text)
		if len(lines) != 2 || lines[1] != "0" {
			t.Fatalf("pwd and file count: %q", ans.Text)
		}
		if !strings.HasPrefix(filepath.Base(lines[0]), "asagao-ask-") {
			t.Errorf("folder %q", lines[0])
		}
		if _, err := os.Stat(lines[0]); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder is left: %v", err)
		}
	}
}

// The folder of a stopped command is removed too.
func TestAttackWorkDirRemovedAfterTimeout(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	_, err := attackCmd([]string{script(t, "touch leftover; sleep 30")}, 300*time.Millisecond).Ask(context.Background(), "")
	if err == nil {
		t.Fatal("no error")
	}
	left, _ := filepath.Glob(filepath.Join(tmp, "asagao-ask-*"))
	if len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

// The cut is at 64 KiB, never in the middle of a character, wherever the character
// starts relative to the cut.
func TestAttackTruncateNeverCutsCharacter(t *testing.T) {
	for pad := 0; pad < 4; pad++ {
		for _, ch := range []string{"あ", "😀", "é"} {
			data := strings.Repeat("x", pad) + strings.Repeat(ch, 40000)
			f := filepath.Join(t.TempDir(), "out")
			if err := os.WriteFile(f, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			ans, err := attackCmd([]string{script(t, "cat "+f)}, 20*time.Second).Ask(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			if !ans.Truncated || len(ans.Text) > MaxAnswer || !utf8.ValidString(ans.Text) || strings.ContainsRune(ans.Text, utf8.RuneError) {
				t.Errorf("pad=%d %q: truncated=%v len=%d valid=%v", pad, ch, ans.Truncated, len(ans.Text), utf8.ValidString(ans.Text))
			}
			if !strings.HasPrefix(data, ans.Text) {
				t.Errorf("pad=%d %q: the answer is not the head of the output", pad, ch)
			}
			if len(ans.Text) < MaxAnswer-utf8.UTFMax {
				t.Errorf("pad=%d %q: cut too early (%d)", pad, ch, len(ans.Text))
			}
		}
	}
}

// Exactly 64 KiB is whole; one byte more is cut.
func TestAttackTruncateBoundary(t *testing.T) {
	for _, tc := range []struct {
		n    int
		trun bool
	}{{MaxAnswer - 1, false}, {MaxAnswer, false}, {MaxAnswer + 1, true}} {
		f := filepath.Join(t.TempDir(), "out")
		if err := os.WriteFile(f, []byte(strings.Repeat("a", tc.n)), 0o600); err != nil {
			t.Fatal(err)
		}
		ans, err := attackCmd([]string{script(t, "cat "+f)}, 20*time.Second).Ask(context.Background(), "")
		if err != nil {
			t.Fatal(err)
		}
		if ans.Truncated != tc.trun || len(ans.Text) != min(tc.n, MaxAnswer) {
			t.Errorf("n=%d: truncated=%v len=%d", tc.n, ans.Truncated, len(ans.Text))
		}
	}
}

func controlsLeft(s string) []rune {
	var bad []rune
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == 0x1b {
			bad = append(bad, r)
		}
	}
	return bad
}

// Escape sequences, OSC 8 links, C1 controls (as UTF-8 and as raw bytes) and invalid
// UTF-8 do not come out.
func TestAttackAnswerIsTerminalSafe(t *testing.T) {
	body := `printf 'a\033[31mred\033[0m\n'
printf '\033]8;;http://evil.example/\033\\link\033]8;;\033\\\n'
printf '\033]0;title\007bell\007\n'
printf 'c1 \302\233 31m \302\235 x\n'
printf 'raw \233 \377\376 end\n'
printf 'cr\rnul\000nul\n'
printf 'tab\there\n'`
	ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if bad := controlsLeft(ans.Text); len(bad) > 0 {
		t.Errorf("controls left: %q in %q", bad, ans.Text)
	}
	if !utf8.ValidString(ans.Text) {
		t.Error("invalid UTF-8")
	}
	if !strings.Contains(ans.Text, "red") || !strings.Contains(ans.Text, "tab\there") {
		t.Errorf("the text itself is gone: %q", ans.Text)
	}
	if strings.Contains(ans.Text, "evil.example") && strings.Contains(ans.Text, "\x1b") {
		t.Error("link escape left")
	}
}

// Anything but 0 is a failure whatever was on the standard output; the last lines of the
// standard error are shown through termsafe.
func TestAttackFailureShowsCleanStderrTail(t *testing.T) {
	body := `echo partial answer
i=1; while [ $i -le 100 ]; do echo "line $i" >&2; i=$((i+1)); done
printf 'bad \033[31mred\033]8;;x\033\\ \302\233 end\n' >&2
exit 7`
	ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "")
	if err == nil {
		t.Fatalf("no error, answer %q", ans.Text)
	}
	msg := err.Error()
	if !strings.Contains(msg, "終わりの状態 7") || !strings.Contains(msg, "line 100") || strings.Contains(msg, "line 50\n") {
		t.Errorf("message:\n%s", msg)
	}
	if bad := controlsLeft(msg); len(bad) > 0 {
		t.Errorf("controls in the error: %q", bad)
	}
	if n := strings.Count(msg, "\n"); n > 21 {
		t.Errorf("%d lines of the standard error", n)
	}
	if !utf8.ValidString(msg) {
		t.Error("invalid UTF-8 in the error")
	}
}

// A huge standard error keeps only its end and does not stop the command.
func TestAttackHugeStderr(t *testing.T) {
	body := "yes eeeeeeeeeeeeeeeeeeeeeeeee | head -c 500000 >&2; echo END >&2; exit 1"
	_, err := attackCmd([]string{script(t, body)}, 20*time.Second).Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "END") || len(err.Error()) > 8<<10 {
		n := 0
		if err != nil {
			n = len(err.Error())
		}
		t.Fatalf("err len %d: %v", n, err)
	}
}

func TestAttackKilledBySignal(t *testing.T) {
	_, err := attackCmd([]string{script(t, "kill -9 $$")}, 10*time.Second).Ask(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "シグナル") {
		t.Fatalf("err = %v", err)
	}
}

func TestAttackEmptyAnswers(t *testing.T) {
	for _, body := range []string{"true", "printf '   \\n\\t\\n'", "printf '\\033\\007\\000'", "echo >&2 only stderr"} {
		ans, err := attackCmd([]string{script(t, body)}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || !strings.Contains(err.Error(), "空") {
			t.Errorf("%s: %q %v", body, ans.Text, err)
		}
	}
}

// sbx's own statuses are explained; another command's 125/127 are not.
func TestAttackSbxStatuses(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct {
		code int
		want string
	}{"125": {125, "sbx が動かせませんでした"}, "127": {127, "sandbox の中にそのコマンドがありません"}} {
		p := filepath.Join(dir, name, "sbx")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\necho oops >&2\nexit "+name+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := attackCmd([]string{p, "exec", "-i", "box", "claude"}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "oops") || !strings.Contains(err.Error(), "終わりの状態 "+name) {
			t.Errorf("sbx %s: %v", name, err)
		}
		other := script(t, "exit "+name)
		_, err = attackCmd([]string{other}, 10*time.Second).Ask(context.Background(), "q")
		if err == nil || strings.Contains(err.Error(), "sbx") || strings.Contains(err.Error(), "sandbox") {
			t.Errorf("other command %s: %v", name, err)
		}
	}
}

func TestAttackCommandNotFound(t *testing.T) {
	for _, argv := range [][]string{{"no-such-command-asagao-xyz"}, {""}, nil, {filepath.Join(t.TempDir(), "missing")}} {
		_, err := attackCmd(argv, time.Second).Ask(context.Background(), "q")
		if err == nil {
			t.Errorf("%q: no error", argv)
		}
	}
	// Only a bare name is looked for in PATH, and a directory in PATH is not asked about
	// a name given as a path: a relative path is not run from the (empty) folder either.
	if _, err := attackCmd([]string{"./agent.sh"}, time.Second).Ask(context.Background(), "q"); err == nil {
		t.Error("a relative path ran")
	}
}

// Questions asked at the same time do not mix.
func TestAttackConcurrentAsks(t *testing.T) {
	a := NewCommand([]string{script(t, "cat")}, 20*time.Second, false)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := strings.Repeat("q"+strconv.Itoa(i)+" ", 5000)
			ans, err := a.Ask(context.Background(), q)
			if err != nil || ans.Text != q {
				t.Errorf("ask %d: err=%v same=%v", i, err, ans.Text == q)
			}
		}()
	}
	wg.Wait()
}

// The second timeout shape: a command that never answers and a very short timeout comes
// back within the grace.
func TestAttackTimeoutIsPrompt(t *testing.T) {
	start := time.Now()
	_, err := attackCmd([]string{script(t, "sleep 60")}, 200*time.Millisecond).Ask(context.Background(), "")
	if err == nil {
		t.Fatal("no error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}
