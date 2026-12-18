package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

func tuiUser() context.Context {
	return audit.WithWho(context.Background(), audit.Who{By: desk.ByTUI})
}

// Not waiting for approval, a group is not kept (there is no approval), but a name that is
// not valid is still refused first: nothing is written, not even the writes before it.
func TestBatchStage2OffBadGroupWritesNothing(t *testing.T) {
	for _, g := range []string{"a b", "\x1b[2J", "組", strings.Repeat("g", 65), "a\n"} {
		e := newBatchEnv(t)
		before := e.outboxCount()
		ws := fiveWrites()
		ws[3].Group = g
		res, err := e.run(agent(false), app.BatchInput{Writes: ws})
		var be *app.BatchError
		if !errors.As(err, &be) || be.N != 4 {
			t.Errorf("group %q: err = %v", g, err)
		}
		if len(res.Writes) != 0 && res.Writes[0].Done != nil && *res.Writes[0].Done {
			t.Errorf("group %q: a write before it was written: %+v", g, res.Writes)
		}
		if e.outboxCount() != before {
			t.Errorf("group %q: something was written", g)
		}
		// the error never repeats the name raw (it may hold a control)
		if err != nil && strings.ContainsAny(err.Error(), "\x1b") {
			t.Errorf("error holds an escape: %q", err.Error())
		}
	}
	// a good one, off: written, the answer carries it
	e := newBatchEnv(t)
	ws := fiveWrites()
	ws[3].Group = "g1"
	res, err := e.run(agent(false), app.BatchInput{Writes: ws})
	if err != nil || res.Writes[3].Group != "g1" || res.ApprovalID != "" {
		t.Errorf("off with a group: %+v, %v", res, err)
	}
}

// A dry run says each write's group, and refuses a bad one like a real run.
func TestBatchStage2DryRunGroups(t *testing.T) {
	e := newBatchEnv(t)
	ws := fiveWrites()
	ws[0].Group = "m"
	res, err := e.run(agent(true), app.BatchInput{Writes: ws, DryRun: true})
	if err != nil || res.Writes[0].Group != "m" || res.Writes[1].Group != "" {
		t.Fatalf("dry run = %+v, %v", res.Writes, err)
	}
	ws[0].Group = "m m"
	if _, err := e.run(agent(true), app.BatchInput{Writes: ws, DryRun: true}); err == nil {
		t.Error("a dry run took a bad group")
	}
}

// The same group on 50 writes (the most) is one name per entry, and the reason's bounds
// hold at their edges through the use case.
func TestBatchStage2FiftyInOneGroupAndReasonEdge(t *testing.T) {
	e := newBatchEnv(t)
	var ws []app.BatchWrite
	for i := 0; i < approval.MaxBatch; i++ {
		ws = append(ws, app.BatchWrite{Op: "add_comment", Group: "all", Args: map[string]any{"gid": "t1", "text": strings.Repeat("c", i+1)}})
	}
	if _, err := e.run(agent(true), app.BatchInput{Writes: ws, Reason: strings.Repeat("あ", 500)}); err != nil {
		t.Fatalf("50 in a group with a 500-character reason: %v", err)
	}
	rec, err := e.st.GetApprovalRecord(context.Background(), batchID)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range rec.Edits.Groups {
		if len(g) != 1 || g[0] != "all" {
			t.Fatalf("groups = %v", rec.Edits.Groups)
		}
	}
	e2 := newBatchEnv(t)
	for _, why := range []string{strings.Repeat("あ", 501), strings.Repeat("x\n", 20) + "x", "a\x1b[2Jb", "a\u0085b"} {
		before := e2.outboxCount()
		if _, err := e2.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: why}); err == nil {
			t.Errorf("reason %q taken", why)
		}
		if e2.outboxCount() != before {
			t.Errorf("reason %q: something was written", why)
		}
	}
	// a reason is checked even when the writes do not wait for approval (the same input
	// gives the same answer wherever it is run)
	e3 := newBatchEnv(t)
	if _, err := e3.run(agent(false), app.BatchInput{Writes: fiveWrites(), Reason: strings.Repeat("あ", 501)}); err == nil {
		t.Error("off: a too long reason taken")
	}
	if e3.outboxCount() != 0 {
		t.Error("off: a too long reason let writes through")
	}
}

// DiscardPreview (design-batch.md 3 章): the person's own entry on a task the batch made is
// named; only a person may ask; an approval with nothing outside names nothing.
func TestBatchStage2DiscardPreview(t *testing.T) {
	e := newBatchEnv(t)
	res, err := e.run(agent(true), app.BatchInput{Writes: fiveWrites(), Reason: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.SealApproval(context.Background(), batchID, e.now); err != nil {
		t.Fatal(err)
	}
	apv := e.uc.Approvals(nil, func() time.Time { return e.now })
	if _, err := apv.DiscardPreview(agent(false), []string{batchID}); err == nil {
		t.Error("an agent asked what discarding takes")
	}
	out, err := apv.DiscardPreview(tuiUser(), []string{batchID})
	if err != nil || len(out) != 0 {
		t.Fatalf("nothing outside = %+v, %v", out, err)
	}
	// the person comments on the task the batch made: named, with the task's name
	if _, err := e.st.AddCommentLocal(tuiUser(), res.Writes[0].GID, "手元のコメント", store.UserRef{GID: "me"}, e.now); err != nil {
		t.Fatal(err)
	}
	out, err = apv.DiscardPreview(tuiUser(), []string{batchID, batchID}) // (twice: named once)
	if err != nil || len(out) != 1 || out[0].Name != "v1.0" || out[0].ApprovalID != "" {
		t.Fatalf("outside = %+v, %v", out, err)
	}
}
