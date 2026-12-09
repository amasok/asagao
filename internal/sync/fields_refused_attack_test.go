package sync

import (
	"context"
	"net/http"
	"testing"
)

// Issue #231: 402 -> success -> 402 -> 5xx. The flag follows the last answer that is
// 402 or success; a 5xx (retry later) keeps what was there.
func TestAttackRefusedFlagFlips(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t)
	step := func(status int, want bool, label string) {
		t.Helper()
		fs.settings = status
		if err := s.Puller().syncCustomFields(ctx, "p1", true); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got, err := st.ProjectCustomFieldsRefused(ctx, "p1"); err != nil || got != want {
			t.Fatalf("%s: refused = %v %v, want %v", label, got, err, want)
		}
	}
	step(http.StatusPaymentRequired, true, "402")
	step(0, false, "success")
	step(http.StatusPaymentRequired, true, "402 again")
	step(http.StatusInternalServerError, true, "5xx keeps the flag")
	step(http.StatusUnauthorized, true, "401 keeps the flag")
	step(http.StatusForbidden, false, "403 forgets it (not a plan problem)")
}

// A not-full sync of a project whose settings were fetched does not ask again, so it does
// not change the flag.
func TestAttackRefusedFlagNotFullKeeps(t *testing.T) {
	ctx := context.Background()
	fs, s, st := setupFieldPush(t)
	fs.settings = http.StatusPaymentRequired
	if err := s.Puller().syncCustomFields(ctx, "p1", true); err != nil {
		t.Fatal(err)
	}
	fs.settings = 0
	if err := s.Puller().syncCustomFields(ctx, "p1", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ProjectCustomFieldsRefused(ctx, "p1"); !got {
		t.Fatal("a partial sync does not refetch, so the flag stays")
	}
}
