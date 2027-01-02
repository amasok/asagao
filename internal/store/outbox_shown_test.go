package store

import (
	"context"
	"errors"
	"testing"
)

// Resolving the change shown (Issue #326): what is not as it was shown is left as it is.
func TestResolveShownOnlyAsShown(t *testing.T) {
	ctx := context.Background()
	start := func(t *testing.T) (*Store, Op) {
		s := fieldsStore(t)
		must(t, s.UpdateTaskLocal(ctx, "t1", map[string]any{"due_on": "2026-12-24"}, testNow))
		must(t, s.MarkOpConflict(ctx, onlyOp(t, s).ID, map[string]any{"due_on": "2026-12-25"}))
		return s, onlyOp(t, s)
	}
	for name, do := range map[string]func(*Store, Op) (bool, error){
		"keep": func(s *Store, op Op) (bool, error) { return s.KeepLocalShown(ctx, op) },
		"discard": func(s *Store, op Op) (bool, error) {
			_, changed, err := s.CancelOp(ctx, op.ID, &op)
			return changed, err
		},
		"retry": func(s *Store, op Op) (bool, error) { return s.RetryShown(ctx, op) },
	} {
		t.Run(name, func(t *testing.T) {
			s, shown := start(t)
			must(t, s.MarkOpConflict(ctx, shown.ID, map[string]any{"due_on": "2026-12-28"}))
			if changed, err := do(s, shown); !changed || err != nil {
				t.Fatalf("changed %v, %v", changed, err)
			}
			if op := onlyOp(t, s); op.State != OpConflict || op.Conflict["due_on"] != "2026-12-28" {
				t.Fatalf("op = %+v", op)
			}
			if changed, err := do(s, onlyOp(t, s)); changed || err != nil {
				t.Fatalf("as shown: changed %v, %v", changed, err)
			}
			if name == "discard" {
				if changed, err := do(s, shown); !changed || err != nil {
					t.Fatalf("gone: changed %v, %v", changed, err)
				}
				return
			}
			op := onlyOp(t, s)
			if op.State != OpPending {
				t.Fatalf("op = %+v", op)
			}
			if ok, err := s.BeginSend(ctx, op.ID, testNow); !ok || err != nil {
				t.Fatal(ok, err)
			}
			if _, err := do(s, op); !errors.Is(err, ErrOpSending) {
				t.Fatalf("being sent: %v", err)
			}
		})
	}
}
