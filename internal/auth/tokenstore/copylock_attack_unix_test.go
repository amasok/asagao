//go:build unix

package tokenstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/testsupport/poll"
)

// dirStore is a Store kept in a file, so several processes share it. Save logs every call,
// to catch a second create, and calls saving (if set) before it writes; Load calls loaded
// (if set) when it has read a login.
type dirStore struct {
	dir, name      string
	loaded, saving func()
}

func (d *dirStore) Name() string            { return "dir" }
func (d *dirStore) CachesAccessToken() bool { return true }
func (d *dirStore) Load(context.Context) (*Credentials, error) {
	b, err := os.ReadFile(filepath.Join(d.dir, d.name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if d.loaded != nil {
		d.loaded()
	}
	var c Credentials
	return &c, json.Unmarshal(b, &c)
}
func (d *dirStore) Save(_ context.Context, c *Credentials) error {
	f, _ := os.OpenFile(filepath.Join(d.dir, d.name+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	f.WriteString(c.RefreshToken + "\n")
	f.Close()
	if d.saving != nil {
		d.saving()
	}
	b, _ := json.Marshal(c)
	return os.WriteFile(filepath.Join(d.dir, d.name), b, 0o600)
}
func (d *dirStore) Delete(context.Context) error { return os.Remove(filepath.Join(d.dir, d.name)) }

// askedContext calls asked when it is asked whether it is done: lockCopy does so when it
// finds the lock held, and nothing else here does.
type askedContext struct {
	context.Context
	asked func()
}

func (c askedContext) Done() <-chan struct{} {
	c.asked()
	return c.Context.Done()
}

// TestCopyLockHelperProcess is one of the processes of runHelpers. Each marks that it is in
// it (a file at-<id>): a copier once it has read the old login, before it takes the lock;
// the saver once it finds the lock held. Whoever saves (and so should hold the lock) goes
// on only when all are, so that all of them always want to write at the same time.
func TestCopyLockHelperProcess(t *testing.T) {
	dir := os.Getenv("ASAGAO_LOCK_HELPER")
	if dir == "" {
		t.Skip("helper")
	}
	n, err := strconv.Atoi(os.Getenv("ASAGAO_LOCK_PROCS"))
	if err != nil {
		t.Fatal(err)
	}
	mark := func() {
		if err := os.WriteFile(filepath.Join(dir, "at-"+os.Getenv("ASAGAO_LOCK_ID")), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &withLegacy{
		Store: &dirStore{dir: dir, name: "cur", saving: func() {
			mark()
			poll.Until(t, "all processes want to write", func() bool {
				at, _ := filepath.Glob(filepath.Join(dir, "at-*"))
				return len(at) == n
			})
		}},
		legacy:   &dirStore{dir: dir, name: "old", loaded: mark},
		lockPath: filepath.Join(dir, "cfg", ".login.lock"),
	}
	if os.Getenv("ASAGAO_LOCK_SECOND") != "" {
		poll.Until(t, "another process is saving", func() bool {
			_, err := os.Stat(filepath.Join(dir, "cur.log"))
			return err == nil
		})
	}
	if v := os.Getenv("ASAGAO_LOCK_SAVE"); v != "" {
		if err := s.Save(askedContext{context.Background(), mark}, &Credentials{RefreshToken: v}); err != nil {
			os.Exit(3)
		}
		return
	}
	c, err := s.Load(context.Background())
	if err != nil || (c.RefreshToken != "OLD" && c.RefreshToken != "NEW") {
		os.Exit(4)
	}
}

// runHelpers runs n processes that copy the old login of dir or, the first one when saveVal
// is set, save that. saverFirst says who begins to save before the others start.
func runHelpers(t *testing.T, dir string, saveVal string, saverFirst bool, n int) {
	t.Helper()
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(os.Args[0], "-test.run=^TestCopyLockHelperProcess$")
			cmd.Env = append(os.Environ(), "ASAGAO_LOCK_HELPER="+dir,
				"ASAGAO_LOCK_ID="+strconv.Itoa(i), "ASAGAO_LOCK_PROCS="+strconv.Itoa(n))
			saver := saveVal != "" && i == 0
			if saver {
				cmd.Env = append(cmd.Env, "ASAGAO_LOCK_SAVE="+saveVal)
			}
			if saveVal != "" && saver != saverFirst {
				cmd.Env = append(cmd.Env, "ASAGAO_LOCK_SECOND=1")
			}
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("proc %d: %v %s", i, err, b)
			}
		}()
	}
	wg.Wait()
}

// Real processes copying a legacy login at once: exactly one create.
func TestAttackCopyOnceAcrossProcesses(t *testing.T) {
	for run := range 3 {
		dir := t.TempDir()
		(&dirStore{dir: dir, name: "old"}).Save(context.Background(), &Credentials{RefreshToken: "OLD"})
		os.Remove(filepath.Join(dir, "old.log"))
		runHelpers(t, dir, "", false, 6)
		b, _ := os.ReadFile(filepath.Join(dir, "cur.log"))
		if n := len(strings.Fields(string(b))); n != 1 {
			t.Fatalf("run %d: %d creates: %q", run, n, b)
		}
	}
}

// A login saved while another process copies the old one is not overwritten by the copy.
func TestAttackCopyDoesNotOverwriteConcurrentSave(t *testing.T) {
	for run := range 4 {
		dir := t.TempDir()
		(&dirStore{dir: dir, name: "old"}).Save(context.Background(), &Credentials{RefreshToken: "OLD"})
		// the saver runs before the copy (copy sees it, does not copy), then after (overwrites with NEW)
		runHelpers(t, dir, "NEW", run%2 == 0, 3)
		c, err := (&dirStore{dir: dir, name: "cur"}).Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if c.RefreshToken != "NEW" {
			t.Fatalf("run %d: current login is %q, the new login was lost", run, c.RefreshToken)
		}
	}
}

func legacyWith(t *testing.T, lock string) (*withLegacy, *memStore, *memStore) {
	cur, old := &memStore{}, &memStore{c: &Credentials{RefreshToken: "OLD"}}
	return &withLegacy{Store: cur, legacy: old, lockPath: lock}, cur, old
}

// The lock file cannot be made (the config folder is a file, or read-only): the old login
// is still used, nothing is copied, and Save still saves.
func TestAttackLockUnavailable(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	os.WriteFile(file, nil, 0o600)
	ro := filepath.Join(dir, "ro")
	os.Mkdir(ro, 0o500)
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	for name, lock := range map[string]string{"parent is a file": filepath.Join(file, ".login.lock"), "read-only folder": filepath.Join(ro, "sub", ".login.lock")} {
		t.Run(name, func(t *testing.T) {
			if os.Geteuid() == 0 && name == "read-only folder" {
				t.Skip("root")
			}
			s, cur, _ := legacyWith(t, lock)
			c, err := s.Load(ctx)
			if err != nil || (c.RefreshToken != "OLD" && c.RefreshToken != "NEW") {
				t.Fatalf("Load = %+v %v", c, err)
			}
			if cur.saves != 0 {
				t.Errorf("copied without the lock: %d saves", cur.saves)
			}
			if err := s.Save(ctx, &Credentials{RefreshToken: "NEW"}); err != nil || cur.c.RefreshToken != "NEW" {
				t.Fatalf("Save: %v %+v", err, cur.c)
			}
		})
	}
}

// ctx cancelled while another holder has the lock: Load returns quickly with the old
// login, Save still saves.
func TestAttackCtxCancelledWhileWaiting(t *testing.T) {
	lock := filepath.Join(t.TempDir(), ".login.lock")
	hold, err := lockCopy(context.Background(), lock)
	if err != nil {
		t.Fatal(err)
	}
	defer hold()
	s, cur, _ := legacyWith(t, lock)
	synctest.Test(t, func(t *testing.T) {
		const until = 200 * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), until)
		defer cancel()
		start := time.Now()
		c, err := s.Load(ctx)
		if err != nil || c.RefreshToken != "OLD" || cur.saves != 0 {
			t.Fatalf("Load = %+v %v saves=%d", c, err, cur.saves)
		}
		if d := time.Since(start); d != until {
			t.Errorf("waited %v, want until ctx ended (%v)", d, until)
		}
		if err := s.Save(ctx, &Credentials{RefreshToken: "NEW"}); err != nil || cur.c.RefreshToken != "NEW" {
			t.Fatalf("Save: %v", err)
		}
	})
}

// The lock is released after Load and Save (a second call does not wait 30s).
func TestAttackLockReleased(t *testing.T) {
	ctx := context.Background()
	s, _, _ := legacyWith(t, filepath.Join(t.TempDir(), ".login.lock"))
	start := time.Now()
	s.Load(ctx)
	s.Save(ctx, &Credentials{RefreshToken: "x"})
	s.Load(ctx)
	un, err := lockCopy(ctx, s.lockPath)
	if err != nil {
		t.Fatal(err)
	}
	un()
	if time.Since(start) >= copyLockWait {
		t.Errorf("slow: %v", time.Since(start))
	}
}
