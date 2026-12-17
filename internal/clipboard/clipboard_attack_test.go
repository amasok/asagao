package clipboard

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func linuxSys(f fakeBin, environ ...string) system {
	return system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath, environ: environ}
}

func TestAttackTextShapesGoThroughStdinUntouched(t *testing.T) {
	for name, text := range map[string]string{
		"dash":        "-selection primary",
		"dashdash":    "--version",
		"nul":         "a\x00b\x00",
		"newlines":    "a\n\n\nb\r\n",
		"shell":       "$(touch pwned);`touch pwned`;'\"|&>",
		"escape":      "\x1b]52;c;QUJD\x07",
		"invalid":     "\xff\xfe\xc3",
		"empty":       "",
		"exact limit": strings.Repeat("あ", MaxText/3) + strings.Repeat("a", MaxText%3),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeBin(t)
			f.add(t, "xclip", "")
			if _, err := copyWith(context.Background(), text, linuxSys(f)); err != nil {
				t.Fatal(err)
			}
			if got := f.read(t, "xclip", ".in"); got != text {
				t.Errorf("stdin = %q, want %q", got, text)
			}
			if got := f.read(t, "xclip", ".args"); got != "-selection\nclipboard\n-in\n" {
				t.Errorf("args = %q", got)
			}
			if _, err := os.Stat(filepath.Join(f.dir, "pwned")); err == nil {
				t.Fatal("a shell ran the text")
			}
		})
	}
}

func TestAttackLimitIsInBytes(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	s := linuxSys(f)
	// MaxText/3+1 three-byte runes is over the limit though far fewer runes than MaxText
	if _, err := copyWith(context.Background(), strings.Repeat("あ", MaxText/3+1), s); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if _, err := copyWith(context.Background(), strings.Repeat("a", 10<<20), s); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("10 MiB: %v", err)
	}
}

func TestAttackTokensAreNotPassed(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	environ := []string{
		"PATH=/usr/bin", "HOME=/h", "DISPLAY=:0",
		"ASAGAO_TOKEN=s1", "ASAGAO_DB=s2", "ASANA_ACCESS_TOKEN=s3", "GITHUB_TOKEN=s4", "GH_TOKEN=s5", "OP_SERVICE_ACCOUNT_TOKEN=s6",
		"ANTHROPIC_API_KEY=s7", "SSH_AUTH_SOCK=s8", "PATH_TOKEN=s9", "HOME2=s10", "path=s11", "LC_MESSAGES=s12",
		"=weird", "NOEQUALS", "DISPLAY2=s13", "LANG_TOKEN=s14",
	}
	if _, err := copyWith(context.Background(), "x", linuxSys(f, environ...)); err != nil {
		t.Fatal(err)
	}
	e := f.read(t, "xclip", ".env")
	for i := 1; i <= 14; i++ {
		if strings.Contains(e, "=s"+itoa(i)+"\n") {
			t.Errorf("s%d reached the command:\n%s", i, e)
		}
	}
	if strings.Contains(e, "NOEQUALS") {
		t.Errorf("a malformed entry passed:\n%s", e)
	}
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}

// The real lookup (exec.LookPath) refuses a command found through a relative PATH element.
func TestAttackRelativePathIsNotRun(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	script := "#!/bin/sh\ntouch '" + marker + "'\n"
	for _, name := range []string{"wl-copy", "xclip", "xsel"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	for _, p := range []string{".", "", "./", "bin:.", ":"} {
		t.Setenv("PATH", p)
		t.Setenv("DISPLAY", ":0")
		t.Setenv("WAYLAND_DISPLAY", "wayland-0")
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			t.Skip("macOS uses a fixed path, not PATH")
		}
		res, err := Copy(context.Background(), "x")
		if err == nil {
			t.Errorf("PATH=%q: ran %q", p, res.Command)
		}
		if _, serr := os.Stat(marker); serr == nil {
			t.Fatalf("PATH=%q: the command in the current folder ran", p)
		}
	}
}

func TestAttackNoCommandFoundIsErrNoCommand(t *testing.T) {
	f := newFakeBin(t)
	for _, goos := range []string{"windows", "plan9", "js", "wasip1", ""} {
		s := linuxSys(f)
		s.goos = goos
		if _, err := copyWith(context.Background(), "x", s); !errors.Is(err, ErrNoCommand) {
			t.Errorf("%q: %v", goos, err)
		}
	}
	// neither DISPLAY nor WAYLAND_DISPLAY
	f.add(t, "xclip", "")
	s := linuxSys(f)
	s.getenv = env()
	if _, err := copyWith(context.Background(), "x", s); !errors.Is(err, ErrNoCommand) {
		t.Errorf("no display: %v", err)
	}
	// darwin with a directory in place of pbcopy
	s = system{goos: "darwin", getenv: env(), pbcopy: f.dir}
	if _, err := copyWith(context.Background(), "x", s); !errors.Is(err, ErrNoCommand) {
		t.Errorf("pbcopy is a directory: %v", err)
	}
}

// A command that never reads its standard input, given a big text: no hang beyond the limit.
func TestAttackCommandIgnoresStdinHangs(t *testing.T) {
	f := newFakeBin(t)
	p := filepath.Join(f.dir, "xclip")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := copyWith(context.Background(), strings.Repeat("a", MaxText), linuxSys(f))
	var re *RunError
	if !errors.As(err, &re) || !re.Timeout {
		t.Fatalf("err = %#v", err)
	}
	if d := time.Since(start); d > Timeout+WaitDelay+time.Second {
		t.Fatalf("took %v", d)
	}
}

// A command that closes its stdin at once (EPIPE while writing) is an error, not a hang.
func TestAttackCommandClosesStdin(t *testing.T) {
	f := newFakeBin(t)
	p := filepath.Join(f.dir, "xclip")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec 0<&-\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	copyWith(context.Background(), strings.Repeat("a", MaxText), linuxSys(f))
	if d := time.Since(start); d > Timeout+WaitDelay+time.Second {
		t.Fatalf("took %v", d)
	}
}

// A command whose child keeps stdout open and runs on: Wait does not wait for it, and the
// process group's leftovers do not make Copy report a failure.
func TestAttackLeftoverChildAfterSuccess(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "(sleep 5 >/dev/null 2>&1 &)\nexit 0")
	start := time.Now()
	if _, err := copyWith(context.Background(), "x", linuxSys(f)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("took %v", d)
	}
}

func TestAttackCancelledContext(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := copyWith(ctx, "x", linuxSys(f))
	if err == nil {
		t.Fatal("a cancelled context copied")
	}
	var re *RunError
	if !errors.As(err, &re) || re.Timeout {
		t.Fatalf("err = %#v: a cancel is not a timeout", err)
	}
	if re.Error() == "" || re.Unwrap() == nil {
		t.Errorf("empty error: %#v", re)
	}
}

func TestAttackExitCodesAndSignals(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "kill -9 $$")
	_, err := copyWith(context.Background(), "x", linuxSys(f))
	var re *RunError
	if !errors.As(err, &re) || re.Timeout || re.Code != -1 {
		t.Fatalf("signal: %#v", err)
	}
	f.add(t, "xclip", "exit 255")
	_, err = copyWith(context.Background(), "x", linuxSys(f))
	if !errors.As(err, &re) || re.Code != 255 {
		t.Fatalf("255: %#v", err)
	}
	// a file that is not executable
	p := filepath.Join(f.dir, "xclip")
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = copyWith(context.Background(), "x", linuxSys(f))
	if !errors.As(err, &re) || re.Code != -1 {
		t.Fatalf("not executable: %#v", err)
	}
}

func TestAttackDarwinLocaleKeepsOthers(t *testing.T) {
	got := childEnv([]string{"LC_ALL=C", "LC_CTYPE=C", "LANG=C", "PATH=/p", "TOKEN=x"}, "darwin")
	want := map[string]bool{"LANG=C": true, "PATH=/p": true, "LC_CTYPE=UTF-8": true}
	if len(got) != len(want) {
		t.Fatalf("env = %v", got)
	}
	for _, kv := range got {
		if !want[kv] {
			t.Errorf("unexpected %q", kv)
		}
	}
	// linux keeps the locale as it is
	got = childEnv([]string{"LC_ALL=C", "LC_CTYPE=C"}, "linux")
	if len(got) != 2 {
		t.Errorf("linux env = %v", got)
	}
}
