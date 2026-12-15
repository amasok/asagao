package store

import (
	"context"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// The approvals of the agents' writes (Issue #246 段 1): a call whose writes wait for the
// user's approval queues them in one approval, apart from the user's and other approvals'.

const testApprovalID = "apv_abcdefghijklmnopqrst"

// asQueue is an agent's call (mcp:x, tool) whose writes wait for approval id.
func asQueue(id, tool string) context.Context {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: tool})
	return approval.WithDecision(ctx, approval.Queue(id, "mcp:x", tool))
}

func approvalStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	must(t, s.UpsertTasks(context.Background(), []asana.Task{{GID: "t1", Name: "ログインの不具合"}}))
	return s
}

func allOps(t *testing.T, s *Store) []Op {
	t.Helper()
	ops, err := s.queryOps(context.Background(), "")
	must(t, err)
	return ops
}

func TestApprovalQueuesOneCallInOneApproval(t *testing.T) {
	s := approvalStore(t)
	ctx := asQueue(testApprovalID, "update_task")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"completed": true}, testNow))
	ops := allOps(t, s)
	if len(ops) != 1 || ops[0].State != "awaiting_approval" || ops[0].ApprovalID != testApprovalID || ops[0].ApprovalSeq != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	state, fp, n, err := s.ApprovalState(context.Background(), testApprovalID)
	must(t, err)
	if state != approval.StateAwaiting || n != 1 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fp) {
		t.Fatalf("approval = %s %q %d", state, fp, n)
	}
	// nothing of it is sent, nor counted in the outbox
	pending, err := s.PendingOps(context.Background())
	must(t, err)
	p, c, f, err := s.OutboxCounts(context.Background())
	must(t, err)
	listed, err := s.ListOps(context.Background())
	must(t, err)
	if len(pending) != 0 || p+c+f != 0 || len(listed) != 0 {
		t.Fatalf("pending %v, counts %d/%d/%d, listed %v", pending, p, c, f, listed)
	}
	awaiting, held, err := s.ApprovalCounts(context.Background())
	must(t, err)
	if awaiting != 1 || held != 0 {
		t.Fatalf("approval counts = %d, %d", awaiting, held)
	}
	// the fingerprint follows what it holds
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "別の名前"}, testNow))
	if _, fp2, _, _ := s.ApprovalState(context.Background(), testApprovalID); fp2 == fp {
		t.Fatal("the fingerprint did not change with what the approval holds")
	}
}

// An agent's write whose context carries no decision is refused: nothing is queued.
func TestApprovalUndecidedAgentWriteIsRefused(t *testing.T) {
	s := approvalStore(t)
	for _, by := range []string{"mcp:x", "cli", "cli:agent"} {
		ctx := audit.WithWho(context.Background(), audit.Who{By: by, Tool: "update_task"})
		err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "x"}, testNow)
		if !errors.Is(err, ErrApprovalUndecided) {
			t.Fatalf("%s: err = %v", by, err)
		}
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	// the TUI and the push are not asked for one
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"name": "x"}, testNow))
}

// The user's unsent change and an approval's are two rows: neither folds into the other.
func TestApprovalDoesNotFoldIntoTheUsersRow(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"due_on": "2026-12-20"}, testNow))
	must(t, s.UpdateTaskLocal(asQueue(testApprovalID, "update_task"), "t1", map[string]any{"name": "名前"}, testNow))
	ops := allOps(t, s)
	if len(ops) != 2 || ops[0].ApprovalID != "" || ops[0].State != OpPending || ops[0].Payload["name"] != nil ||
		ops[1].ApprovalID != testApprovalID || ops[1].Payload["due_on"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
	// and the user's next change folds into the user's row, not the approval's
	must(t, s.UpdateTaskLocal(asTUI(context.Background()), "t1", map[string]any{"notes": "n"}, testNow))
	ops = allOps(t, s)
	if len(ops) != 2 || ops[0].Payload["notes"] != "n" || ops[1].Payload["notes"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
}

// An approval's remove_tag does not cancel the user's unsent add_tag.
func TestApprovalDoesNotCancelTheUsersTag(t *testing.T) {
	s := approvalStore(t)
	_, err := s.AddTagLocal(asTUI(context.Background()), "t1", "g1", "T", testNow)
	must(t, err)
	must(t, s.RemoveTagLocal(asQueue(testApprovalID, "update_task"), "t1", "g1", testNow))
	ops := allOps(t, s)
	if len(ops) != 2 || ops[0].Kind != OpAddTag || ops[0].ApprovalID != "" ||
		ops[1].Kind != OpRemoveTag || ops[1].ApprovalID != testApprovalID {
		t.Fatalf("ops = %+v", ops)
	}
}

// What the user created and did not send is not an approval's to delete.
func TestApprovalCannotDeleteTheUsersUnsentCreates(t *testing.T) {
	s := approvalStore(t)
	tui := asTUI(context.Background())
	local, err := s.CreateTaskLocal(tui, NewTask{Name: "人のタスク", WorkspaceGID: "w1"}, testNow)
	must(t, err)
	comment, err := s.AddCommentLocal(tui, "t1", "人のコメント", UserRef{GID: "me"}, testNow)
	must(t, err)
	before := len(allOps(t, s))
	if _, err := s.DeleteTaskLocal(asQueue(testApprovalID, "delete_task"), local, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("delete task: err = %v", err)
	}
	if err := s.DeleteCommentLocal(asQueue("apv_bbbbbbbbbbbbbbbbbbbb", "delete_comment"), comment, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("delete comment: err = %v", err)
	}
	// nor edit the user's unsent task
	if err := s.UpdateTaskLocal(asQueue("apv_cccccccccccccccccccc", "update_task"), local, map[string]any{"name": "x"}, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("update local task: err = %v", err)
	}
	if ops := allOps(t, s); len(ops) != before {
		t.Fatalf("ops = %+v", ops)
	}
	var n int
	must(t, s.db.QueryRow("SELECT count(*) FROM stories WHERE gid = ?", comment).Scan(&n))
	if n != 1 {
		t.Fatal("the user's comment left the cache")
	}
}

// The user's outbox actions do not touch an approval's rows, nor a reset by an agent the
// user's.
func TestApprovalRowsAreNotTheOutboxs(t *testing.T) {
	s := approvalStore(t)
	must(t, s.UpdateTaskLocal(asQueue(testApprovalID, "update_task"), "t1", map[string]any{"name": "x"}, testNow))
	id := allOps(t, s)[0].ID
	tui := asTUI(context.Background())
	for name, f := range map[string]func() error{
		"discard": func() error { return s.DiscardOp(tui, id) },
		"retry":   func() error { return s.RetryOp(tui, id) },
	} {
		if err := f(); !errors.Is(err, ErrApprovalFold) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if _, err := s.ResetUpTo(asQueue("apv_cccccccccccccccccccc", "reset"), AnyUnsent, testNow); !errors.Is(err, ErrApprovalFold) {
		t.Fatalf("reset by a call that waits: err = %v", err)
	}
	if ops := allOps(t, s); len(ops) != 1 || ops[0].State != "awaiting_approval" {
		t.Fatalf("ops = %+v", ops)
	}
}

// Once its call ended (sealed), nothing more joins an approval; one left empty goes.
func TestApprovalSealed(t *testing.T) {
	s := approvalStore(t)
	ctx := asQueue(testApprovalID, "update_task")
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "x"}, testNow))
	must(t, s.SealApproval(context.Background(), testApprovalID, testNow))
	if err := s.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "y"}, testNow); !errors.Is(err, ErrApprovalSealed) {
		t.Fatalf("err = %v", err)
	}
	// another writer cannot join it under its ID either
	other := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:y"}), approval.Queue(testApprovalID, "mcp:y", "update_task"))
	if err := s.UpdateTaskLocal(other, "t1", map[string]any{"notes": "y"}, testNow); err == nil {
		t.Fatal("joined a sealed approval")
	}
	// an approval whose call queued nothing is not kept
	empty := "apv_dddddddddddddddddddd"
	must(t, s.SealApproval(context.Background(), empty, testNow))
	if _, _, _, err := s.ApprovalState(context.Background(), empty); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty approval: %v", err)
	}
	// a call that never ended is sealed after SealAfter
	must(t, s.UpdateTaskLocal(asQueue("apv_eeeeeeeeeeeeeeeeeeee", "update_task"), "t1", map[string]any{"name": "z"}, testNow))
	must(t, s.SealStaleApprovals(context.Background(), time.Now().Add(SealAfter+time.Minute)))
	if err := s.UpdateTaskLocal(asQueue("apv_eeeeeeeeeeeeeeeeeeee", "update_task"), "t1", map[string]any{"notes": "w"}, testNow); !errors.Is(err, ErrApprovalSealed) {
		t.Fatalf("stale: err = %v", err)
	}
}

// An attachment queued awaiting approval records the file approved: where it came from,
// its size and its SHA-256.
func TestApprovalUploadRecordsTheFile(t *testing.T) {
	s := approvalStore(t)
	cache := t.TempDir()
	s.SetAttachmentDir(cache)
	src := t.TempDir() + "/メモ.txt"
	must(t, os.WriteFile(src, []byte("x"), 0o600))
	_, err := s.UploadAttachmentLocal(asQueue(testApprovalID, "upload_attachment"), "t1", src, cache, testNow)
	must(t, err)
	ops := allOps(t, s)
	if len(ops) != 1 || ops[0].Payload["source"] != src || ops[0].Payload["size"] != "1" ||
		ops[0].Payload["sha256"] != "2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881" {
		t.Fatalf("ops = %+v", ops)
	}
}
