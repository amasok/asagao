//go:build unix

package privfile

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

const victimText = "export SECRET=keep\n"

// victim is a file the line must never get into (a shell's settings).
func victim(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "victim")
	if err := os.WriteFile(p, []byte(victimText), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func victimKept(t *testing.T, p string) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil || string(b) != victimText {
		t.Errorf("the victim changed: %q, %v", b, err)
	}
}

func TestAppendLineWrites(t *testing.T) {
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	for _, l := range []string{`{"a":1}`, `{"b":2}`} {
		if err := AppendLine(p, []byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(p)
	if string(b) != "{\"a\":1}\n{\"b\":2}\n" {
		t.Errorf("%q", b)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if err := CheckAppend(p); err != nil {
		t.Error(err)
	}
	if err := CheckAppend(filepath.Join(filepath.Dir(p), "new")); err != nil {
		t.Errorf("a file not there yet: %v", err)
	}
}

func TestAppendLineRefusesNewline(t *testing.T) {
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	for _, l := range []string{"a\nb", "a\rb"} {
		if err := AppendLine(p, []byte(l)); err == nil {
			t.Errorf("%q written", l)
		}
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("the file is made")
	}
}

func TestAppendLineRefuses(t *testing.T) {
	cases := map[string]func(t *testing.T, dir, victim string) string{
		"symlink": func(t *testing.T, dir, victim string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.Symlink(victim, p))
			return p
		},
		"dangling symlink": func(t *testing.T, dir, _ string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.Symlink(filepath.Join(dir, "made"), p))
			return p
		},
		"hard link": func(t *testing.T, dir, victim string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.Link(victim, p))
			return p
		},
		"0644": func(t *testing.T, dir, _ string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.WriteFile(p, nil, 0o644))
			must(t, os.Chmod(p, 0o644))
			return p
		},
		"0620": func(t *testing.T, dir, _ string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.WriteFile(p, nil, 0o600))
			must(t, os.Chmod(p, 0o620))
			return p
		},
		"folder": func(t *testing.T, dir, _ string) string {
			p := filepath.Join(dir, "audit.jsonl")
			must(t, os.Mkdir(p, 0o700))
			return p
		},
		"no folder": func(t *testing.T, dir, _ string) string {
			return filepath.Join(dir, "missing", "audit.jsonl")
		},
		"FIFO": func(t *testing.T, dir, _ string) string {
			p := filepath.Join(dir, "audit.jsonl")
			if err := syscall.Mkfifo(p, 0o600); err != nil {
				t.Skip(err)
			}
			return p
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			v := victim(t, dir)
			p := mk(t, dir, v)
			before, _ := os.Lstat(p)
			done := make(chan error, 1)
			go func() { done <- AppendLine(p, []byte(`{"x":1}`)) }()
			select {
			case err := <-done:
				if err == nil {
					t.Error("written")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("AppendLine hangs")
			}
			if err := CheckAppend(p); err == nil {
				t.Error("CheckAppend passes it")
			}
			victimKept(t, v)
			if _, err := os.Stat(filepath.Join(dir, "made")); err == nil {
				t.Error("a dangling link's target is made")
			}
			if before != nil {
				after, _ := os.Lstat(p)
				if after == nil || after.Mode() != before.Mode() {
					t.Errorf("the name changed: %v -> %v", before.Mode(), after)
				}
			}
		})
	}
}

func TestAppendLineFIFOWithReader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	r, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Skip(err)
	}
	defer r.Close()
	if err := AppendLine(p, []byte("x")); err == nil {
		t.Error("written to a FIFO")
	}
}

func TestAppendLineOtherOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to give a file to another user")
	}
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	must(t, os.WriteFile(p, nil, 0o600))
	must(t, os.Chown(p, 65534, 65534))
	if err := AppendLine(p, []byte("x")); err == nil {
		t.Error("written to another user's file")
	}
}

// TestAppendLineSwapRace changes the name between a file and a symbolic link to the victim
// while lines are appended: no line gets into the victim.
func TestAppendLineSwapRace(t *testing.T) {
	dir := t.TempDir()
	v := victim(t, dir)
	p := filepath.Join(dir, "audit.jsonl")
	stop := make(chan struct{})
	var swaps atomic.Int64
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tmp := filepath.Join(dir, fmt.Sprintf("tmp%d", i))
			if i%2 == 0 {
				_ = os.Symlink(v, tmp)
			} else {
				_ = os.WriteFile(tmp, nil, 0o600)
			}
			_ = os.Rename(tmp, p)
			swaps.Add(1)
		}
	}()
	appends := 0
	for swaps.Load() < 300 || appends < 300 {
		_ = AppendLine(p, []byte(`{"x":1}`))
		appends++
	}
	close(stop)
	wg.Wait()
	victimKept(t, v)
}

func TestAppendLineGivesUpOnLock(t *testing.T) {
	if AppendLockWait != 2*time.Second {
		t.Errorf("AppendLockWait = %v, want 2s (design-file.md 6.1)", AppendLockWait)
	}
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	must(t, AppendLine(p, []byte("first")))
	holder, err := os.OpenFile(p, os.O_RDONLY, 0)
	must(t, err)
	defer holder.Close()
	must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_EX))

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if err := AppendLine(p, []byte("second")); err == nil {
			t.Error("written while another holds the lock")
		}
		if d := time.Since(start); d < AppendLockWait || d > AppendLockWait+2*appendLockPoll {
			t.Errorf("gave up after %v", d)
		}
	})
	must(t, syscall.Flock(int(holder.Fd()), syscall.LOCK_UN))
	must(t, AppendLine(p, []byte("third")))
	b, _ := os.ReadFile(p)
	if string(b) != "first\nthird\n" {
		t.Errorf("%q", b)
	}
}

const helperEnv = "ASAGAO_APPEND_HELPER"

// TestAppendLineHelperProcess appends 500 long lines of its own to the file helperEnv
// names (run by TestAppendLineTwoProcesses).
func TestAppendLineHelperProcess(t *testing.T) {
	spec := os.Getenv(helperEnv)
	if spec == "" {
		t.Skip("helper")
	}
	path, tag, _ := strings.Cut(spec, "|")
	for i := range 500 {
		line := fmt.Sprintf(`{"p":%q,"i":%d,"pad":%q}`, tag, i, strings.Repeat(tag, 8000))
		if err := AppendLine(path, []byte(line)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAppendLineTwoProcesses(t *testing.T) {
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	var cmds []*exec.Cmd
	for _, tag := range []string{"a", "b"} {
		c := exec.Command(os.Args[0], "-test.run=^TestAppendLineHelperProcess$")
		c.Env = append(os.Environ(), helperEnv+"="+p+"|"+tag)
		var out bytes.Buffer
		c.Stdout, c.Stderr = &out, &out
		must(t, c.Start())
		cmds = append(cmds, c)
	}
	for _, c := range cmds {
		if err := c.Wait(); err != nil {
			t.Fatalf("%v: %s", err, c.Stdout)
		}
	}
	f, err := os.Open(p)
	must(t, err)
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	count := map[string]int{}
	for sc.Scan() {
		l := sc.Text()
		var tag string
		switch {
		case strings.HasPrefix(l, `{"p":"a"`) && strings.HasSuffix(l, strings.Repeat("a", 8000)+`"}`):
			tag = "a"
		case strings.HasPrefix(l, `{"p":"b"`) && strings.HasSuffix(l, strings.Repeat("b", 8000)+`"}`):
			tag = "b"
		default:
			t.Fatalf("a mixed line: %.80q…", l)
		}
		count[tag]++
	}
	if count["a"] != 500 || count["b"] != 500 {
		t.Errorf("lines %v", count)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
