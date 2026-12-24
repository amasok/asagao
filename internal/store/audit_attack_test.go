package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
)

// auditStoreAt is auditStore with the path of its record too (to read the raw bytes).
func auditStoreAt(t *testing.T) (*Store, string, func() []map[string]any) {
	t.Helper()
	s := newTestStore(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	s.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	return s, path, func() []map[string]any { return readAuditLines(t, path) }
}

func rawAudit(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func outboxCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM outbox").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// An upload's line has the file's name and size, never the local path (design-record.md 2.4).
func TestAuditAttackUploadHasNoLocalPath(t *testing.T) {
	s, path, lines := auditStoreAt(t)
	dir := filepath.Join(t.TempDir(), "secret-home-dir-xyz")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "見積もり.txt")
	if err := os.WriteFile(src, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := audit.WithCall(asTUI(context.Background()))
	cache := filepath.Join(t.TempDir(), "secret-cache-dir-qrs")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UploadAttachmentLocal(ctx, "t1", src, cache, testNow); err != nil {
		t.Fatal(err)
	}
	raw := rawAudit(t, path)
	if strings.Contains(raw, "secret-home-dir-xyz") || strings.Contains(raw, dir) || strings.Contains(raw, "secret-cache-dir-qrs") {
		t.Fatalf("the local path is in the line: %s", raw)
	}
	ls := lines()
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	if c := change(t, ls[0], "name"); c["after"] != "見積もり.txt" {
		t.Fatalf("name = %v", c)
	}
	if c := change(t, ls[0], "size"); c["after"] != float64(5) {
		t.Fatalf("size = %v", c)
	}
}

// An upload of a path that is a symlink to elsewhere, or a directory, never puts the path
// (or what it points to) in the line.
func TestAuditAttackUploadSymlinkAndMissingPath(t *testing.T) {
	s, path, _ := auditStoreAt(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "real-target-abc")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link-def")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	_, _ = s.UploadAttachmentLocal(asTUI(context.Background()), "t1", link, t.TempDir(), testNow)
	_, _ = s.UploadAttachmentLocal(asTUI(context.Background()), "t1", filepath.Join(dir, "nothing-here"), t.TempDir(), testNow)
	raw := rawAudit(t, path)
	if strings.Contains(raw, dir) {
		t.Fatalf("a path is in the record: %s", raw)
	}
}

// A queued entry that a write of the task's deletion drops (removeTaskTree) is recorded
// as discarded/superseded with a cancel line for each one.
func TestAuditAttackDeleteTaskDropsQueuedEntries(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := asTUI(context.Background())
	g, err := s.CreateTaskLocal(ctx, NewTask{Name: "新規", ProjectGID: "p1", WorkspaceGID: "w1"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.UpdateTaskLocal(ctx, g, map[string]any{"notes": "x"}, testNow))
	n := len(lines())
	if _, err := s.DeleteTaskLocal(ctx, g, testNow); err != nil {
		t.Fatal(err)
	}
	if outboxCount(t, s) != 0 {
		t.Fatal("entries left")
	}
	var discarded, cancels int
	for _, l := range lines()[n:] {
		if l["event"] == "result" && l["result"] == "discarded" {
			discarded++
			if r, _ := l["reason"].(map[string]any); r["code"] != "superseded" {
				t.Fatalf("reason = %v", l["reason"])
			}
		}
		if l["event"] == "queued" && l["cancels"] == true {
			cancels++
		}
	}
	if discarded < 1 || discarded != cancels {
		t.Fatalf("discarded %d cancels %d: %v", discarded, cancels, lines()[n:])
	}
}

// Every discarded line has the queued_at of its entry, so that the pair can be found.
func TestAuditAttackDiscardedLineIdentifiesTheEntry(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, testNow))
	ls := lines()
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		if l["op"] != ls[0]["op"] || l["queued_at"] != ls[0]["queued_at"] || l["queued_at"] == nil {
			t.Fatalf("entry not identified: %v vs %v", l, ls[0])
		}
		tg, _ := l["target"].(map[string]any)
		if tg["gid"] != "t1" {
			t.Fatalf("target = %v", l["target"])
		}
	}
}

// A transaction that drops an entry and then fails writes no line, and the entry stays.
func TestAuditAttackRollbackAfterDropWritesNothing(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	before := len(lines())
	var id int64
	if err := s.db.QueryRow("SELECT id FROM outbox LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := dropQueued(ctx, tx, id); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if n := len(lines()); n != before {
		t.Fatalf("lines after rollback: %d, before %d", n, before)
	}
	if outboxCount(t, s) != 1 {
		t.Fatal("the entry was dropped")
	}
}

// A requeue whose transaction fails after the requeue leaves no line and no stale state:
// the next requeue's lines are right.
func TestAuditAttackRequeueRollbackThenRequeue(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := asTUI(context.Background())
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{Before: "t2"}, testNow))
	n := len(lines())
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRow("SELECT id FROM outbox LIMIT 1").Scan(&id); err != nil {
			return err
		}
		op, err := getOpTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := requeue(ctx, tx, op, testNow); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil || len(lines()) != n {
		t.Fatalf("err %v, lines %d (was %d)", err, len(lines()), n)
	}
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{After: "t3"}, testNow))
	ls := lines()
	if len(ls) != n+2 {
		t.Fatalf("lines = %v", ls)
	}
	if ls[n+1]["prev_op"] != ls[0]["op"] {
		t.Fatalf("prev_op = %v want %v", ls[n+1]["prev_op"], ls[0]["op"])
	}
}

// The requeue's queued line compares the new entry with the old one: its changes are the
// position it has now, not the whole payload as created.
func TestAuditAttackRequeueChangesAreAgainstTheOldEntry(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := asTUI(context.Background())
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{Before: "t2"}, testNow))
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{After: "t3"}, testNow))
	ls := lines()
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	cs, _ := ls[2]["changes"].(map[string]any)
	raw, _ := json.Marshal(cs)
	t.Logf("requeue changes = %s", raw)
	if len(cs) == 0 {
		t.Fatalf("the requeue's queued line has no changes: %v", ls[2])
	}
	if strings.Contains(string(raw), "t2") && !strings.Contains(string(raw), "t3") {
		t.Fatalf("the new line lacks the new position: %s", raw)
	}
}

// Writes of other kinds each make one queued line with the target they name.
func TestAuditAttackOtherWritesAreRecorded(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	ctx := audit.WithCall(asTUI(context.Background()))
	me := UserRef{GID: "me", Name: "Me"}

	if _, err := s.AddTagLocal(ctx, "t2", "g1", "買い物", testNow); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveTagLocal(ctx, "t2", "g1", testNow); err != nil {
		t.Fatal(err)
	}
	// tag added then removed: the second drops the first
	ls := lines()
	if len(ls) != 3 {
		t.Fatalf("tag add+remove lines = %v", ls)
	}
	if ls[1]["cancels"] != true || ls[2]["result"] != "discarded" {
		t.Fatalf("tag lines = %v", ls)
	}
	if it, _ := ls[1]["item"].(map[string]any); it["gid"] != "g1" {
		t.Fatalf("cancel item = %v", ls[1]["item"])
	}

	cgid, err := s.AddCommentLocal(ctx, "t2", "こんにちは", me, testNow)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.EditCommentLocal(ctx, cgid, "やあ", "<body>やあ</body>", testNow))
	ls = lines()
	last := ls[len(ls)-1]
	if last["event"] != "queued" {
		t.Fatalf("comment edit last line = %v", last)
	}
	tg, _ := last["target"].(map[string]any)
	if tg["kind"] != "comment" || tg["gid"] != cgid {
		t.Fatalf("comment target = %v", last["target"])
	}

	tgid, err := s.AddTimeEntryLocal(ctx, "t2", 30, "2026-11-10", me, testNow)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.UpdateTimeEntryLocal(ctx, tgid, 45, "2026-11-10", testNow))
	ls = lines()
	last = ls[len(ls)-1]
	tg, _ = last["target"].(map[string]any)
	if tg["kind"] != "time_entry" || tg["gid"] != tgid {
		t.Fatalf("time target = %v (line %v)", last["target"], last)
	}
	if c := change(t, last, "duration_minutes"); c["after"] != float64(45) {
		t.Fatalf("minutes = %v", c)
	}
	must(t, s.DeleteTimeEntryLocal(ctx, tgid, testNow))
	// every line of the whole run is on one call and has a queued_at and an op
	for _, l := range lines() {
		if l["call"] != audit.CallID(ctx) {
			if l["event"] == "queued" {
				t.Fatalf("queued line without the call: %v", l)
			}
		}
		if l["op"] == nil || l["queued_at"] == nil {
			t.Fatalf("line without op/queued_at: %v", l)
		}
	}
}

// A huge value (a 3 MB note, with the longest name) makes a line within the cap, still one
// JSON line.
func TestAuditAttackHugeValuesStayWithinTheLine(t *testing.T) {
	s, path, _ := auditStoreAt(t)
	ctx := asTUI(context.Background())
	huge, name := strings.Repeat("あ", 1<<20), strings.Repeat("あ", 1024)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": huge, "name": name}, testNow))
	raw := rawAudit(t, path)
	if len(raw) > audit.MaxLine {
		t.Fatalf("line is %d bytes (max %d)", len(raw), audit.MaxLine)
	}
	if strings.Count(raw, "\n") != 1 {
		t.Fatalf("not one line: %d newlines", strings.Count(raw, "\n"))
	}
}

// Control characters in values and names (newline, ESC, NUL, U+2028, bidi override) never
// break the record into more lines or reach it raw.
func TestAuditAttackControlCharactersInValues(t *testing.T) {
	s, path, _ := auditStoreAt(t)
	ctx := asTUI(context.Background())
	evil := "a\nb\r\x1b[31mred\x00z ‮ok"
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": evil, "notes": evil}, testNow))
	raw := rawAudit(t, path)
	if strings.Count(raw, "\n") != 1 {
		t.Fatalf("injected line breaks: %q", raw)
	}
	for _, bad := range []string{"\x1b", "\x00", "\r", " ", "‮"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("raw %q in the record: %q", bad, raw)
		}
	}
}

// The record that cannot be written does not fail the write, and the line is not retried
// into a later write.
func TestAuditAttackUnwritableRecordDoesNotFailTheWrite(t *testing.T) {
	s := newTestStore(t)
	var told []error
	s.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: filepath.Join(t.TempDir(), "no", "such", "audit.log")}, nil
	}))
	ctx := audit.WithNotify(asTUI(context.Background()), func(err error) { told = append(told, err) })
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	if len(told) == 0 {
		t.Fatal("the failure was not told")
	}
	if outboxCount(t, s) != 1 {
		t.Fatal("the write was lost")
	}
}

// A store with a record, and a context that is neither Who nor Internal: the write fails
// (in tests) and leaves nothing in the outbox.
func TestAuditAttackNoWhoLeavesNoEntry(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	err := s.UpdateTaskLocal(context.Background(), "t1", map[string]any{"due_on": "2026-11-25"}, testNow)
	if !errors.Is(err, errNoWho) {
		t.Fatalf("err = %v", err)
	}
	if outboxCount(t, s) != 0 || len(lines()) != 0 {
		t.Fatal("something was left")
	}
	if _, err := s.AddTagLocal(context.Background(), "t2", "g1", "買い物", testNow); !errors.Is(err, errNoWho) {
		t.Fatalf("tag err = %v", err)
	}
}

// An Internal context drops entries too without a line (the push's own rewrites).
func TestAuditAttackInternalDropWritesNothing(t *testing.T) {
	s, _, lines := auditStoreAt(t)
	must(t, s.MoveTaskLocal(asTUI(context.Background()), "t1", "p1", "s2", testNow))
	n := len(lines())
	must(t, s.MoveTaskLocal(audit.Internal(context.Background()), "t1", "p1", "s1", testNow))
	if len(lines()) != n {
		t.Fatalf("lines = %v", lines())
	}
}

// Writers at the same time: every line is whole JSON on its own line, and there is one
// queued line for each entry.
func TestAuditAttackConcurrentWrites(t *testing.T) {
	s, path, lines := auditStoreAt(t)
	var wg sync.WaitGroup
	tasks := []string{"t1", "t2", "t3", "t4"}
	for i := 0; i < 8; i++ {
		for _, g := range tasks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx := audit.WithCall(asAgent(context.Background(), audit.Who{By: "mcp:x", Tool: "update_task"}))
				_ = s.UpdateTaskLocal(ctx, g, map[string]any{"notes": strings.Repeat("n", 3000+i)}, testNow)
			}()
		}
	}
	wg.Wait()
	raw := rawAudit(t, path)
	if strings.Count(raw, "\n") != len(lines()) {
		t.Fatalf("a torn line: %d newlines, %d parsed", strings.Count(raw, "\n"), len(lines()))
	}
	if outboxCount(t, s) != len(tasks) {
		t.Fatalf("outbox = %d", outboxCount(t, s))
	}
}
