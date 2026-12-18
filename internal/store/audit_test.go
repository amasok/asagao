package store

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/settings"
)

// auditStore is newTestStore recording its writes to a file of its own; lines reads it.
func auditStore(t *testing.T) (*Store, func() []map[string]any) {
	t.Helper()
	s := newTestStore(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	s.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path, Text: settings.AuditTextFull}, nil
	}))
	return s, func() []map[string]any { return readAuditLines(t, path) }
}

func readAuditLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

func asTUI(ctx context.Context) context.Context {
	return audit.WithWho(ctx, audit.Who{By: "tui"})
}

// asAgent is who (an agent's entry point: MCP, the CLI) whose call decided approval Off,
// as the entry points do for each call (Issue #246).
func asAgent(ctx context.Context, who audit.Who) context.Context {
	return approval.WithDecision(audit.WithWho(ctx, who), approval.Off())
}

func change(t *testing.T, line map[string]any, field string) map[string]any {
	t.Helper()
	cs, _ := line["changes"].(map[string]any)
	c, ok := cs[field].(map[string]any)
	if !ok {
		t.Fatalf("no change of %s in %v", field, line)
	}
	return c
}

// One saveOp is one queued line, with what the write changed, who wrote it (the TUI's
// tool: the entry's kind) and the call it was part of; a fold shows the write's own fields.
func TestAuditQueuedLinePerSaveOp(t *testing.T) {
	s, lines := auditStore(t)
	ctx := audit.WithCall(asTUI(context.Background()))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	ls := lines()
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	if l["event"] != "queued" || l["by"] != "tui" || l["tool"] != "update_task" || l["place"] != "asana" ||
		l["call"] != audit.CallID(ctx) || l["op"] == nil || l["queued_at"] == nil {
		t.Fatalf("line = %v", l)
	}
	if tg, _ := l["target"].(map[string]any); tg["kind"] != "task" || tg["gid"] != "t1" || tg["name"] != "ソファを買う" {
		t.Fatalf("target = %v", l["target"])
	}
	if c := change(t, l, "due_on"); c["before"] != "2026-11-20" || c["after"] != "2026-11-25" {
		t.Fatalf("due_on = %v", c)
	}
	if audit.CallLines(ctx) != 1 {
		t.Fatalf("call lines = %d", audit.CallLines(ctx))
	}

	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "寝室用"}, testNow))
	ls = lines()
	if len(ls) != 2 || ls[1]["op"] != l["op"] {
		t.Fatalf("lines = %v", ls)
	}
	cs, _ := ls[1]["changes"].(map[string]any)
	if len(cs) != 1 {
		t.Fatalf("the fold's line has more than its own field: %v", cs)
	}
	if c := change(t, ls[1], "notes"); c["before"] != "リビング用" || c["after"] != "寝室用" {
		t.Fatalf("notes = %v", c)
	}
}

// A transaction that fails writes no line; the push's own rewrites (audit.Internal) none.
func TestAuditNoLineForRollbackOrInternal(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	err := s.tx(ctx, func(tx *sql.Tx) error {
		op := &Op{Kind: OpUpdateTask, TaskGID: "t1", Payload: map[string]any{"name": "x"}, Base: map[string]any{"name": "ソファを買う"},
			State: OpPending, CreatedAt: formatTime(testNow)}
		if err := saveOp(ctx, tx, op); err != nil {
			return err
		}
		return errors.New("fails after")
	})
	if err == nil || len(lines()) != 0 {
		t.Fatalf("err %v, lines %v", err, lines())
	}
	must(t, s.UpdateTaskLocal(audit.Internal(context.Background()), "t1", map[string]any{"name": "y"}, testNow))
	if ls := lines(); len(ls) != 0 {
		t.Fatalf("internal lines = %v", ls)
	}
}

// A test's write that says neither who writes nor that the push writes it is an error
// (an entry point that forgot to say it); a store without a record does not ask.
func TestAuditNoWhoIsAnErrorInTests(t *testing.T) {
	s, lines := auditStore(t)
	err := s.UpdateTaskLocal(context.Background(), "t1", map[string]any{"name": "y"}, testNow)
	if !errors.Is(err, errNoWho) || len(lines()) != 0 {
		t.Fatalf("err %v, lines %v", err, lines())
	}
	plain := newTestStore(t)
	must(t, plain.UpdateTaskLocal(context.Background(), "t1", map[string]any{"name": "y"}, testNow))
}

// A move back where the task started drops its unsent move: superseded, with the queued
// line of the move back (cancels).
func TestAuditMoveBackIsSuperseded(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	must(t, s.MoveTaskLocal(ctx, "t1", "p1", "s2", testNow))
	must(t, s.MoveTaskLocal(ctx, "t1", "p1", "s1", testNow))
	ls := lines()
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	op := ls[0]["op"]
	if ls[1]["event"] != "queued" || ls[1]["cancels"] != true || ls[1]["op"] != op {
		t.Fatalf("cancel line = %v", ls[1])
	}
	if c := change(t, ls[1], "section"); c["before"] != "s2" || c["after"] != "s1" {
		t.Fatalf("section = %v", c)
	}
	r, _ := ls[2]["reason"].(map[string]any)
	if ls[2]["event"] != "result" || ls[2]["result"] != "discarded" || ls[2]["op"] != op || r["code"] != "superseded" || ls[2]["by"] != "tui" {
		t.Fatalf("discard line = %v", ls[2])
	}
}

// A field set back to its value drops the unsent change: superseded.
func TestAuditValueSetBackIsSuperseded(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-25"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-11-20"}, testNow))
	ls := lines()
	if len(ls) != 3 || ls[1]["cancels"] != true {
		t.Fatalf("lines = %v", ls)
	}
	if c := change(t, ls[1], "due_on"); c["before"] != "2026-11-25" || c["after"] != "2026-11-20" {
		t.Fatalf("due_on = %v", c)
	}
	if r, _ := ls[2]["reason"].(map[string]any); r["code"] != "superseded" {
		t.Fatalf("discard line = %v", ls[2])
	}
}

// A requeue is the old number's discarded line (requeued) and the new number's queued
// line with the old number (prev_op).
func TestAuditRequeueSaysPrevOp(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{Before: "t2"}, testNow))
	must(t, s.MoveTaskAtLocal(ctx, "t1", "p1", "s2", Position{After: "t3"}, testNow))
	ls := lines()
	if len(ls) != 3 {
		t.Fatalf("lines = %v", ls)
	}
	old := ls[0]["op"]
	r, _ := ls[1]["reason"].(map[string]any)
	if ls[1]["result"] != "discarded" || r["code"] != "requeued" || ls[1]["op"] != old {
		t.Fatalf("requeued line = %v", ls[1])
	}
	if ls[2]["event"] != "queued" || ls[2]["prev_op"] != old || ls[2]["op"] == old || ls[2]["cancels"] != nil {
		t.Fatalf("new line = %v", ls[2])
	}
}

// Deleting an attachment whose upload is being sent (its payload keeps the copy's path)
// and a downloaded one (its base keeps local_path) writes no path of this computer.
func TestAuditDeletedAttachmentHasNoLocalPath(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	cache := filepath.Join(t.TempDir(), "cache-marker")
	s.SetAttachmentDir(cache)
	src := filepath.Join(t.TempDir(), "src-marker", "メモ.txt") // (the file's name may be written)
	must(t, os.MkdirAll(filepath.Dir(src), 0o700))
	must(t, os.WriteFile(src, []byte("x"), 0o600))
	local, err := s.UploadAttachmentLocal(ctx, "t1", src, cache, testNow)
	must(t, err)
	up := opsOfKind(t, s, OpUploadAttachment)[0]
	if ok, err := s.BeginSend(audit.Internal(ctx), up.ID, testNow); err != nil || !ok {
		t.Fatal(ok, err)
	}
	must(t, s.DeleteAttachmentLocal(ctx, local, testNow))

	must(t, s.ReplaceAttachments(context.Background(), "t1", []asana.Attachment{{GID: "a1", Name: "図面.pdf"}}))
	downloaded := filepath.Join(cache, "dl-marker", "a1.pdf")
	must(t, os.MkdirAll(filepath.Dir(downloaded), 0o700))
	must(t, os.WriteFile(downloaded, []byte("pdf"), 0o600))
	must(t, s.SetAttachmentPath(context.Background(), "a1", downloaded))
	must(t, s.DeleteAttachmentLocal(ctx, "a1", testNow))

	ls := lines()
	if len(ls) < 3 {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		b, _ := json.Marshal(l)
		for _, mark := range []string{"cache-marker", "src-marker", "dl-marker", "local_path", `"path"`} {
			if strings.Contains(string(b), mark) {
				t.Errorf("a line has %s: %s", mark, b)
			}
		}
	}
}

// A relation is its item, not changes.
func TestAuditRelationIsItsItem(t *testing.T) {
	s, lines := auditStore(t)
	ctx := asTUI(context.Background())
	if _, err := s.AddTagLocal(ctx, "t2", "g1", "買い物", testNow); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	if len(ls) != 1 || ls[0]["changes"] != nil {
		t.Fatalf("lines = %v", ls)
	}
	if it, _ := ls[0]["item"].(map[string]any); it["gid"] != "g1" || it["name"] != "買い物" {
		t.Fatalf("item = %v", ls[0]["item"])
	}
}

// Every write that removes an entry from the outbox goes through dropQueued (and so is
// recorded): the push's completions, reset and discard.go may delete themselves.
func TestOnlyDropQueuedDeletesFromTheOutbox(t *testing.T) {
	allowed := map[string]bool{
		"dropQueuedOp": true, // dropQueued's own
		// the push's completions (their lines are the push's wrapper's, stage 3)
		"CompleteOp": true, "completeOp": true, "CompleteCreate": true, "CompleteBriefOp": true,
		"completeGitHubFieldTx": true, "completeGitHubSendTx": true, "finishSentTx": true,
		// the entries of an approval already sent (their result lines were written when
		// they were sent, #246): removed when the approval is done or thrown away
		// (DiscardApproval's undoing is undoApprovalOpsTx, which a batch's taking back
		// shares: a batch's approval being built has none sent, Issue #294)
		"SettleApprovals": true, "undoApprovalOpsTx": true,
		// reset (its lines are app's, stage 3)
		"ResetUpTo": true, "discardGitHubOpsTx": true,
	}
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "discard.go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || allowed[fn.Name.Name] {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING &&
					strings.Contains(strings.ToUpper(lit.Value), "DELETE FROM OUTBOX") {
					bad = append(bad, fset.Position(lit.Pos()).String()+" "+fn.Name.Name)
				}
				return true
			})
		}
	}
	if len(bad) > 0 {
		t.Fatalf("outbox entries deleted without dropQueued (so not recorded):\n%s", strings.Join(bad, "\n"))
	}
}
