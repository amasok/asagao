package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Another value of an unsent change (Issue #326): only a conflict's base becomes the value of
// Asana shown; a failure and one not sent yet keep theirs, so that a change in Asana is found
// before it is sent.
func TestReplaceOpBase(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		state func(t *testing.T, s *Store, id int64)
		base  string
	}{
		{"pending", func(*testing.T, *Store, int64) {}, "2026-12-20"},
		{"failed", func(t *testing.T, s *Store, id int64) { must(t, s.MarkOpFailed(ctx, id, errors.New("403"))) }, "2026-12-20"},
		{"conflict", func(t *testing.T, s *Store, id int64) {
			must(t, s.MarkOpConflict(ctx, id, map[string]any{"due_on": "2026-12-25"}))
		}, "2026-12-25"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := fieldsStore(t)
			must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
			c.state(t, s, onlyOp(t, s).ID)
			changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"due_on": "2026-12-26"})
			if changed || err != nil {
				t.Fatalf("changed %v, %v", changed, err)
			}
			op := onlyOp(t, s)
			if op.State != OpPending || op.Payload["due_on"] != "2026-12-26" || op.Base["due_on"] != c.base || len(op.Conflict) != 0 || op.LastError != "" {
				t.Errorf("op = %+v", op)
			}
			if got := taskDue(t, s, "t1"); got != "2026-12-26" {
				t.Errorf("cached due = %q", got)
			}
			// dropped, the task has again what the change started from
			must(t, s.DiscardOp(ctx, op.ID))
			if got := taskDue(t, s, "t1"); got != c.base {
				t.Errorf("due after dropping it = %q", got)
			}
		})
	}
}

// What is not as it was shown is not written.
func TestReplaceOpOnlyAsShown(t *testing.T) {
	ctx := context.Background()
	set := map[string]any{"due_on": "2026-12-26"}
	start := func(t *testing.T) (*Store, Op) {
		s := fieldsStore(t)
		must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		must(t, s.MarkOpConflict(ctx, onlyOp(t, s).ID, map[string]any{"due_on": "2026-12-25"}))
		return s, onlyOp(t, s)
	}
	t.Run("Asana changed again", func(t *testing.T) {
		s, shown := start(t)
		must(t, s.MarkOpConflict(ctx, shown.ID, map[string]any{"due_on": "2026-12-28"}))
		if changed, err := s.ReplaceOp(ctx, shown, set); !changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
		if op := onlyOp(t, s); op.State != OpConflict || op.Payload["due_on"] != "2026-12-24" || op.Conflict["due_on"] != "2026-12-28" {
			t.Errorf("op = %+v", op)
		}
	})
	t.Run("another value written", func(t *testing.T) {
		s, shown := start(t)
		must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-30"}, testNow))
		if changed, err := s.ReplaceOp(ctx, shown, set); !changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
		if op := onlyOp(t, s); op.Payload["due_on"] != "2026-12-30" {
			t.Errorf("op = %+v", op)
		}
	})
	t.Run("gone", func(t *testing.T) {
		s, shown := start(t)
		must(t, s.DiscardOp(ctx, shown.ID))
		if changed, err := s.ReplaceOp(ctx, shown, set); !changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
	})
	t.Run("being sent", func(t *testing.T) {
		s, shown := start(t)
		must(t, s.ResolveKeepLocal(ctx, shown.ID))
		shown = onlyOp(t, s)
		if ok, err := s.BeginSend(ctx, shown.ID, testNow); !ok || err != nil {
			t.Fatal(ok, err)
		}
		if _, err := s.ReplaceOp(ctx, shown, set); !errors.Is(err, ErrOpSending) {
			t.Fatalf("err = %v", err)
		}
		if op := onlyOp(t, s); op.State != OpSending || op.Payload["due_on"] != "2026-12-24" {
			t.Errorf("op = %+v", op)
		}
	})
	t.Run("being checked", func(t *testing.T) {
		s, shown := start(t)
		must(t, s.ResolveKeepLocal(ctx, shown.ID))
		must(t, s.MarkOpVerify(ctx, shown.ID, "?"))
		if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), set); changed || err == nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
	})
	t.Run("of an approval", func(t *testing.T) {
		s := fieldsStore(t)
		must(t, s.UpdateTaskLocal(asBatch(testApprovalID, ""), "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		var id int64
		must(t, s.db.QueryRow("SELECT id FROM outbox").Scan(&id))
		op, err := s.GetOp(ctx, id)
		must(t, err)
		if _, err := s.ReplaceOp(ctx, *op, set); err == nil {
			t.Fatal("an approval's entry was rewritten")
		}
	})
}

// A value the field does not take, or a change of several fields, is refused as a whole.
func TestReplaceOpRefused(t *testing.T) {
	ctx := context.Background()
	s := fieldsStore(t)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"assignee": "u1"}, testNow))
	shown := onlyOp(t, s)
	for name, set := range map[string]map[string]any{
		"not a member":  {"assignee": "uw"},
		"another field": {"name": "x"},
		"none":          {"assignee": nil},
	} {
		if changed, err := s.ReplaceOp(ctx, shown, set); changed || err == nil {
			t.Errorf("%s: changed %v, %v", name, changed, err)
		}
	}
	if op := onlyOp(t, s); !sameJSON(op, shown) {
		t.Errorf("op = %+v", op)
	}
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "二つ目"}, testNow))
	if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"assignee": "u3"}); changed || err == nil {
		t.Errorf("two fields: changed %v, %v", changed, err)
	}
}

// A custom field, a comment and a field of GitHub's project.
func TestReplaceOpOtherKinds(t *testing.T) {
	ctx := context.Background()
	t.Run("custom field", func(t *testing.T) {
		s := fieldsStore(t)
		_, err := s.SetCustomFieldLocal(ctx, "t1", "cf1", "o1", testNow)
		must(t, err)
		must(t, s.MarkOpFailed(ctx, onlyOp(t, s).ID, errors.New("400")))
		if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"value": "o3"}); changed || err == nil {
			t.Errorf("an option taken away: changed %v, %v", changed, err)
		}
		if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"value": "o2"}); changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
		if op := onlyOp(t, s); op.State != OpPending || op.Payload["value"] != "o2" || op.Payload["display"] != "低" {
			t.Errorf("op = %+v", op)
		}
		d, err := s.GetTask(ctx, "t1")
		must(t, err)
		if len(d.CustomFields) != 1 || d.CustomFields[0].Display != "低" {
			t.Errorf("fields = %+v", d.CustomFields)
		}
	})
	t.Run("comment", func(t *testing.T) {
		s := fieldsStore(t)
		_, err := s.AddCommentLocal(ctx, "t1", "まえ", readmodel.UserRef{GID: "u1", Name: "佐藤 花子"}, testNow)
		must(t, err)
		if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"text": "あと"}); changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
		d, err := s.GetTask(ctx, "t1")
		must(t, err)
		if len(d.Stories) != 1 || d.Stories[0].Text != "あと" || onlyOp(t, s).Payload["text"] != "あと" {
			t.Errorf("stories = %+v", d.Stories)
		}
	})
	t.Run("GitHub", func(t *testing.T) {
		s := openGH(t)
		projectWithStatus(t, s, "O_a", testNow)
		_, err := s.db.Exec("INSERT OR REPLACE INTO gh_state(key, value) VALUES('viewer_id', 'U_1')")
		must(t, err)
		_, err = s.db.Exec(`UPDATE gh_projects SET fields = '[{"id":"F_status","name":"Status","type":"single_select",
			"options":[{"id":"O_a","name":"A"},{"id":"O_b","name":"B"},{"id":"O_c","name":"C"}]}]'`)
		must(t, err)
		queue(t, s, statusWrite("O_b"))
		must(t, s.MarkOpFailed(ctx, onlyOp(t, s).ID, errors.New("x")))
		if changed, err := s.ReplaceOp(ctx, onlyOp(t, s), map[string]any{"value": "O_c"}); changed || err != nil {
			t.Fatalf("changed %v, %v", changed, err)
		}
		op := onlyOp(t, s)
		if op.State != OpPending || op.Payload["value"] != "O_c" || op.Place != outbox.PlaceGitHub || op.Base["value"] != "O_a" {
			t.Errorf("op = %+v", op)
		}
		if got := itemOption(t, s, "gh:PVTI_1"); got != "O_c" {
			t.Errorf("cached status = %q", got)
		}
	})
}

// A change queued later of the same field (an approval's) starts from the value: it goes first.
func TestReplaceOpUnderALaterChange(t *testing.T) {
	ctx := context.Background()
	s := fieldsStore(t)
	must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
	shown := onlyOp(t, s)
	must(t, s.UpdateTaskLocal(asBatch(testApprovalID, ""), "t1", map[string]any{"due_on": "2026-12-28"}, testNow))
	var stacked *approval.StackedError
	if _, err := s.ReplaceOp(ctx, shown, map[string]any{"due_on": "2026-12-26"}); !errors.As(err, &stacked) {
		t.Errorf("err = %v", err)
	}
}
