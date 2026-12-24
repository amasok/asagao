package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A write of an entry that is refused leaves nothing behind (Issue #387): not the entry,
// not the cache, not the records of what was dropped. outbox_moves_test.go looks at the
// entry; here every table of the store is compared.

// dumpStore is every row of every table, by table.
func dumpStore(t *testing.T, s *Store) map[string]string {
	t.Helper()
	names := func() (out []string) {
		rows, err := s.db.Query("SELECT name FROM sqlite_master WHERE type = 'table' AND sql NOT LIKE 'CREATE VIRTUAL%' ORDER BY name")
		must(t, err)
		defer rows.Close()
		for rows.Next() {
			var n string
			must(t, rows.Scan(&n))
			out = append(out, n)
		}
		must(t, rows.Err())
		return out
	}()
	out := map[string]string{}
	for _, n := range names {
		rows, err := s.db.Query(`SELECT * FROM "` + n + `"`)
		if err != nil { // (a table of FTS5 that is not to be read as it is)
			continue
		}
		cols, err := rows.Columns()
		must(t, err)
		var lines []string
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			must(t, rows.Scan(ptrs...))
			lines = append(lines, fmt.Sprint(vals))
		}
		must(t, rows.Err())
		rows.Close()
		slices.Sort(lines)
		out[n] = strings.Join(lines, "\n")
	}
	return out
}

func TestAttackRefusedWriteLeavesNothing(t *testing.T) {
	// those of which the state is what refuses them (design-state.md 2.3, 11 and 12); the
	// others are left out, as a dump of the store for each entry takes long
	byState := []string{"WithdrawStartOn", "WithdrawMilestone", "WithdrawCreateFields", "CompleteCreate, a move left",
		"GitHubCreateMade, an issue", "RetryOp", "ResolveKeepLocal"}
	refused := map[string]int{}
	for _, c := range moveCases {
		if !slices.Contains(byState, c.name) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			s := newTestStore(t)
			for _, r := range seedMoves(t, s, c) {
				before := dumpStore(t, s)
				_, err := c.call(context.Background(), s, r)
				if err == nil {
					continue
				}
				if errors.Is(err, errOpState) {
					refused[c.name]++
				}
				after := dumpStore(t, s)
				for table, was := range before {
					if now := after[table]; now != was {
						t.Errorf("entry %d refused (%v), and %s changed:\n%s\nwas\n%s", r.id, err, table, now, was)
					}
				}
			}
		})
	}
	for _, name := range byState {
		if refused[name] == 0 {
			t.Errorf("%s: no entry was refused for its state", name)
		}
	}
}

// A write refused for the state is rolled back with what was written before it in the same
// transaction.
func TestAttackRefusedSaveRollsBackTheTransaction(t *testing.T) {
	s, op := moveStore(t, OpSending)
	before := dumpStore(t, s)
	op.State, op.LastError = OpPending, "new"
	err := s.tx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE tasks SET name = 'half' WHERE gid = 't1'"); err != nil {
			return err
		}
		return saveOp(context.Background(), tx, &op)
	})
	if !errors.Is(err, errOpState) {
		t.Fatal(err)
	}
	after := dumpStore(t, s)
	for table, was := range before {
		if now := after[table]; now != was {
			t.Errorf("%s changed:\n%s\nwas\n%s", table, now, was)
		}
	}
}
