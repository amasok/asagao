package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

// asagao outbox send with bad ids and with another asagao sending (Issue #331).

// One bad id among good ones: nothing is sent.
func TestAttackOutboxSendOneBadID(t *testing.T) {
	a, ids := newSendCLI(t, "")
	for _, bad := range []string{"0", "-1", "999", "9223372036854775808", "1;2"} {
		out, err := a.run("outbox", "send", fmt.Sprint(ids[0]), "--", bad)
		if err == nil {
			t.Errorf("%q: no error\n%s", bad, out)
		}
	}
	if got := a.wrote(); len(got) != 0 {
		t.Errorf("Asana got %q", got)
	}
}

// While another asagao sends, nothing is sent, the exit code says so, and the JSON has the
// change as waiting, not sent.
func TestAttackOutboxSendBusy(t *testing.T) {
	a, ids := newSendCLI(t, "")
	st, err := openStore(t, context.Background(), a.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	unlock, err := st.TryLockPush()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	out, err := a.run("--json", "outbox", "send", fmt.Sprint(ids[2]), fmt.Sprint(ids[2]))
	var r sendJSON
	if err == nil || json.Unmarshal([]byte(out), &r) != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(r.Sent) != 0 || len(r.Needed) != 0 || len(r.Waiting) != 2 || r.Remaining != 3 {
		t.Errorf("%s", out)
	}
	if got := a.wrote(); len(got) != 0 {
		t.Errorf("Asana got %q", got)
	}
}
