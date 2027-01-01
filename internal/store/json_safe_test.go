package store

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/termsafe"
)

// A control character that is an escape in the JSON of a column is none to the driver: it
// goes where the JSON is read.
func TestJSONColumnsReadWithoutControlCharacters(t *testing.T) {
	applied, err := ParseAgentChatApplied(`[{"n":1,"hash":"h","gid":"1","by":"a\u001b[8mb\u202ec"}]`)
	if err != nil || len(applied) != 1 || applied[0].By != "a[8mbc" {
		t.Errorf("a turn's applied: %+v %v", applied, err)
	}

	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "O_a", testNow)
	q := queue(t, st, statusWrite("O_b"))
	must(t, st.CompleteGitHubField(ctx, q[0].ID, testNow.Add(time.Minute)))
	if _, err := st.db.ExecContext(ctx, `UPDATE gh_state SET value = replace(value, 'O_b', 'O\u001b[8m_b') WHERE key LIKE 'sent:%'`); err != nil {
		t.Fatal(err)
	}
	projectWithStatus(t, st, "O_a", testNow.Add(2*time.Minute))
	if got := itemOption(t, st, "gh:PVTI_1"); got != "O[8m_b" || !termsafe.Safe(got) {
		t.Errorf("a value sent: %q", got)
	}
}
