package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// The outbox commands that end having written nothing are recorded as refused, one line
// each, as every command that writes to Asana (#383); a dry run is not, nor is list.
func TestAuditCLIRefusedOutbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	for _, tc := range []struct{ tool, args string }{
		{"outbox send", "outbox send 999"},
		{"outbox retry", "outbox retry 999"},
		{"outbox resolve", "outbox resolve 999 --keep local"},
		{"outbox discard", "outbox discard 999"},
		{"outbox discard", "--require-approval outbox discard 999"},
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
		if r, _ := ls[0]["reason"].(map[string]any); ls[0]["event"] != "refused" || ls[0]["tool"] != tc.tool || r["code"] == "" {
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
