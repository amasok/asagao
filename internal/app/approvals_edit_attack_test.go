package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
)

// Attack tests of changing an approval (Issue #294 段 3).

// Every writer but the TUI's own is refused, by the application and the store, for a change
// and for a taking out; what the TUI's context carries (an internal mark, the approvals'
// own, a decision) is not the person either.
func TestAttackEditExcludeRefuseEveryoneButTUI(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	shown := app.ShownOf(sc)
	rng, err := e.apv.ExcludeClosure(e.ctx, apvID, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	ctxs := map[string]context.Context{
		"mcp":      audit.WithWho(context.Background(), audit.Who{By: "mcp:x"}),
		"cli":      audit.WithWho(context.Background(), audit.Who{By: "cli:agent"}),
		"web":      audit.WithWho(context.Background(), audit.Who{By: audit.ByWeb}),
		"internal": audit.Internal(e.ctx),
		"managing": approval.Managing(e.ctx),
		"decided":  approval.WithDecision(e.ctx, approval.Queue(apvID, "mcp:x", "write_batch")),
		"nobody":   context.Background(),
		"desk tui": audit.WithWho(context.Background(), audit.Who{By: desk.ByTUI + "x"}),
	}
	for name, ctx := range ctxs {
		if _, err := e.apv.Edit(ctx, shown, 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"}); err == nil {
			t.Errorf("%s: edit went through", name)
		}
		if _, err := e.apv.Exclude(ctx, shown, rng); err == nil {
			t.Errorf("%s: exclude went through", name)
		}
		if _, err := e.apv.ExcludeClosure(ctx, apvID, []int{1}); err == nil && name != "managing" { // (a read: writes nothing)
			t.Errorf("%s: closure went through", name)
		}
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if rec.Ops[0].Payload["due_on"] != "2026-12-24" || rec.EditedBy != "" || len(rec.Ops) != 1 {
		t.Errorf("something changed: %+v", rec.Ops)
	}
}

// Values that are refused leave everything as it was; the limits are at the edge.
func TestAttackEditValueLimits(t *testing.T) {
	e := newApvEnv(t)
	e.apv.Text = richtext.Converter{}
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "n", "due_on": "2026-12-24", "html_notes": "<body>a</body>", "notes": "a"}, e.now); err != nil {
			return err
		}
		_, err := e.st.AddRichCommentLocal(ctx, "t1", "c", "<body>c</body>", store.UserRef{GID: "me"}, e.now)
		return err
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	shown := app.ShownOf(sc)
	long := strings.Repeat("あ", desk.MaxTextLen+1)
	for name, c := range map[string]struct {
		seq   int
		after app.EditDoc
	}{
		"notes too long":   {1, app.EditDoc{"notes": long}},
		"name too long":    {1, app.EditDoc{"name": strings.Repeat("a", 1025)}},
		"empty text":       {2, app.EditDoc{"text": "   "}},
		"text too long":    {2, app.EditDoc{"text": strings.Repeat("a", 200000)}},
		"no such entry":    {9, app.EditDoc{"name": "x"}},
		"date with spaces": {1, app.EditDoc{"due_on": "2026-13-45"}},
	} {
		if _, err := e.apv.Edit(e.ctx, shown, c.seq, app.EditDoc{}, c.after); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if rec.EditedBy != "" || rec.Edits.Edited() {
		t.Errorf("written: %+v", rec.Edits)
	}
	// the edge: exactly MaxTextLen characters is taken
	edge := strings.Repeat("あ", desk.MaxTextLen)
	if changed, err := e.apv.Edit(e.ctx, shown, 1, app.EditDoc{"notes": "a"}, app.EditDoc{"notes": edge}); err != nil || changed {
		t.Errorf("edge = %v %v", changed, err)
	}
}

// Without a text converter a description or a comment is refused, not saved as plain
// text beside a stale rich one.
func TestAttackEditNoConverterRefusesRich(t *testing.T) {
	e := newApvEnv(t) // (Text is nil)
	e.queue(func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"html_notes": "<body>a</body>", "notes": "a"}, e.now)
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, app.EditDoc{"notes": "a"}, app.EditDoc{"notes": "b"}); err == nil {
		t.Error("a description was changed without a converter")
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if rec.Ops[0].Payload["html_notes"] != "<body>a</body>" || rec.EditedBy != "" {
		t.Errorf("written: %+v", rec.Ops[0].Payload)
	}
}

// A screen shown before another change (stale fingerprint) writes nothing, for both.
func TestAttackStaleScreenWritesNothing(t *testing.T) {
	e := newApvEnv(t)
	e.queueDue("2026-12-24")
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	old := app.ShownOf(sc)
	if changed, err := e.apv.Edit(e.ctx, old, 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"}); err != nil || changed {
		t.Fatal(changed, err)
	}
	changed, err := e.apv.Edit(e.ctx, old, 1, app.EditDoc{"due_on": "2026-12-26"}, app.EditDoc{"due_on": "2026-12-28"})
	if err != nil || !changed {
		t.Errorf("edit with the old screen = %v %v", changed, err)
	}
	rng, _ := e.apv.ExcludeClosure(e.ctx, apvID, []int{1})
	changed, err = e.apv.Exclude(e.ctx, old, rng)
	if errors.Is(err, approval.ErrExcludeAll) {
		return // (the only entry: refused before it would be taken)
	}
	if err != nil || !changed {
		t.Errorf("exclude with the old screen = %v %v", changed, err)
	}
	rec, _ := e.st.GetApprovalRecord(context.Background(), apvID)
	if rec.Ops[0].Payload["due_on"] != "2026-12-26" {
		t.Errorf("due = %v", rec.Ops[0].Payload["due_on"])
	}
}
