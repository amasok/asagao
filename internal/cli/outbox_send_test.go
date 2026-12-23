package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
)

// asagao outbox send (outbox_send.go, Issue #331): the changes given and what they need.

// newSendCLI has queued, in this order: a name of 1001, a task made, a comment on it. It
// gives the ids of the entries.
func newSendCLI(t *testing.T, cfg string) (*approvalCLI, []int64) {
	t.Helper()
	a := newApprovalCLI(t, cfg, 0o600, "")
	st, err := openStore(t, context.Background(), a.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.SetMeGID(ctx, "1001"); err != nil { // (every answer of the fake is 1001)
		t.Fatal(err)
	}
	if err := st.UpdateTaskLocal(ctx, "1001", map[string]any{"name": "豆乳を買う"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	g, err := st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddCommentLocal(ctx, g, "続き", store.UserRef{GID: "me"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	ops, err := st.ListOps(ctx)
	if err != nil || len(ops) != 3 {
		t.Fatalf("%+v %v", ops, err)
	}
	return a, []int64{ops[0].ID, ops[1].ID, ops[2].ID}
}

func (a *approvalCLI) wrote() (out []string) {
	for _, c := range a.calls() {
		if !strings.HasPrefix(c, "GET ") {
			out = append(out, c)
		}
	}
	return out
}

func TestOutboxSend(t *testing.T) {
	// it changes nothing in what is sent: the approvals do not refuse it
	for _, cfg := range []string{"", reqCfg} {
		a, ids := newSendCLI(t, cfg)
		out, err := a.run("--json", "outbox", "send", fmt.Sprint(ids[2]))
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		var r sendJSON
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if len(r.Sent) != 1 || r.Sent[0].ID != ids[2] || len(r.Needed) != 1 || r.Needed[0].ID != ids[1] || r.Remaining != 1 {
			t.Errorf("%s", out)
		}
		if got := a.wrote(); len(got) != 2 || got[0] != "POST /tasks" || slices.Contains(got, "PUT /tasks/1001") {
			t.Errorf("Asana got %q", got)
		}
	}
	a, ids := newSendCLI(t, "")
	out, err := a.run("outbox", "send", fmt.Sprint(ids[0]))
	if err != nil || !strings.Contains(out, "1 change sent; 2 left") {
		t.Errorf("%v %q", err, out)
	}
}

func TestOutboxSendDryRun(t *testing.T) {
	a, ids := newSendCLI(t, "")
	out, err := a.run("outbox", "send", fmt.Sprint(ids[2]), "--dry-run")
	if err != nil || !strings.Contains(out, "(needed first)") || !strings.Contains(out, "sends the other 1") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = a.run("--json", "outbox", "send", fmt.Sprint(ids[2]), "--dry-run")
	var r sendJSON
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || !r.DryRun || len(r.Sent) != 1 || len(r.Needed) != 1 || r.Remaining != 1 {
		t.Errorf("%v\n%s", err, out)
	}
	if c := a.calls(); len(c) != 0 {
		t.Errorf("Asana got %q", c)
	}
	if left := cliOps(t, a.dbPath); len(left) != 3 {
		t.Errorf("left %v", opKinds(left))
	}
}

// What cannot be sent is an error (the exit code), and nothing is sent.
func TestOutboxSendRefusals(t *testing.T) {
	ctx := context.Background()
	a, ids := newSendCLI(t, "")
	st := a.store()
	if err := st.MarkOpFailed(ctx, ids[1], errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, want string }{
		{"x", "x"},
		{"999", "#999 is not an unsent change"},
		{fmt.Sprint(ids[1]), "decide what to do with it first"},
		{fmt.Sprint(ids[2]), "Settle this first"},
	} {
		for _, extra := range [][]string{nil, {"--dry-run"}} {
			out, err := a.run(append([]string{"outbox", "send", c.id}, extra...)...)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s %v: %v\n%s", c.id, extra, err, out)
			}
		}
	}
	out, err := a.run("--json", "outbox", "send", fmt.Sprint(ids[2]))
	if err == nil || !strings.Contains(out, `"blocked"`) || !strings.Contains(out, string(outbox.KindCreateTask)) {
		t.Errorf("%v\n%s", err, out)
	}
	if got := a.wrote(); len(got) != 0 {
		t.Errorf("Asana got %q", got)
	}
}

// Without a connection it stays queued, and the exit code says so.
func TestOutboxSendOffline(t *testing.T) {
	a, ids := newSendCLI(t, "")
	a.url = "http://127.0.0.1:1"
	out, err := a.run("--json", "outbox", "send", fmt.Sprint(ids[0]))
	if err == nil || !strings.Contains(out, `"waiting"`) || !strings.Contains(out, `"reason"`) {
		t.Errorf("%v\n%s", err, out)
	}
	if left := cliOps(t, a.dbPath); len(left) != 3 {
		t.Errorf("left %v", opKinds(left))
	}
}
