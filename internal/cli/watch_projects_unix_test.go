package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #292 (openspec/changes/archive/2026-12-18-approval-events design 6 章, 12 章の 6): watch, local
// activity and task changes narrowed by --project.

func TestWatchProject(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "project", "create", "作業メモA", "--local-only")
	mustRun(t, "--json", "project", "create", "作業メモB", "--local-only")
	from := newestSeq(t)
	mustRun(t, "--json", "task", "create", "in A", "--local-only", "--project", "作業メモA")
	mustRun(t, "--json", "task", "create", "in B", "--local-only", "--project", "作業メモB")
	mustRun(t, "--json", "task", "create", "in B too", "--local-only", "--project", "作業メモB")
	newest := newestSeq(t)
	state := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(state, []byte(`{"local":`+seqText(from)+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// only A's line; the state goes past B's lines
	out, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--state", state, "--project", "作業メモA")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	lines := watchLines(t, out)
	if len(lines) != 1 || lines[0].Seq != from+1 || len(lines[0].ProjectGIDs) != 1 || !strings.HasPrefix(lines[0].ProjectGIDs[0], "desk:") {
		t.Fatalf("lines %+v", lines)
	}
	if b, _ := os.ReadFile(state); string(b) != `{"local":`+seqText(newest)+"}\n" {
		t.Errorf("state %q, want local %d", b, newest)
	}
	// a run that prints nothing still saves where it read up to
	if err := os.WriteFile(state, []byte(`{"local":`+seqText(from+1)+"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--state", state, "--project", "作業メモA")
	if err != nil || out != "" {
		t.Fatalf("nothing of A: %v %q", err, out)
	}
	if b, _ := os.ReadFile(state); string(b) != `{"local":`+seqText(newest)+"}\n" {
		t.Errorf("state %q, want local %d (rows left out are read)", b, newest)
	}
	// both: either one's lines
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--after", seqText(from), "--project", "作業メモA", "--project", "作業メモB")
	if lines := watchLines(t, out); err != nil || len(lines) != 3 {
		t.Errorf("A or B: %v %+v", err, lines)
	}

	// local activity and task changes take it too
	page := decode[usecase.LocalActivityPage](t, first(mustRun(t, "--json", "local", "activity", "--after", seqText(from), "--project", "作業メモB")))
	if len(page.Items) != 2 || page.NextAfter != newest {
		t.Errorf("local activity B: %+v", page)
	}
	if _, _, err := runCLISplit(t, "--json", "task", "changes", "--project", "作業メモA"); err != nil {
		t.Errorf("task changes --project: %v", err)
	}

	// not found, too many, too long, a control character: refused
	eleven := []string{"watch", "--once"}
	for range 11 {
		eleven = append(eleven, "--project", "作業メモA")
	}
	for _, args := range [][]string{
		{"watch", "--once", "--project", "no such project"},
		{"watch", "--once", "--project", "desk:0000000000000000"},
		{"local", "activity", "--project", "no such project"},
		{"task", "changes", "--project", "desk:0000000000000000"},
		{"local", "activity", "--project", strings.Repeat("x", 257)},
		{"task", "changes", "--project", "a\x1b]0;x\x07"},
		eleven,
	} {
		if _, _, err := runWatch(t, nil, nil, args...); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
}

func first(a, _ string) string { return a }

// The text line of an approval's outcome (design 3.3): the task, where it went, the approval.
func TestActivityLineApproval(t *testing.T) {
	it := usecase.LocalActivityItem{Seq: 1051, At: "2026-12-18T03:04:05Z", By: desk.ByWeb, Op: string(desk.ActionApprovalSent),
		ApprovalID: "apv_abcdefghijklmnopqrst", Kind: "send_to_asana", TaskGID: "desk:8f3a1c0e5b7d2a94", SentTo: "1209876543210"}
	c := activityLine(i18n.Ja, it, time.UTC)
	if c[2] != "Web" || c[3] != "承認して送った" || c[4] != "desk:8f3a1c0e5b7d2a94 → 1209876543210  apv_abcdefghijklmnopqrst" {
		t.Errorf("line %q", c)
	}
	for _, op := range []desk.Action{desk.ActionApprovalRejected, desk.ActionApprovalFailed, desk.ActionApprovalHeld} {
		it := usecase.LocalActivityItem{Op: string(op), By: desk.BySystem, ApprovalID: "apv_x", TaskGID: "1"}
		if c := activityLine(i18n.En, it, time.UTC); c[3] == string(op) || c[4] != "1  apv_x" {
			t.Errorf("%s: %q", op, c)
		}
	}
	if w := activityLine(i18n.En, usecase.LocalActivityItem{Op: string(desk.ActionApprovalSent)}, time.UTC)[3]; w != "approved and sent" {
		t.Errorf("English word of approval_sent: %q", w)
	}
}
