package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
)

// What outbox_states_test.go leaves out (Issue #387): stateIn by itself, in every mode, and
// the one kind of section change no case there has with a failed state.

// A call whose writes wait for approval folds into awaiting entries whatever set it asks
// for; any other one into the set's.
func TestStateInByMode(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	sets := map[string]outbox.StateSet{
		"Foldable":        outbox.Foldable,
		"pending":         {outbox.StatePending},
		"pending, failed": {outbox.StatePending, outbox.StateFailed},
	}
	modes := map[string]struct {
		ctx      context.Context
		queueing bool
	}{
		"no writer": {context.Background(), false},
		"the user":  {asTUI(context.Background()), false},
		"queueing":  {asQueue(apvA, "update_task"), true},
	}
	for setName, set := range sets {
		for modeName, m := range modes {
			for _, st := range outbox.States {
				want := slices.Contains(set, st)
				if m.queueing {
					want = st == outbox.StateAwaitingApproval
				}
				var got bool
				q := "SELECT " + stateIn(m.ctx, set) + " FROM (SELECT ? AS state)"
				if err := s.db.QueryRowContext(context.Background(), q, st).Scan(&got); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
				if got != want {
					t.Errorf("%s, %s, %s: %v, want %v", setName, modeName, st, got, want)
				}
			}
		}
	}
}

// Only a failed create of a section is applied again: a failed move of one shows Asana's
// order.
func TestReapplyFailedSectionMove(t *testing.T) {
	t.Parallel()
	for _, state := range outbox.States {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			execT(t, s, "INSERT OR REPLACE INTO sections(gid, project_gid, name, position) VALUES('sa', 'p9', 'a', 0), ('sb', 'p9', 'b', 1)")
			execT(t, s, "INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, created_at) VALUES('"+
				string(OpInsertSection)+`', 'sb', '{"project":"p9","name":"b","before":"sa"}', '{}', '', '`+string(state)+"', '"+
				testNow.Format(time.RFC3339)+"')")
			reapplyTx(t, s, func(ctx context.Context, tx *sql.Tx) error { return reapplySectionOps(ctx, tx, "p9") })
			moved := count(t, s, "SELECT count(*) FROM sections a, sections b WHERE a.gid = 'sb' AND b.gid = 'sa' AND a.position < b.position") == 1
			want := state != outbox.StateFailed && state != outbox.StateSent
			if moved != want {
				t.Errorf("moved = %v, want %v", moved, want)
			}
		})
	}
}
