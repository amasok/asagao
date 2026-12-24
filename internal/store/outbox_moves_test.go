package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/rich"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What each function that writes an entry's state does to an entry of every state, one of
// an approval or not, to be verified or not, and to one that is gone (Issue #387,
// openspec/changes/outbox-core/design.md 3 章の 1). The table is what the code does today;
// a cell that changes is a change of behavior (design-state.md 2.3 lists those meant).

// moveStates are the columns of the table.
var moveStates = []string{"pending", "sending", "conflict", "failed", "awaiting_approval", "sent"}

// moveLines are the lines of the table: whose entry it is, and whether it is to be verified.
var moveLines = []struct {
	name             string
	approval, verify bool
}{{"user", false, false}, {"user verify", false, true}, {"approval", true, false}, {"approval verify", true, true}}

var (
	moveSent = testNow.Add(-2 * time.Hour) // when the entries were first sent
	moveLast = testNow.Add(-time.Hour)     // and last
)

const moveGone = 99999 // the id of no entry

// moveRow is an entry of the table as it is given to what moves it.
type moveRow struct {
	id       int64
	task     string
	approval string
}

// moveCase is a function that writes the state. What it does is its part of
// testdata/outbox_moves.txt, after "## <name>": a line for each of moveLines (a cell for
// each of moveStates; those that say the same are one line, "any" for all, and a line of
// the same cells is "every …"), then what it does for an entry that is gone.
//
// A cell is what differs after the call: the state, +verify / -verify, n=<attempts>,
// sent@ and last@ (sent_at and last_sent_at are now), +err / -err (last_error), +conflict /
// -conflict, kind=<kind>; "gone" for an entry removed, "new <kind> <state>" for one added,
// "no" when it returns false, "!…" for an error; "=" for nothing.
type moveCase struct {
	name string
	kind Kind
	// payload and base of the entry (nil: an update_task of the name)
	payload func(n int) any
	base    map[string]any
	// apv is the state of the approvals ("": sending).
	apv approval.State
	// all: one call for every entry.
	all  bool
	call func(ctx context.Context, s *Store, r moveRow) (done bool, err error)
}

func moveUpdate(int) any { return outbox.UpdateTask{Name: strp("mine")} }

func moveComment(n int) any {
	return outbox.AddComment{Text: "text", HTMLText: "<body><b>text</b></body>", StoryGID: fmt.Sprintf("local:s%d", n)}
}

func moveField(int) any {
	return outbox.GitHubSetField{Project: "gh:PVT_1", Field: "F_status", Type: outbox.FieldSingleSelect, Value: "O_a", ItemName: "i"}
}

func moveIssue(n int) any {
	return outbox.GitHubCreate{Project: "gh:PVT_1", Repo: "o/r", Title: "t", Body: "b\n\n" + outbox.GitHubMarker(moveRandom(n)),
		Marker: moveRandom(n), ItemName: "i", By: "tui", Viewer: "U_1", From: "desk:" + moveRandom(n)}
}

// moveRandom is the random part of an id, of number n (100 to 199).
func moveRandom(n int) string {
	return strings.Repeat("a", gid.GitHubNewLen-2) + string(rune('a'+n/10%10)) + string(rune('a'+n%10))
}

// readAs is entry id as a sender read it: as it is now, but asking value when it is given
// (it was changed since). Of one that is gone, only the id.
func readAs(ctx context.Context, s *Store, id int64, value any) Op {
	op, err := s.GetOp(ctx, id)
	if err != nil {
		return Op{ID: id}
	}
	if value != nil {
		op.Payload["value"] = value
	}
	return *op
}

// ok is a call that says nothing but its error.
func ok(err error) (bool, error) { return true, err }

// push is the context of the push, moveUser the user's at the TUI.
func push() context.Context     { return audit.Internal(context.Background()) }
func moveUser() context.Context { return asTUI(context.Background()) }

var moveCases = []moveCase{
	{name: "BeginSend", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.BeginSend(push(), r.id, testNow)
	}},
	{name: "CountAttempt", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CountAttempt(push(), r.id, testNow))
	}},
	{name: "ReleaseNotSent", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.ReleaseNotSent(push(), r.id))
	}},
	{name: "ReleaseOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.ReleaseOp(push(), r.id))
	}},
	{name: "CancelSend", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CancelSend(push(), r.id, formatTime(testNow)))
	}},
	{name: "MarkOpVerify", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkOpVerify(push(), r.id, "note"))
	}},
	{name: "HoldOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.HoldOp(push(), r.id, "note"))
	}},
	{name: "ClearVerify", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.ClearVerify(push(), r.id)
	}},
	{name: "MarkOpConflict", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkOpConflict(push(), r.id, map[string]any{"name": "server"}))
	}},
	{name: "MarkOpFailed", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkOpFailed(push(), r.id, errors.New("refused")))
	}},
	{name: "MarkOpFailedVerify", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkOpFailedVerify(push(), r.id, errors.New("refused")))
	}},
	{name: "RecoverInterruptedOps, safe to send again", all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, _, err := s.RecoverInterruptedOps(push())
		return ok(err)
	}},
	{name: "RecoverInterruptedOps, a create", kind: OpAddComment, payload: moveComment, all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, _, err := s.RecoverInterruptedOps(push())
		return ok(err)
	}},
	{name: "FitQueuedRichText", kind: OpAddComment, payload: moveComment, all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, err := s.FitQueuedRichText(push(), func(rich.Target, string) (string, string, bool) { return "<body>text</body>", "text", true })
		return ok(err)
	}},
	{name: "CompleteOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CompleteOp(push(), r.id))
	}},
	{name: "CompleteApprovedOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CompleteApprovedOp(push(), r.id))
	}},
	{name: "CompleteComment", kind: OpAddComment, payload: moveComment, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CompleteComment(push(), r.id, "local:s"+r.task, r.task, asana.Story{GID: "9" + r.task, Type: "comment", Text: "text"}))
	}},
	{name: "CompleteCreate", kind: OpCreateTask, payload: func(int) any { return outbox.CreateTask{Workspace: "w1", Name: "new"} },
		call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
			return ok(s.CompleteCreate(push(), r.id, r.task, "9"+strings.TrimPrefix(r.task, "local:"), nil))
		}},
	{name: "CompleteCreate, a move left", kind: OpCreateTask, payload: func(int) any { return outbox.CreateTask{Workspace: "w1", Name: "new"} },
		call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
			return ok(s.CompleteCreate(push(), r.id, r.task, "9"+strings.TrimPrefix(r.task, "local:"), &MoveTarget{Project: "p1", Section: "s1", From: "s0"}))
		}},
	{name: "WithdrawStartOn", payload: func(int) any { return outbox.UpdateTask{Name: strp("mine"), StartOn: strp("2026-11-01")} },
		base: map[string]any{"name": "base", "start_on": ""},
		call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
			_, _, err := s.WithdrawStartOn(push(), r.id, "plan", testNow)
			return ok(err)
		}},
	{name: "WithdrawStartOn, no start date", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, _, err := s.WithdrawStartOn(push(), r.id, "plan", testNow)
		return ok(err)
	}},
	{name: "WithdrawMilestone", payload: func(int) any { return outbox.UpdateTask{Name: strp("mine"), ResourceSubtype: strp("milestone")} },
		base: map[string]any{"name": "base", "resource_subtype": "default_task"},
		call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
			_, _, err := s.WithdrawMilestone(push(), r.id, "milestone", testNow)
			return ok(err)
		}},
	{name: "WithdrawMilestone, not one", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, _, err := s.WithdrawMilestone(push(), r.id, "milestone", testNow)
		return ok(err)
	}},
	{name: "WithdrawCreateFields", kind: OpCreateTask, payload: func(int) any {
		return outbox.CreateTask{Workspace: "w1", Name: "new", CustomFields: map[string]any{"cf1": "v"}}
	}, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, _, err := s.WithdrawCreateFields(push(), r.id, []string{"cf1"}, "plan", testNow)
		return ok(err)
	}},
	{name: "RetryOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.RetryOp(moveUser(), r.id))
	}},
	{name: "RetryOp, GitHub's create", kind: outbox.KindGitHubCreateIssue, payload: moveIssue, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.RetryOp(moveUser(), r.id))
	}},
	{name: "ResolveKeepLocal", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.ResolveKeepLocal(moveUser(), r.id))
	}},
	{name: "ReplaceOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		shown := Op{ID: r.id}
		if op, err := s.GetOp(ctx, r.id); err == nil {
			shown = *op
		}
		changed, err := s.ReplaceOp(moveUser(), shown, map[string]any{"name": "another"})
		if changed {
			err = errors.New("changed")
		}
		return true, err
	}},
	{name: "DiscardOp", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.DiscardOp(moveUser(), r.id))
	}},

	{name: "UpdateTaskLocal, folded", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.UpdateTaskLocal(moveUser(), r.task, map[string]any{"name": "another"}, testNow))
	}},
	{name: "UpdateTaskLocal, the conflicting field as it was", payload: func(int) any { return outbox.UpdateTask{Name: strp("mine"), Notes: strp("n")} },
		base: map[string]any{"name": "base", "notes": ""},
		call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
			return ok(s.UpdateTaskLocal(moveUser(), r.task, map[string]any{"name": "base"}, testNow))
		}},
	{name: "UpdateTaskLocal, another field", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.UpdateTaskLocal(moveUser(), r.task, map[string]any{"due_on": "2026-12-01"}, testNow))
	}},
	{name: "QueueGitHubFields", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, err := s.QueueGitHubFields(moveUser(), []readmodel.GitHubFieldWrite{{Item: r.task, Project: "gh:PVT_1", Field: "F_status",
			Type: outbox.FieldSingleSelect, Value: "O_b", ItemName: "i", By: "tui", Viewer: "U_1"}}, testNow)
		return ok(err)
	}},

	{name: "BeginGitHubSend", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.BeginGitHubSend(push(), readAs(ctx, s, r.id, nil), testNow)
	}},
	{name: "BeginGitHubSend, another value", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.BeginGitHubSend(push(), readAs(ctx, s, r.id, "O_b"), testNow)
	}},
	{name: "BeginGitHubCreate", kind: outbox.KindGitHubCreateIssue, payload: moveIssue, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.BeginGitHubCreate(push(), readAs(ctx, s, r.id, nil), testNow, testNow)
	}},
	{name: "ReleaseGitHubOp", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.ReleaseGitHubOp(push(), r.id))
	}},
	{name: "MarkGitHubOpVerify", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkGitHubOpVerify(push(), r.id, "note"))
	}},
	{name: "MarkGitHubOpConflict", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkGitHubOpConflict(push(), r.id, "O_a", map[string]any{"value": "O_z"}))
	}},
	{name: "MarkGitHubOpFailed", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.MarkGitHubOpFailed(push(), r.id, "refused"))
	}},
	{name: "RecoverInterruptedGitHubOps, a field", kind: outbox.KindGitHubSetField, payload: moveField, all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, err := s.RecoverInterruptedGitHubOps(push())
		return ok(err)
	}},
	{name: "RecoverInterruptedGitHubOps, a create", kind: outbox.KindGitHubCreateIssue, payload: moveIssue, all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, err := s.RecoverInterruptedGitHubOps(push())
		return ok(err)
	}},
	{name: "SettleGitHubField", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return s.SettleGitHubField(push(), readAs(ctx, s, r.id, nil), testNow)
	}},
	{name: "CompleteGitHubField", kind: outbox.KindGitHubSetField, payload: moveField, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.CompleteGitHubField(push(), r.id, testNow))
	}},
	{name: "GitHubCreateMade, an issue", kind: outbox.KindGitHubCreateIssue, payload: moveIssue, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.GitHubCreateMade(push(), r.id, ghmodel.Made{ID: "I_" + fmt.Sprint(r.id), Number: 7}, testNow))
	}},

	{name: "HoldApproval", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.HoldApproval(push(), r.approval, "why"))
	}},
	{name: "HoldApproval, held already", apv: approval.StateHeld, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.HoldApproval(push(), r.approval, "why"))
	}},
	{name: "FailApproval", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.FailApproval(push(), r.approval, "why"))
	}},
	{name: "HoldApproval, a create", kind: OpAddComment, payload: moveComment, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.HoldApproval(push(), r.approval, "why"))
	}},
	{name: "HoldApproval, GitHub's create", kind: outbox.KindGitHubCreateIssue, payload: moveIssue, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.HoldApproval(push(), r.approval, "why"))
	}},
	{name: "ApproveApproval, a create", kind: OpAddComment, payload: moveComment, apv: approval.StateHeld, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		req := approveReq(r.approval)
		req.Fingerprint, _ = s.ApprovalFingerprint(ctx, r.approval, nil)
		changed, err := s.ApproveApproval(moveUser(), req)
		return !changed, err
	}},
	{name: "SettleApprovals", all: true, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		_, err := s.SettleApprovals(push(), testNow)
		return ok(err)
	}},
	{name: "ApproveApproval", apv: approval.StateHeld, call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		req := approveReq(r.approval)
		req.Fingerprint, _ = s.ApprovalFingerprint(ctx, r.approval, nil)
		changed, err := s.ApproveApproval(moveUser(), req)
		return !changed, err
	}},
	{name: "DiscardApproval", call: func(ctx context.Context, s *Store, r moveRow) (bool, error) {
		return ok(s.DiscardApproval(moveUser(), r.approval, testNow, true))
	}},
}

// seedMoves puts c's entries in s: one for each line and state, each on a task (an item)
// of its own and, on the approval lines, of an approval of its own.
func seedMoves(t *testing.T, s *Store, c moveCase) []moveRow {
	t.Helper()
	ctx := context.Background()
	kind, payload, base := c.kind, c.payload, c.base
	if kind == "" {
		kind = OpUpdateTask
	}
	if payload == nil {
		payload = moveUpdate
	}
	if base == nil {
		base = map[string]any{"name": "base"}
	}
	place := placeAsana
	if strings.HasPrefix(string(kind), "github.") {
		place = outbox.PlaceGitHub
		base = map[string]any{"value": "O_0"}
	}
	apv := c.apv
	if apv == "" {
		apv = approval.StateSending
	}
	text := func(v any) string {
		b, err := json.Marshal(v)
		must(t, err)
		return string(b)
	}
	var rows []moveRow
	must(t, s.tx(ctx, func(tx *sql.Tx) error {
		// the task of the entry that is gone
		if _, err := tx.ExecContext(ctx, "INSERT INTO tasks(gid, name) VALUES('1', 'x'), ('local:1', 'x')"); err != nil {
			return err
		}
		for i, line := range moveLines {
			for j, state := range moveStates {
				n := 100 + 10*i + j
				r := moveRow{task: fmt.Sprint(n)}
				switch {
				case kind == outbox.KindGitHubCreateIssue:
					r.task = gid.GitHubNewPrefix + moveRandom(n)
				case place == outbox.PlaceGitHub:
					r.task = fmt.Sprintf("gh:PVTI_%d", n)
				case kind == OpCreateTask:
					r.task = fmt.Sprintf("local:%d", n)
				}
				if place == placeAsana {
					if _, err := tx.ExecContext(ctx, "INSERT INTO tasks(gid, name) VALUES(?, 'mine')", r.task); err != nil {
						return err
					}
				}
				if kind == outbox.KindGitHubSetField {
					if _, err := tx.ExecContext(ctx, "INSERT INTO gh_project_items(id, project_id, type) VALUES(?, 'gh:PVT_1', 'ISSUE')", r.task); err != nil {
						return err
					}
				}
				seq, approved := 0, ""
				if line.approval {
					if state == "sent" {
						var p map[string]any
						if err := json.Unmarshal([]byte(text(payload(n))), &p); err != nil {
							return err
						}
						var err error
						if approved, err = (approval.Approved{TaskGID: r.task, Payload: p, Base: base}).JSON(); err != nil {
							return err
						}
					}
					r.approval, seq = fmt.Sprintf("apv_aaaaaaaaaaaaaaaaaa%c%c", 'a'+i, 'a'+j), 1
					if _, err := tx.ExecContext(ctx, `INSERT INTO approvals(id, created_by, created_at, sealed_at, op_count, state)
						VALUES(?, 'mcp:x', ?, ?, 1, ?)`, r.approval, formatTime(moveSent), formatTime(moveSent), apv); err != nil {
						return err
					}
				}
				res, err := tx.ExecContext(ctx, `INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict,
					last_error, attempts, created_at, sent_at, last_sent_at, verify, place, approval_id, approval_seq, approved)
					VALUES(?, ?, ?, ?, '', ?, '{"name":"theirs"}', 'before', 2, ?, ?, ?, ?, ?, ?, ?, ?)`,
					kind, r.task, text(payload(n)), text(base), state, formatTime(moveSent), formatTime(moveSent), formatTime(moveLast),
					line.verify, place, r.approval, seq, approved)
				if err != nil {
					return err
				}
				if r.id, err = res.LastInsertId(); err != nil {
					return err
				}
				rows = append(rows, r)
			}
		}
		return nil
	}))
	return rows
}

// moved is the cell for an entry that was a and is b (nil: gone).
func moved(a Op, b *Op) string {
	if b == nil {
		return "gone"
	}
	var out []string
	add := func(changed bool, s string) {
		if changed {
			out = append(out, s)
		}
	}
	add(a.State != b.State, string(b.State))
	add(a.Kind != b.Kind, "kind="+string(b.Kind))
	add(!a.Verify && b.Verify, "+verify")
	add(a.Verify && !b.Verify, "-verify")
	add(a.Attempts != b.Attempts, fmt.Sprintf("n=%d", b.Attempts))
	at := func(v string) string {
		if v == formatTime(testNow) {
			return ""
		}
		return v
	}
	add(a.SentAt != b.SentAt, "sent@"+at(b.SentAt))
	add(a.LastSentAt != b.LastSentAt, "last@"+at(b.LastSentAt))
	switch {
	case a.LastError == b.LastError:
	case b.LastError == "":
		add(true, "-err")
	default:
		add(true, "+err")
	}
	switch {
	case sameJSON(nonNil(a.Conflict), nonNil(b.Conflict)):
	case len(b.Conflict) == 0:
		add(true, "-conflict")
	default:
		add(true, "+conflict")
	}
	return strings.Join(out, " ")
}

// moveError is how the table writes the errors of what moves an entry.
func moveError(err error) string {
	var used *approval.UsedError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrOpSending):
		return "!sending"
	case errors.Is(err, ErrNotFound):
		return "!not found"
	case errors.Is(err, errOpState):
		return "!state"
	case errors.Is(err, ErrApprovalFold), errors.As(err, &used):
		return "!the approval's"
	case errors.Is(err, ErrApprovalNotReady):
		return "!not ready"
	case err.Error() == i18n.Errorf(tReplaceKind).Error():
		return "!not replaced"
	case err.Error() == i18n.Errorf(tReplaceVerify).Error():
		return "!being verified"
	}
	return "!" + strings.ReplaceAll(err.Error(), "|", "/")
}

// movesOf is c's part of the table as the code does it now.
func movesOf(t *testing.T, c moveCase) string {
	t.Helper()
	ctx := context.Background()
	s := newTestStore(t)
	rows := seedMoves(t, s, c)
	before := map[int64]Op{}
	for _, op := range allOps(t, s) {
		before[op.ID] = op
	}
	last := rows[len(rows)-1].id
	if c.all {
		if _, err := c.call(ctx, s, moveRow{}); err != nil {
			t.Fatal(err)
		}
	}
	cell := func(r moveRow) string {
		var said []string
		if !c.all {
			done, err := c.call(ctx, s, r)
			if e := moveError(err); e != "" {
				said = append(said, e)
			} else if !done {
				said = append(said, "no")
			}
		}
		op, err := s.GetOp(ctx, r.id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		if a, had := before[r.id]; had {
			if m := moved(a, op); m != "" {
				said = append(said, m)
			}
		}
		added, err := s.queryOps(ctx, "WHERE o.id > ?", last)
		must(t, err)
		for _, op := range added {
			last = op.ID
			said = append(said, fmt.Sprintf("new %s %s", op.Kind, op.State))
			if op.ApprovalID != "" || op.Verify || op.Attempts != 0 || op.SentAt != "" {
				said = append(said, "(not a new one's columns)")
			}
		}
		if len(said) == 0 {
			return "="
		}
		return strings.Join(said, " ")
	}
	var texts []string // the lines, each once
	names := map[string][]string{}
	for i, line := range moveLines {
		var cells []string
		for j := range moveStates {
			cells = append(cells, cell(rows[i*len(moveStates)+j]))
		}
		text := strings.Join(cells, " | ")
		if len(slices.Compact(cells)) == 1 {
			text = "every " + cells[0]
		}
		if names[text] == nil {
			texts = append(texts, text)
		}
		names[text] = append(names[text], line.name)
	}
	var b strings.Builder
	for _, text := range texts {
		name := strings.Join(names[text], ", ")
		if len(names[text]) == len(moveLines) {
			name = "any"
		}
		fmt.Fprintf(&b, "%s: %s\n", name, text)
	}
	if !c.all {
		task := "1"
		if c.kind == OpCreateTask {
			task = "local:1"
		}
		fmt.Fprintf(&b, "gone: %s\n", cell(moveRow{id: moveGone, task: task, approval: "apv_zzzzzzzzzzzzzzzzzzzz"}))
	}
	return b.String()
}

// tableParts reads a table of testdata: its parts, each after "## <name>". Lines starting
// with "# " are comments.
func tableParts(t *testing.T, file string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", file))
	must(t, err)
	parts := map[string]string{}
	var name string
	for l := range strings.Lines(string(b)) {
		if after, ok := strings.CutPrefix(l, "## "); ok {
			name = strings.TrimSpace(after)
			if _, twice := parts[name]; twice {
				t.Fatalf("%s: %q twice", file, name)
			}
			parts[name] = ""
		} else if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "# ") {
			parts[name] += l + "\n"
		}
	}
	return parts
}

func TestOutboxMoves(t *testing.T) {
	parts := tableParts(t, "outbox_moves.txt")
	for _, c := range moveCases {
		want, had := parts[c.name]
		delete(parts, c.name)
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := movesOf(t, c); !had || got != want {
				t.Errorf("of an entry %s:\n## %s\n%s\nwant\n%s", strings.Join(moveStates, " | "), c.name, got, want)
			}
		})
	}
	for name := range parts {
		t.Errorf("testdata/outbox_moves.txt: no case %q", name)
	}
}

// The table has every state there is.
func TestOutboxMovesStates(t *testing.T) {
	for _, st := range outbox.States {
		if !slices.Contains(moveStates, string(st)) {
			t.Errorf("no column for %s", st)
		}
	}
}
