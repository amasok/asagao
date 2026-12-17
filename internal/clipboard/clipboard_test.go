package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeBin is a folder of fake clipboard commands: each named one writes its standard input
// to <dir>/<name>.in and its environment to <dir>/<name>.env, then runs extra.
type fakeBin struct{ dir string }

func newFakeBin(t *testing.T) fakeBin { return fakeBin{dir: t.TempDir()} }

func (f fakeBin) add(t *testing.T, name, extra string) string {
	t.Helper()
	p := filepath.Join(f.dir, name)
	script := "#!/bin/sh\ncat > '" + p + ".in'\nenv > '" + p + ".env'\nprintf '%s\\n' \"$@\" > '" + p + ".args'\n" + extra + "\n"
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f fakeBin) read(t *testing.T, name, ext string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name+ext))
	if err != nil {
		t.Fatalf("%s%s: %v", name, ext, err)
	}
	return string(b)
}

// lookPath looks only in f's folder (the fake PATH).
func (f fakeBin) lookPath(name string) (string, error) {
	p := filepath.Join(f.dir, name)
	if _, err := os.Stat(p); err != nil {
		return "", exec.ErrNotFound
	}
	return p, nil
}

func env(kv ...string) func(string) string {
	return func(k string) string {
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i] == k {
				return kv[i+1]
			}
		}
		return ""
	}
}

func TestFindOrderWaylandFallsBackToXclip(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	f.add(t, "xsel", "")
	s := system{goos: "linux", getenv: env("WAYLAND_DISPLAY", "wayland-0", "DISPLAY", ":0"), lookPath: f.lookPath}
	c, err := findCommand(s)
	if err != nil || c.name != "xclip" || !slices.Equal(c.args, []string{"-selection", "clipboard", "-in"}) {
		t.Fatalf("findCommand = %+v, %v; want xclip", c, err)
	}
	f.add(t, "wl-copy", "")
	if c, _ := findCommand(s); c.name != "wl-copy" || len(c.args) != 0 {
		t.Fatalf("with wl-copy: %+v", c)
	}
	// No Wayland: X's, xsel when xclip is missing.
	g := newFakeBin(t)
	g.add(t, "wl-copy", "")
	g.add(t, "xsel", "")
	c, err = findCommand(system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: g.lookPath})
	if err != nil || c.name != "xsel" || !slices.Equal(c.args, []string{"--clipboard", "--input"}) {
		t.Fatalf("findCommand = %+v, %v; want xsel", c, err)
	}
}

func TestNotFound(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	for name, s := range map[string]system{
		"no display":     {goos: "linux", getenv: env(), lookPath: f.lookPath},
		"windows":        {goos: "windows", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath},
		"darwin missing": {goos: "darwin", getenv: env(), lookPath: f.lookPath, pbcopy: filepath.Join(f.dir, "nope")},
		"wayland only":   {goos: "linux", getenv: env("WAYLAND_DISPLAY", "w"), lookPath: f.lookPath},
	} {
		if _, err := copyWith(context.Background(), "x", s); !errors.Is(err, ErrNoCommand) {
			t.Errorf("%s: err = %v, want ErrNoCommand", name, err)
		}
	}
}

func TestCopyStdinAndEnv(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	text := "-n [見積もり](https://app.asana.com/0/0/1) $(touch x) `id`"
	environ := []string{"PATH=/usr/bin:/bin", "HOME=/h", "LANG=ja_JP.UTF-8", "LC_ALL=C", "DISPLAY=:0",
		"ASANA_TOKEN=secret1", "GITHUB_TOKEN=secret2", "GH_TOKEN=secret3", "ASAGAO_X=secret4", "AWS_SECRET_ACCESS_KEY=secret5"}
	res, err := copyWith(context.Background(), text, system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath, environ: environ})
	if err != nil || res.Command != "xclip" {
		t.Fatalf("copyWith = %+v, %v", res, err)
	}
	if got := f.read(t, "xclip", ".in"); got != text {
		t.Errorf("stdin = %q, want %q", got, text)
	}
	if got := f.read(t, "xclip", ".args"); got != "-selection\nclipboard\n-in\n" {
		t.Errorf("args = %q (the text must not be on the command line)", got)
	}
	e := f.read(t, "xclip", ".env")
	if strings.Contains(e, "secret") {
		t.Errorf("a token reached the command:\n%s", e)
	}
	for _, want := range []string{"LC_ALL=C", "DISPLAY=:0", "HOME=/h"} {
		if !strings.Contains(e, want) {
			t.Errorf("env lacks %s:\n%s", want, e)
		}
	}
}

func TestCopyDarwinLocale(t *testing.T) {
	f := newFakeBin(t)
	p := f.add(t, "pbcopy", "")
	environ := []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "LC_CTYPE=C", "GH_TOKEN=secret"}
	res, err := copyWith(context.Background(), "日本語", system{goos: "darwin", getenv: env(), lookPath: func(string) (string, error) {
		t.Fatal("PATH must not be looked at on macOS")
		return "", nil
	}, environ: environ, pbcopy: p})
	if err != nil || res.Command != "pbcopy" {
		t.Fatalf("copyWith = %+v, %v", res, err)
	}
	e := f.read(t, "pbcopy", ".env")
	if strings.Contains(e, "LC_ALL") || strings.Contains(e, "LC_CTYPE=C\n") || !strings.Contains(e, "LC_CTYPE=UTF-8") || strings.Contains(e, "secret") {
		t.Errorf("env = \n%s", e)
	}
	if got := f.read(t, "pbcopy", ".in"); got != "日本語" {
		t.Errorf("stdin = %q", got)
	}
}

func TestDarwinDefaultPath(t *testing.T) {
	c, err := findCommand(system{goos: "darwin", getenv: env()})
	if _, serr := os.Stat(pbcopyPath); serr != nil {
		if !errors.Is(err, ErrNoCommand) {
			t.Fatalf("err = %v", err)
		}
		return
	}
	if err != nil || c.path != pbcopyPath {
		t.Fatalf("findCommand = %+v, %v", c, err)
	}
}

func TestBackgroundChildDoesNotBlock(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "sleep 5 &")
	start := time.Now()
	if _, err := copyWith(context.Background(), "x", system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("Copy waited %v for the child left behind", d)
	}
}

func TestTimeout(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "sleep 10")
	start := time.Now()
	_, err := copyWith(context.Background(), "x", system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath})
	var re *RunError
	if !errors.As(err, &re) || !re.Timeout || re.Command != "xclip" {
		t.Fatalf("err = %#v, want a timeout", err)
	}
	if d := time.Since(start); d > Timeout+WaitDelay+time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestExitCode(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "exit 3")
	_, err := copyWith(context.Background(), "x", system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath})
	var re *RunError
	if !errors.As(err, &re) || re.Timeout || re.Code != 3 {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(re.Error(), "xclip") || !strings.Contains(re.Error(), "3") {
		t.Errorf("message = %q", re.Error())
	}
}

func TestTooLarge(t *testing.T) {
	f := newFakeBin(t)
	f.add(t, "xclip", "")
	s := system{goos: "linux", getenv: env("DISPLAY", ":0"), lookPath: f.lookPath}
	if _, err := copyWith(context.Background(), strings.Repeat("a", MaxText+1), s); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "xclip.in")); err == nil {
		t.Fatal("the command ran")
	}
	if _, err := copyWith(context.Background(), strings.Repeat("a", MaxText), s); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
}
