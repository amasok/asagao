package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// limitDeskBackup sets the turn-over limits for the test.
func limitDeskBackup(t *testing.T, lines int, bytes int64) {
	t.Helper()
	oldL, oldB := deskBackupMaxLines, deskBackupMaxBytes
	deskBackupMaxLines, deskBackupMaxBytes = lines, bytes
	t.Cleanup(func() { deskBackupMaxLines, deskBackupMaxBytes = oldL, oldB })
}

func backupLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	must(t, err)
	return strings.Fields(string(data))
}

func readBackup(t *testing.T, s *Store, dir, name string) []string {
	t.Helper()
	ls, err := s.DeskReadBackup(dir, name)
	must(t, err)
	var out []string
	for _, l := range ls {
		out = append(out, string(l))
	}
	return out
}

// Issue #119: a backup file does not grow without end. When it has the most lines, it
// becomes the older file and a new one is begun; the older one before is let go.
func TestDeskBackupTurnsOverByLines(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 3, 1<<20)
	for i := range 8 {
		p, err := s.DeskAppendBackup(dir, "desk-deleted.jsonl", fmt.Appendf(nil, `{"n":%d}`, i))
		must(t, err)
		if p != filepath.Join(dir, "desk-deleted.jsonl") {
			t.Fatalf("kept in %s", p)
		}
	}
	// 0 1 2 | 3 4 5 | 6 7: the first file let go, 3 4 5 the older one.
	if got := backupLines(t, filepath.Join(dir, "desk-deleted.jsonl")); !slices.Equal(got, []string{`{"n":6}`, `{"n":7}`}) {
		t.Errorf("the file: %v", got)
	}
	older := filepath.Join(dir, "desk-deleted.1.jsonl")
	if got := backupLines(t, older); !slices.Equal(got, []string{`{"n":3}`, `{"n":4}`, `{"n":5}`}) {
		t.Errorf("the older file: %v", got)
	}
	if fi, err := os.Stat(older); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the older file: %v %v", fi, err)
	}
	// Read: both, oldest first.
	want := []string{`{"n":3}`, `{"n":4}`, `{"n":5}`, `{"n":6}`, `{"n":7}`}
	if got := readBackup(t, s, dir, "desk-deleted.jsonl"); !slices.Equal(got, want) {
		t.Errorf("read %v; want %v", got, want)
	}
	// Only the two files (and the lock) are there.
	ents, err := os.ReadDir(dir)
	must(t, err)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{deskBackupLock, "desk-deleted.1.jsonl", "desk-deleted.jsonl"}) {
		t.Errorf("the backup dir has %v", names)
	}
	// The other file is turned over on its own.
	_, err = s.DeskAppendBackup(dir, "desk-overwritten.jsonl", []byte(`{"o":1}`))
	must(t, err)
	if got := readBackup(t, s, dir, "desk-overwritten.jsonl"); !slices.Equal(got, []string{`{"o":1}`}) {
		t.Errorf("the other file: %v", got)
	}
}

// The newest desk.ActivityKept lines are kept by default, as many as 手元の動き lists.
func TestDeskBackupKeepsAsManyAsTheActivity(t *testing.T) {
	if deskBackupMaxLines != desk.ActivityKept {
		t.Fatalf("a backup file turns over at %d lines; 手元の動き keeps %d", deskBackupMaxLines, desk.ActivityKept)
	}
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	// The file as it was before (no limit): many lines; the next append turns it over.
	var b strings.Builder
	for i := range desk.ActivityKept + 100 {
		fmt.Fprintf(&b, "{\"n\":%d}\n", i)
	}
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "desk-deleted.jsonl"), []byte(b.String()), 0o600))
	_, err := s.DeskAppendBackup(dir, "desk-deleted.jsonl", []byte(`{"n":"new"}`))
	must(t, err)
	if got := backupLines(t, filepath.Join(dir, "desk-deleted.jsonl")); len(got) != 1 {
		t.Errorf("the file after the turn over has %d lines", len(got))
	}
	// What was there is still read (the older file), the new line last.
	got := readBackup(t, s, dir, "desk-deleted.jsonl")
	if len(got) != desk.ActivityKept+101 || got[0] != `{"n":0}` || got[len(got)-1] != `{"n":"new"}` {
		t.Errorf("read %d lines (%s … %s)", len(got), got[0], got[len(got)-1])
	}
	// A file one line short of the most is not turned over.
	must(t, os.Remove(filepath.Join(dir, "desk-deleted.1.jsonl")))
	b.Reset()
	for i := range desk.ActivityKept - 1 {
		fmt.Fprintf(&b, "{\"n\":%d}\n", i)
	}
	must(t, os.WriteFile(filepath.Join(dir, "desk-deleted.jsonl"), []byte(b.String()), 0o600))
	_, err = s.DeskAppendBackup(dir, "desk-deleted.jsonl", []byte(`{"n":"last"}`))
	must(t, err)
	if got := backupLines(t, filepath.Join(dir, "desk-deleted.jsonl")); len(got) != desk.ActivityKept {
		t.Errorf("the file has %d lines; want %d", len(got), desk.ActivityKept)
	}
	if _, err := os.Stat(filepath.Join(dir, "desk-deleted.1.jsonl")); !os.IsNotExist(err) {
		t.Errorf("turned over one line early: %v", err)
	}
}

// A file that a line would take past the most bytes is turned over too; a line larger
// than that alone is still kept (a delete is not refused for its size).
func TestDeskBackupTurnsOverByBytes(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 1000, 100)
	line := func(c string, n int) []byte { return []byte(`"` + strings.Repeat(c, n-2) + `"`) }
	for _, l := range [][]byte{line("a", 40), line("b", 40), line("c", 40), line("d", 300), line("e", 10)} {
		_, err := s.DeskAppendBackup(dir, "desk-overwritten.jsonl", l)
		must(t, err)
	}
	// a b | c | d | e: each of c, d, e did not fit after the one before.
	if got := readBackup(t, s, dir, "desk-overwritten.jsonl"); !slices.Equal(got, []string{string(line("d", 300)), string(line("e", 10))}) {
		t.Errorf("read %v", got)
	}
	var total int64
	for _, n := range []string{"desk-overwritten.jsonl", "desk-overwritten.1.jsonl"} {
		fi, err := os.Stat(filepath.Join(dir, n))
		must(t, err)
		total += fi.Size()
	}
	if total > 2*301 {
		t.Errorf("the files take %d bytes", total)
	}
}

// What is kept is not written, nor read, through a symbolic link.
func TestDeskBackupNotThroughALink(t *testing.T) {
	s := openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	must(t, os.MkdirAll(dir, 0o700))
	other := filepath.Join(t.TempDir(), "other")
	must(t, os.WriteFile(other, []byte("{\"x\":1}\n"), 0o600))
	link := filepath.Join(dir, "desk-deleted.jsonl")
	must(t, os.Symlink(other, link))
	if _, err := s.DeskAppendBackup(dir, "desk-deleted.jsonl", []byte(`{"n":1}`)); err == nil {
		t.Errorf("appended through the link")
	}
	if _, err := s.DeskReadBackup(dir, "desk-deleted.jsonl"); err == nil {
		t.Errorf("read through the link")
	}
	must(t, os.Remove(link))
	// A link as the older file is not read; a turn over replaces the link itself.
	olderLink := filepath.Join(dir, "desk-deleted.1.jsonl")
	must(t, os.Symlink(other, olderLink))
	if _, err := s.DeskReadBackup(dir, "desk-deleted.jsonl"); err == nil {
		t.Errorf("read through the older link")
	}
	limitDeskBackup(t, 1, 1<<20)
	for range 2 {
		_, err := s.DeskAppendBackup(dir, "desk-deleted.jsonl", []byte(`{"n":1}`))
		must(t, err)
	}
	if fi, err := os.Lstat(olderLink); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the older file: %v %v", fi, err)
	}
	if got := backupLines(t, other); !slices.Equal(got, []string{`{"x":1}`}) {
		t.Errorf("the linked file: %v", got)
	}
	// Reading where nothing was kept makes no dir.
	none := filepath.Join(t.TempDir(), "none")
	if got := readBackup(t, s, none, "desk-deleted.jsonl"); len(got) != 0 {
		t.Errorf("read %v", got)
	}
	if _, err := os.Stat(none); !os.IsNotExist(err) {
		t.Errorf("the dir was made: %v", err)
	}
}

// Writers at once (two stores on one file, as the TUI and the MCP server) lose no line that
// the limits keep: the turn over is done under the lock.
func TestDeskBackupTurnOverAtOnce(t *testing.T) {
	a, b := openDeskStore(t), openDeskStore(t)
	dir := filepath.Join(t.TempDir(), "backups")
	limitDeskBackup(t, 10, 1<<20)
	var wg sync.WaitGroup
	for w, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				if _, err := s.DeskAppendBackup(dir, "desk-deleted.jsonl", fmt.Appendf(nil, `{"w":%d,"i":%d}`, w, i)); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	// 50 lines in all at 10 a file: the last 10 in the older one, none in the new one.
	older := backupLines(t, filepath.Join(dir, "desk-deleted.1.jsonl"))
	cur := backupLines(t, filepath.Join(dir, "desk-deleted.jsonl"))
	if len(older) != 10 || len(cur) != 10 {
		t.Errorf("the files have %d and %d lines; want 10 and 10", len(older), len(cur))
	}
}
