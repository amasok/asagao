package store

import (
	"context"
	"testing"
)

// GitHubOutboxRemaining counts pending and sending, not entries awaiting an approval,
// not Asana's (Issue #272).
func TestGitHubOutboxRemainingCounts(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		set  string
		want int
	}{
		{"pending", ``, 1},
		{"sending", `UPDATE outbox SET state = 'sending' WHERE place = 'github'`, 1},
		{"awaiting approval", `UPDATE outbox SET approval_id = 'apv_aaaaaaaaaaaaaaaaaaaa' WHERE place = 'github'`, 0},
		{"sending with approval", `UPDATE outbox SET state = 'sending', approval_id = 'apv_x' WHERE place = 'github'`, 0},
		{"conflict", `UPDATE outbox SET state = 'conflict' WHERE place = 'github'`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestStore(t)
			projectWithStatus(t, st, "O_a", testNow)
			must(t, st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "renamed"}, testNow)) // Asana's entry
			queue(t, st, statusWrite("O_b"))
			if tc.set != "" {
				if _, err := st.db.ExecContext(ctx, tc.set); err != nil {
					t.Fatal(err)
				}
			}
			n, err := st.GitHubOutboxRemaining(ctx)
			must(t, err)
			if n != tc.want {
				t.Fatalf("remaining = %d, want %d", n, tc.want)
			}
		})
	}
	st := newTestStore(t)
	if n, err := st.GitHubOutboxRemaining(ctx); err != nil || n != 0 {
		t.Fatalf("empty: %d, %v", n, err)
	}
}
