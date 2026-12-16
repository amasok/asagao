package cli

import (
	"context"
	"strings"
	"testing"
	"time"
)

// sync --pull-only with nothing queued says nothing of what it left (no first line).
func TestSyncPullOnlyNothingQueued(t *testing.T) {
	_, _, run := onlineDesk(t)
	out, errOut, err := run("sync", "--pull-only")
	if err != nil {
		t.Fatalf("sync --pull-only: %v\n%s%s", err, out, errOut)
	}
	if strings.Contains(out+errOut, "Pull only") || strings.Contains(out+errOut, "not sent yet") {
		t.Errorf("a line about what was left:\n%s%s", out, errOut)
	}
}

// sync --pull-only (Issue #272) sends none of the changes not sent yet: they stay queued,
// the first line says how many, and --json has them in push.remaining.
func TestSyncPullOnlyLeavesQueued(t *testing.T) {
	path, fake, run := onlineDesk(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(context.Background(), "t1", map[string]any{"completed": true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	st.Close()
	writes := func() []string {
		var w []string
		for _, r := range fake.requests() {
			if !strings.HasPrefix(r, "GET ") {
				w = append(w, r)
			}
		}
		return w
	}

	out, errOut, err := run("sync", "--pull-only")
	if err != nil {
		t.Fatalf("sync --pull-only: %v\n%s%s", err, out, errOut)
	}
	if first, _, _ := strings.Cut(out, "\n"); first != "Pull only: 1 change(s) not sent yet were left as they are (send them with `asagao sync`)" {
		t.Errorf("first line = %q\n%s", first, out)
	}
	out, _, err = run("--json", "sync", "--pull-only")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"remaining": 1`) {
		t.Errorf("--json lacks push.remaining 1:\n%s", out)
	}
	if w := writes(); len(w) != 0 {
		t.Fatalf("sync --pull-only wrote to Asana: %v", w)
	}
	st, err = openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, err := st.ListOps(context.Background()); err != nil || len(ops) != 1 {
		t.Fatalf("outbox = %d entries, %v; want the 1 queued", len(ops), err)
	}
}
