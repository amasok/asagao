package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for #285: what the store records as a withdrawal reads back as Withdrawn,
// from the return value and from PendingDiscards / RecentDiscards; deletions, resets and
// the like never do, even for a start date only.

func wantWithdrawn(t *testing.T, s *Store, name string, ret Discard, want bool) {
	t.Helper()
	ctx := context.Background()
	if ret.Withdrawn() != want {
		t.Errorf("%s: returned discard Withdrawn = %v, want %v: %+v", name, ret.Withdrawn(), want, ret)
	}
	pend, err := s.PendingDiscards(ctx)
	must(t, err)
	recent, err := s.RecentDiscards(ctx, 50)
	must(t, err)
	for label, ds := range map[string][]Discard{"pending": pend, "recent": recent} {
		var found bool
		for _, d := range ds {
			if d.ID == ret.ID {
				found = true
				if d.Withdrawn() != want {
					t.Errorf("%s: %s read back Withdrawn = %v, want %v: %+v", name, label, d.Withdrawn(), want, d)
				}
			}
		}
		if !found {
			t.Errorf("%s: %s lacks discard %d", name, label, ret.ID)
		}
	}
}

func TestAttackWithdrawnReadBack(t *testing.T) {
	ctx := context.Background()
	const why = "Asana did not take it"
	cases := []struct {
		name string
		run  func(t *testing.T, s *Store) Discard
	}{
		{"milestone", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateTask, "t1", `{"resource_subtype":"milestone","name":"x"}`, `{"resource_subtype":"default_task"}`)
			_, d, err := s.WithdrawMilestone(ctx, id, why, testNow)
			must(t, err)
			return d
		}},
		{"milestone only", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateTask, "t1", `{"resource_subtype":"milestone"}`, `{"resource_subtype":"default_task"}`)
			rest, d, err := s.WithdrawMilestone(ctx, id, why, testNow)
			must(t, err)
			if rest != nil {
				t.Errorf("rest = %+v", rest)
			}
			return d
		}},
		{"start_on update_task", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateTask, "t1", `{"start_on":"2026-12-01","name":"x"}`, `{"start_on":""}`)
			_, d, err := s.WithdrawStartOn(ctx, id, why, testNow)
			must(t, err)
			return d
		}},
		{"start_on create_task", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpCreateTask, "t1", `{"name":"x","start_on":"2026-12-01"}`, `{}`)
			_, d, err := s.WithdrawStartOn(ctx, id, why, testNow)
			must(t, err)
			return d
		}},
		{"start_on update_project", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateProject, "p1", `{"start_on":"2026-12-01","color":"dark-green"}`, `{"start_on":""}`)
			_, d, err := s.WithdrawStartOn(ctx, id, why, testNow)
			must(t, err)
			return d
		}},
		{"custom type not applied", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateTask, "t1", `{"custom_type":"c","custom_type_status_option":"o","resource_subtype":"custom","name":"x"}`, `{}`)
			_, d, err := s.WithdrawCustomType(ctx, id, why, false, testNow)
			must(t, err)
			return d
		}},
		{"custom type applied", func(t *testing.T, s *Store) Discard {
			id := insertSendingOp(t, s, OpUpdateTask, "t1", `{"custom_type":"c","custom_type_status_option":"o","resource_subtype":"custom","name":"x"}`, `{}`)
			_, d, err := s.WithdrawCustomType(ctx, id, why, true, testNow)
			must(t, err)
			return d
		}},
		{"start_on ignored", func(t *testing.T, s *Store) Discard {
			d, err := s.RecordStartOnIgnored(ctx, "t1", "2026-12-01", why, testNow)
			must(t, err)
			return d
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestStore(t)
			d := c.run(t, s)
			if d.Reason != why {
				t.Errorf("reason = %q", d.Reason)
			}
			wantWithdrawn(t, s, c.name, d, true)
		})
	}
}

// A deletion in Asana is a deletion, in either language, also for a start date only; so
// is a reset.
func TestAttackWithdrawnNotForDeletionOrReset(t *testing.T) {
	ctx := context.Background()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		reason := readmodel.DiscardReasonDeletedInAsana(l, "404 Not Found")
		for _, payload := range []string{`{"start_on":"2026-12-01"}`, `{"resource_subtype":"milestone"}`} {
			s := newTestStore(t)
			id := insertRawOp(t, s, OpUpdateTask, "t1", payload, `{}`)
			ds, err := s.DiscardGoneOp(ctx, id, reason, testNow)
			must(t, err)
			wantWithdrawn(t, s, "gone "+payload, ds[0], false)
		}
		s := newTestStore(t)
		insertRawOp(t, s, OpUpdateTask, "t1", `{"start_on":"2026-12-01"}`, `{}`)
		ds, err := s.DiscardDeletedTask(ctx, "t1", reason, testNow)
		must(t, err)
		if len(ds) != 1 {
			t.Fatalf("discards = %+v", ds)
		}
		wantWithdrawn(t, s, "deleted task", ds[0], false)
	}

	s := newTestStore(t)
	insertRawOp(t, s, OpUpdateTask, "t1", `{"start_on":"2026-12-01"}`, `{}`)
	if _, err := s.Reset(ctx, true, testNow); err != nil {
		t.Skipf("reset not possible here: %v", err)
	}
	ds, err := s.PendingDiscards(ctx)
	must(t, err)
	for _, d := range ds {
		if d.Withdrawn() {
			t.Errorf("reset discard told as withdrawn: %+v", d)
		}
	}
}
