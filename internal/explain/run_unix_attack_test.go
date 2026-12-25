//go:build unix

package explain

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Many Start at the same moment: exactly MaxRunning of them run, the others are ErrBusy,
// and the places are free again when those have ended.
func TestAttackConcurrentStarts(t *testing.T) {
	const n = 32
	dir := t.TempDir()
	for i := range n {
		fifo(t, dir, fmt.Sprintf("gate-%d", i))
	}
	r := New([]string{script(t, `read x < `+dir+`/gate-$1`), "{gid}"})

	for round := range 2 {
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			started = map[int]*Run{}
			busy    int
		)
		begin := make(chan struct{})
		for i := range n {
			wg.Go(func() {
				<-begin
				run, err := r.Start(strconv.Itoa(i))
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					started[i] = run
				case errors.Is(err, ErrBusy):
					busy++
				default:
					t.Errorf("Start(%d): %v", i, err)
				}
			})
		}
		close(begin)
		wg.Wait()
		if len(started) != MaxRunning || busy != n-MaxRunning {
			t.Errorf("round %d: %d started, %d busy", round, len(started), busy)
		}
		for i, run := range started {
			letGo(t, filepath.Join(dir, fmt.Sprintf("gate-%d", i)))
			if err := (<-run.Done).Err; err != nil {
				t.Errorf("command %d: %v", i, err)
			}
		}
	}
}

// A command that is found but cannot be started, or has no temporary folder for its
// standard error, gives its place back.
func TestAttackFailedStartKeepsNoPlace(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad-interpreter")
	if err := os.WriteFile(bad, []byte("#!/nonexistent/interpreter\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := New([]string{bad, "{gid}"})
	for range MaxRunning + 2 {
		_, err := r.Start("1")
		if err == nil || errors.Is(err, ErrBusy) || !strings.HasPrefix(i18n.Message(i18n.En, err), "bad-interpreter ") {
			t.Fatalf("bad interpreter: %v", err)
		}
	}

	ok := New([]string{script(t, "exit 0"), "{gid}"})
	tmp := os.Getenv("TMPDIR")
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "gone"))
	for range MaxRunning + 2 {
		if _, err := ok.Start("1"); err == nil || errors.Is(err, ErrBusy) {
			t.Fatalf("no temporary folder: %v", err)
		}
	}
	t.Setenv("TMPDIR", tmp)
	run, err := ok.Start("1")
	if err != nil {
		t.Fatalf("after the failures: %v", err)
	}
	if err := (<-run.Done).Err; err != nil {
		t.Error(err)
	}
}

// The command leads a session of its own, not only a process group: a group alone would
// keep asagao's controlling terminal, and /dev/tty with it.
func TestAttackCommandLeadsItsSession(t *testing.T) {
	dir := t.TempDir()
	gate := fifo(t, dir, "gate")
	pidFile := filepath.Join(dir, "pid")
	run, err := New([]string{script(t, `echo $$ > `+pidFile+`; read x < `+gate), "{gid}"}).Start("1")
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	poll.Until(t, "the command told its pid", func() bool {
		b, err := os.ReadFile(pidFile)
		if err != nil || !strings.HasSuffix(string(b), "\n") {
			return false
		}
		pid, err = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil
	})
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Errorf("session of the command %d = %d (%v), want its own", pid, sid, err)
	}
	letGo(t, gate)
	<-run.Done
}

// Only the first 4 KiB of the standard error are looked at: a line that begins after
// them is not read, one that begins just before is.
func TestAttackStderrReadLimit(t *testing.T) {
	blank := func(n int) string {
		return `head -c ` + strconv.Itoa(n) + ` /dev/zero | tr '\0' ' ' >&2; printf 'Z-line\n' >&2; exit 1`
	}
	err := run(t, []string{script(t, blank(4096)), "{gid}"}, "1")
	if got := i18n.Message(i18n.En, err); got != "my-explain ended with 1" {
		t.Errorf("after 4 KiB: %q", got)
	}
	err = run(t, []string{script(t, blank(4095)), "{gid}"}, "1")
	if err == nil || err.Error() != "Z" {
		t.Errorf("the last byte of 4 KiB: %.100v", err)
	}
}

// A bare name is not run from a relative entry of PATH (".", or an empty one).
func TestAttackRelativePathEntry(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	cmd := script(t, "echo ran > "+out)
	t.Chdir(filepath.Dir(cmd))
	for _, path := range []string{".", "", "." + string(os.PathListSeparator) + "/nonexistent"} {
		t.Setenv("PATH", path)
		if run, err := New([]string{"my-explain", "{gid}"}).Start("1"); err == nil {
			<-run.Done
			t.Errorf("PATH=%q: run from the current folder", path)
		}
	}
}

// The environment handed to exec is never nil, which would mean asagao's whole one.
func TestAttackEnvNeverNil(t *testing.T) {
	for _, in := range [][]string{nil, {}, {"ASANA_TOKEN=x", "GH_TOKEN=y"}} {
		if got := env(in); got == nil || len(got) != 0 {
			t.Errorf("env(%q) = %#v", in, got)
		}
	}
}
