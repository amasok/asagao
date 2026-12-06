package cli

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// With token = "gh", a logout with unsent GitHub changes tells the count and still leaves
// gh alone (Issue #139).
func TestAttackLogoutGitHubWithGHTellsDropped(t *testing.T) {
	authTestEnv(t, "[github]\ntoken = \"gh\"\n")
	withLocalStore(t)
	f := &fakeGitHubLogin{ghToken: "gho_fromgh"}
	if _, err := f.run(t, "", "auth", "status"); err != nil { // opens the store
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO outbox(kind, task_gid, payload, base, base_modified_at, state, conflict, created_at, place)
		VALUES('github.set_field', 'gh:PVTI_1', '{"project":"gh:PVT_1","field":"F_status","field_name":"Status","type":"single_select","value":"o_done","item_name":"item"}',
		'{}', '', 'failed', '', '2026-12-01T00:00:00Z', 'github')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	runs := f.ghRuns
	out, err := f.run(t, "", "auth", "logout", "--provider", "github")
	if err != nil || !strings.Contains(out, "Dropped GitHub changes not sent yet: 1") || !strings.Contains(out, "gh's login stays") || f.ghRuns != runs {
		t.Fatalf("logout: %v (gh runs %d)\n%s", err, f.ghRuns, out)
	}
	// A second logout has nothing to drop and says nothing of it.
	out, err = f.run(t, "", "auth", "logout", "--provider", "github")
	if err != nil || strings.Contains(out, "Dropped") {
		t.Fatalf("second logout: %v\n%s", err, out)
	}
}
