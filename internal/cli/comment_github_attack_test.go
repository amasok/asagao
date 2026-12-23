package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/xdg"
)

// The marker of a comment queued, lost, listed, tried again and discarded is in nothing the
// CLI prints.
func TestCommentGitHubAttackMarkerNowhere(t *testing.T) {
	f := commentGitHubEnv(t, "agent")
	setRepos(t, "amasok/asagao", "")
	add := []string{"comment", "add", "gh:PVTI_1", "本文です"}
	var printed []string
	run := func(args ...string) string {
		out, err := runPR(t, f, args...)
		if err != nil {
			out += "\nerror: " + err.Error()
		}
		printed = append(printed, strings.Join(args, " ")+"\n"+out)
		return out
	}
	run(append(add, "--dry-run", "--json")...)
	f.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2030-01-01T00:00:00Z","cost":1}}`)
	f.Fail("AddComment", 502, "bad gateway")
	run(append(add, "--json")...)
	q := githubCommentsQueued(t)
	if len(q) != 1 {
		t.Fatalf("queued %d: %v", len(q), printed)
	}
	list := run("outbox", "list")
	run("outbox", "list", "--json")
	run("status", "--json")
	st, err := openStore(t, t.Context(), filepath.Join(xdg.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	ops, err := st.PendingGitHubOps(t.Context())
	st.Close()
	if err != nil || len(ops) != 1 {
		t.Fatal(ops, err)
	}
	id := strconv.FormatInt(ops[0].ID, 10)
	if !strings.Contains(list, "amasok/asagao#142") {
		t.Errorf("not listed: %s", list)
	}
	run("outbox", "retry", id, "--dry-run", "--json")
	run("outbox", "discard", id, "--dry-run", "--json")
	run("outbox", "discard", id, "--dry-run")
	run("outbox", "discard", id)
	run("outbox", "discards")
	run("outbox", "discards", "--json")
	for _, out := range printed {
		if strings.Contains(out, "asagao:send") || strings.Contains(out, q[0].Marker) {
			t.Errorf("shows the marker: %s", out)
		}
	}
	if n := len(githubCommentsQueued(t)); n != 0 {
		t.Errorf("%d left after the discard: %v", n, printed)
	}
}

// With the audit log on, the comment is recorded without its marker (design-327.md 2 章).
func TestCommentGitHubAttackMarkerNotInAuditLog(t *testing.T) {
	f := commentGitHubEnv(t, "agent")
	log := filepath.Join(t.TempDir(), "audit.jsonl")
	setRepos(t, "amasok/asagao", "[audit]\nfile = \""+log+"\"\ntext = \"full\"\n")
	add := []string{"comment", "add", "gh:PVTI_1", "本文です"}
	if out, err := runPR(t, f, append(add, "--dry-run")...); err != nil {
		t.Fatal(err, out)
	}
	f.Answer("Viewer", `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2030-01-01T00:00:00Z","cost":1}}`)
	f.Answer("AddComment", `{"addComment":{"commentEdge":{"node":{"id":"IC_1"}}}}`)
	if out, err := runPR(t, f, add...); err != nil {
		t.Fatal(err, out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "本文です") {
		t.Fatalf("not recorded: %s", b)
	}
	if strings.Contains(string(b), "asagao:send") {
		t.Errorf("the audit log holds the marker:\n%s", b)
	}
}
