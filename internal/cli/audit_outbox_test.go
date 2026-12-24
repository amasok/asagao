package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// The outbox commands that end having written nothing are recorded as refused, one line
// each, as every command that writes to Asana (#383); a dry run is not, nor is list.
func TestAuditCLIRefusedOutbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	for _, tc := range []struct{ tool, args, code string }{
		{"outbox send", "outbox send 999", "other"},
		{"outbox retry", "outbox retry 999", "not_found"},
		{"outbox resolve", "outbox resolve 999 --keep local", "not_found"},
		{"outbox discard", "outbox discard 999", "not_found"},
		{"outbox discard", "--require-approval outbox discard 999", "other"},
	} {
		before := len(cliAuditLines(t, path))
		if _, _, err := runAuditCLI(t, strings.Fields(tc.args)...); err == nil {
			t.Fatalf("%s: no error", tc.args)
		}
		ls := cliAuditLines(t, path)[before:]
		if len(ls) != 1 {
			t.Errorf("%s: lines = %v", tc.args, ls)
			continue
		}
		if r, _ := ls[0]["reason"].(map[string]any); ls[0]["event"] != "refused" || ls[0]["tool"] != tc.tool || r["code"] != tc.code {
			t.Errorf("%s: line = %v", tc.args, ls[0])
		}
	}
	before := len(cliAuditLines(t, path))
	_, _, _ = runAuditCLI(t, "outbox", "discard", "999", "--dry-run")
	_, _, _ = runAuditCLI(t, "outbox", "list")
	if ls := cliAuditLines(t, path)[before:]; len(ls) != 0 {
		t.Errorf("a dry run or list was recorded: %v", ls)
	}
}

// An outbox send that began sending was not refused, whatever became of it: without a
// connection the change stays queued, and with the answer lost it may be in Asana. One
// stopped before that (a change it needs failed) was.
func TestAuditCLIOutboxSendTriedIsNotRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	a, ids := newSendCLI(t, "[audit]\nfile = "+jsonString(path)+"\n")
	send := func(url string, id int64) []map[string]any {
		t.Helper()
		w := testWiring()
		w.Audit = wire.Audit()
		cmd := newRoot(&app{wiring: w, baseURL: url})
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"outbox", "send", fmt.Sprint(id)})
		before := len(cliAuditLines(t, path))
		if err := cmd.ExecuteContext(context.Background()); err == nil {
			t.Fatalf("no error: %s", out.String())
		}
		return cliAuditLines(t, path)[before:]
	}

	if ls := send(unreachableAsana(t), ids[1]); len(ls) != 0 {
		t.Errorf("offline: %v", ls)
	}

	var posts atomic.Int32
	lost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			posts.Add(1)
			panic(http.ErrAbortHandler) // it arrived; the answer does not
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"gid":"1001","name":"me"}}`))
	}))
	defer lost.Close()
	if ls := send(lost.URL, ids[1]); len(ls) != 0 || posts.Load() == 0 {
		t.Errorf("answer lost (%d arrived): %v", posts.Load(), ls)
	}

	if err := a.store().MarkOpFailed(context.Background(), ids[1], errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if ls := send(a.url, ids[2]); len(ls) != 1 || ls[0]["event"] != "refused" || ls[0]["tool"] != "outbox send" {
		t.Errorf("blocked: %v", ls)
	}
}

// Every command outboxWrites names is one there is, and none of them takes a lane.
func TestOutboxWritesAreCommands(t *testing.T) {
	root := newRoot(&app{})
	for _, words := range outboxWrites {
		c, _, err := root.Find(strings.Fields(words))
		if err != nil || commandWords(c) != words || c.Annotations[annWrite] != "outbox" || laneQueues(c) {
			t.Errorf("%s: found %q, %v, %v", words, commandWords(c), c.Annotations, err)
		}
	}
}
