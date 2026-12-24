package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/testsupport/poll"
)

const bkName = "desk-deleted.jsonl"

func TestDeskBackupAttackDefaultLimits(t *testing.T) {
	if desk.ActivityKept != 500 || deskBackupMaxLines != 500 || deskBackupMaxBytes != 8<<20 {
		t.Errorf("limits %d lines %d bytes", deskBackupMaxLines, deskBackupMaxBytes)
	}
}

// Exactly the most lines: no turn over; the next line turns it over.
func TestDeskBackupAttackExactLines(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 4, 1<<20)
	for i := range 4 {
		_, err := s.DeskAppendBackup(dir, bkName, fmt.Appendf(nil, `{"n":%d}`, i))
		must(t, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, DeskBackupOlder(bkName))); !os.IsNotExist(err) {
		t.Fatalf("turned over at exactly the most lines: %v", err)
	}
	_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":4}`))
	must(t, err)
	if got := backupLines(t, filepath.Join(dir, DeskBackupOlder(bkName))); len(got) != 4 {
		t.Errorf("older has %v", got)
	}
	if got := backupLines(t, filepath.Join(dir, bkName)); !slices.Equal(got, []string{`{"n":4}`}) {
		t.Errorf("file has %v", got)
	}
	if got := readBackup(t, s, dir, bkName); len(got) != 5 || got[0] != `{"n":0}` || got[4] != `{"n":4}` {
		t.Errorf("read %v", got)
	}
}

// Exactly the most bytes (counting the newline) fits; one more byte turns it over.
func TestDeskBackupAttackExactBytes(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 1000, 20)
	nine := []byte(`{"n":123}`) // 9 bytes + newline
	for range 2 {
		_, err := s.DeskAppendBackup(dir, bkName, nine)
		must(t, err)
	}
	if fi, err := os.Stat(filepath.Join(dir, bkName)); err != nil || fi.Size() != 20 {
		t.Fatalf("size %v %v", fi, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, DeskBackupOlder(bkName))); !os.IsNotExist(err) {
		t.Fatalf("turned over at exactly the most bytes")
	}
	_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`))
	must(t, err)
	if got := backupLines(t, filepath.Join(dir, DeskBackupOlder(bkName))); len(got) != 2 {
		t.Errorf("older %v", got)
	}
	// 15 bytes in the file and a line that takes it to 23: over 20, so it turns over.
	dir2 := filepath.Join(t.TempDir(), "backups")
	_, err = s.DeskAppendBackup(dir2, bkName, []byte(`{"n":12345678}`))
	must(t, err)
	_, err = s.DeskAppendBackup(dir2, bkName, []byte(`{"a":1}`))
	must(t, err)
	if got := backupLines(t, filepath.Join(dir2, DeskBackupOlder(bkName))); len(got) != 1 {
		t.Errorf("older %v", got)
	}
}

// One line past the limit by itself is written whole (never cut, never refused); the
// next line turns it over and it stays readable from the older file.
func TestDeskBackupAttackOversizedLine(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 1000, 50)
	big := []byte(`{"x":"` + strings.Repeat("あ", 100) + `"}`)
	_, err := s.DeskAppendBackup(dir, bkName, big)
	must(t, err)
	if got := readBackup(t, s, dir, bkName); len(got) != 1 || got[0] != string(big) {
		t.Fatalf("read %d lines", len(got))
	}
	// Into a file with something in it: it turns over first, the big line begins the new one.
	_, err = s.DeskAppendBackup(dir, bkName, []byte(`{"s":1}`))
	must(t, err)
	_, err = s.DeskAppendBackup(dir, bkName, big)
	must(t, err)
	got := readBackup(t, s, dir, bkName)
	if len(got) != 2 || got[0] != `{"s":1}` || got[1] != string(big) {
		t.Errorf("read %d lines: %v", len(got), got)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(got[1]), &v); err != nil {
		t.Error(err)
	}
}

// A turn over keeps the modes: the dir 0700, the files and the lock 0600.
func TestDeskBackupAttackModes(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 1, 1<<20)
	for range 3 {
		_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`))
		must(t, err)
	}
	for n, want := range map[string]os.FileMode{"": 0o700, bkName: 0o600, DeskBackupOlder(bkName): 0o600, deskBackupLock: 0o600} {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%q mode %v", n, fi.Mode().Perm())
		}
	}
}

func TestDeskBackupAttackBadNames(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	for _, n := range []string{"", ".hidden", "../x", "a/b", deskBackupLock} {
		if _, err := s.DeskAppendBackup(dir, n, []byte(`{}`)); err == nil {
			t.Errorf("append to %q", n)
		}
		if _, err := s.DeskReadBackup(dir, n); err == nil {
			t.Errorf("read %q", n)
		}
	}
	for _, l := range []string{"", "a\nb", "a\rb"} {
		if _, err := s.DeskAppendBackup(dir, bkName, []byte(l)); err == nil {
			t.Errorf("line %q", l)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Errorf("a refused write made the dir")
	}
}

// Another holder of the lock keeps a writer (and a reader) waiting.
func TestDeskBackupAttackLockBlocks(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":0}`))
	must(t, err)
	unlock, err := lockDeskBackup(dir)
	must(t, err)
	done := make(chan string, 2)
	go func() {
		_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`))
		done <- fmt.Sprint("append ", err)
	}()
	go func() { _, err := s.DeskReadBackup(dir, bkName); done <- fmt.Sprint("read ", err) }()
	poll.Until(t, "the writer and the reader wait for the lock", func() bool {
		select {
		case r := <-done:
			t.Fatalf("%s went on while the lock was held", r)
		default:
		}
		return goroutinesIn("lockFile") == 2
	})
	if b, err := os.ReadFile(filepath.Join(dir, bkName)); err != nil || string(b) != `{"n":0}`+"\n" {
		t.Errorf("written while the lock was held: %q, %v", b, err)
	}
	unlock()
	for range 2 {
		select {
		case r := <-done:
			if !strings.HasSuffix(r, "<nil>") {
				t.Error(r)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting after the unlock")
		}
	}
}

// Many writers and readers at once, over several turns over: every line is whole, none is
// twice, each writer's lines stay in order, and the newest lines are all there.
func TestDeskBackupAttackConcurrentWritersAndReaders(t *testing.T) {
	const writers, per, limit = 4, 60, 9
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, limit, 1<<20)
	var stores []*Store
	for range writers {
		stores = append(stores, openDeskStore(t))
	}
	check := func(lines []string) {
		seen := map[string]bool{}
		last := map[int]int{}
		for _, l := range lines {
			var v struct{ W, I int }
			if err := json.Unmarshal([]byte(l), &v); err != nil {
				t.Errorf("broken line %q", l)
				return
			}
			if seen[l] {
				t.Errorf("line twice %s", l)
			}
			seen[l] = true
			if p, ok := last[v.W]; ok && v.I <= p {
				t.Errorf("writer %d out of order: %d after %d", v.W, v.I, p)
			}
			last[v.W] = v.I
		}
	}
	stop := make(chan struct{})
	var rw, ww sync.WaitGroup
	for range 2 {
		rw.Add(1)
		go func() {
			defer rw.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				ls, err := stores[0].DeskReadBackup(dir, bkName)
				if err != nil {
					t.Error(err)
					return
				}
				var ss []string
				for _, l := range ls {
					ss = append(ss, string(l))
				}
				check(ss)
				if len(ss) > 2*limit {
					t.Errorf("a read saw %d lines, more than two files' worth", len(ss))
				}
			}
		}()
	}
	for w, s := range stores {
		ww.Add(1)
		go func() {
			defer ww.Done()
			for i := range per {
				if _, err := s.DeskAppendBackup(dir, bkName, fmt.Appendf(nil, `{"W":%d,"I":%d}`, w, i)); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	ww.Wait()
	close(stop)
	rw.Wait()
	got := readBackup(t, stores[0], dir, bkName)
	check(got)
	total := writers * per
	// 240 lines in files of 9: the newest file has 240 mod 9 = 6 lines, the older 9.
	if want := total%limit + limit; len(got) != want {
		t.Errorf("%d lines kept, want %d", len(got), want)
	}
}

// A backup dir that cannot be written to: nothing is appended and the error comes back (so
// the caller deletes nothing); the lines already kept can still be read.
func TestDeskBackupAttackReadOnlyDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 2, 1<<20)
	for i := range 2 {
		_, err := s.DeskAppendBackup(dir, bkName, fmt.Appendf(nil, `{"n":%d}`, i))
		must(t, err)
	}
	must(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	// The file is full: the turn over cannot be done, and nothing is lost.
	if _, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":2}`)); err == nil {
		t.Error("appended into a dir that cannot be written")
	}
	if got := backupLines(t, filepath.Join(dir, bkName)); len(got) != 2 {
		t.Errorf("file %v", got)
	}
	if _, err := os.Lstat(filepath.Join(dir, DeskBackupOlder(bkName))); !os.IsNotExist(err) {
		t.Error("an older file appeared")
	}
	if got := readBackup(t, s, dir, bkName); len(got) != 2 {
		t.Errorf("read %v", got)
	}
}

// A file that cannot be opened for writing (mode 0400): the append fails and what was
// kept is still there.
func TestDeskBackupAttackUnwritableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":0}`))
	must(t, err)
	must(t, os.Chmod(filepath.Join(dir, bkName), 0o400))
	if _, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`)); err == nil {
		t.Error("appended into a read-only file")
	}
	if got := readBackup(t, s, dir, bkName); len(got) != 1 {
		t.Errorf("read %v", got)
	}
}

// The file, or the older file, is a directory: appending fails (and nothing is lost), it
// does not write through or delete anything.
func TestDeskBackupAttackDirectoriesInTheWay(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	must(t, os.MkdirAll(filepath.Join(dir, bkName), 0o700))
	if _, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`)); err == nil {
		t.Error("appended to a directory")
	}
	if _, err := s.DeskReadBackup(dir, bkName); err == nil {
		t.Error("read a directory")
	}

	dir2 := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 1, 1<<20)
	_, err := s.DeskAppendBackup(dir2, bkName, []byte(`{"n":0}`))
	must(t, err)
	must(t, os.MkdirAll(filepath.Join(dir2, DeskBackupOlder(bkName)), 0o700))
	if _, err := s.DeskAppendBackup(dir2, bkName, []byte(`{"n":1}`)); err == nil {
		t.Error("turned over onto a directory")
	}
	if got := backupLines(t, filepath.Join(dir2, bkName)); !slices.Equal(got, []string{`{"n":0}`}) {
		t.Errorf("the file after a failed turn over: %v", got)
	}
}

// A symlink as the older file is replaced by the turn over, never written through.
func TestDeskBackupAttackLinkedOlderIsReplacedNotWritten(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	must(t, os.MkdirAll(dir, 0o700))
	victim := filepath.Join(t.TempDir(), "victim")
	must(t, os.WriteFile(victim, []byte("keep\n"), 0o600))
	must(t, os.Symlink(victim, filepath.Join(dir, DeskBackupOlder(bkName))))
	limitDeskBackup(t, 1, 1<<20)
	_, err := s.DeskAppendBackup(dir, bkName, []byte(`{"n":0}`))
	must(t, err)
	_, err = s.DeskAppendBackup(dir, bkName, []byte(`{"n":1}`))
	must(t, err)
	if b, _ := os.ReadFile(victim); string(b) != "keep\n" {
		t.Errorf("the link's target is now %q", b)
	}
	if got := readBackup(t, s, dir, bkName); !slices.Equal(got, []string{`{"n":0}`, `{"n":1}`}) {
		t.Errorf("read %v", got)
	}
}

// The two kinds of file turn over on their own: one full file does not turn the other.
func TestDeskBackupAttackFilesTurnSeparately(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 2, 1<<20)
	for i := range 3 {
		_, err := s.DeskAppendBackup(dir, bkName, fmt.Appendf(nil, `{"d":%d}`, i))
		must(t, err)
	}
	_, err := s.DeskAppendBackup(dir, "desk-overwritten.jsonl", []byte(`{"o":0}`))
	must(t, err)
	if got := readBackup(t, s, dir, "desk-overwritten.jsonl"); !slices.Equal(got, []string{`{"o":0}`}) {
		t.Errorf("overwritten %v", got)
	}
	if got := readBackup(t, s, dir, bkName); len(got) != 3 {
		t.Errorf("deleted %v", got)
	}
}
