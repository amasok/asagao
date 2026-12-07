package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cliRaw(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// --dry-run makes no line, whether it succeeds or fails, wherever the flag stands.
func TestAuditAttackCLIDryRunWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	for _, args := range [][]string{
		{"task", "complete", "1001", "--dry-run"},
		{"task", "complete", "--dry-run", "1001"},
		{"task", "complete", "99999999", "--dry-run"},
		{"task", "tag", "1001", "nosuchtag", "--dry-run"},
	} {
		_, _, _ = runAuditCLI(t, args...)
		if raw := cliRaw(t, path); raw != "" {
			t.Fatalf("%v wrote %s", args, raw)
		}
	}
	// and the real write afterwards still works (the copy did not leave state behind)
	if _, stderr, err := runAuditCLI(t, "task", "complete", "1001"); err != nil {
		t.Fatalf("%v %s", err, stderr)
	}
	if ls := cliAuditLines(t, path); len(ls) != 1 || ls[0]["event"] != "queued" {
		t.Fatalf("lines = %v", ls)
	}
}

// A command that changes nothing (already as asked) succeeds with no refused line, and a
// repeated failure is a refused line each time with its own call.
func TestAuditAttackCLIRepeatedCalls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	for i := 0; i < 2; i++ {
		_, _, _ = runAuditCLI(t, "task", "complete", "99999999")
	}
	ls := cliAuditLines(t, path)
	if len(ls) != 2 || ls[0]["call"] == ls[1]["call"] {
		t.Fatalf("lines = %v", ls)
	}
	for _, l := range ls {
		if l["event"] != "refused" {
			t.Fatalf("line = %v", l)
		}
	}
}

// A huge or control-laden first argument keeps a refused line to one small line.
func TestAuditAttackCLIHugeTarget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	huge := strings.Repeat("9\n\x1b[31m", 300000)
	_, _, err := runAuditCLI(t, "task", "complete", huge)
	if err == nil {
		t.Fatal("no error")
	}
	raw := cliRaw(t, path)
	if strings.Count(raw, "\n") != 1 || len(raw) > 64<<10 {
		t.Fatalf("%d lines, %d bytes", strings.Count(raw, "\n"), len(raw))
	}
	for _, bad := range []string{"\x1b", "\r"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("raw %q in the record", bad)
		}
	}
}

// The actor of the process (ASAGAO_ACTOR) cannot break the line either.
func TestAuditAttackCLIActorCannotForge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	t.Setenv("ASAGAO_ACTOR", "x\n{\"event\":\"result\"}\x1b")
	_, _, _ = runAuditCLI(t, "task", "complete", "1001")
	raw := cliRaw(t, path)
	if strings.Count(raw, "\n") != 1 || strings.Contains(raw, "\x1b") {
		t.Fatalf("record = %q", raw)
	}
}

// A read command and a local-only (desk:) command never make a line.
func TestAuditAttackCLIReadsAndDesk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	auditCLIEnv(t, path)
	for _, args := range [][]string{
		{"task", "show", "1001"},
		{"task", "list"},
		{"task", "complete", "desk:none"},
		{"task", "rm", "desk:none"},
		{"comment", "add", "desk:none", "hi"},
	} {
		_, _, _ = runAuditCLI(t, args...)
	}
	if raw := cliRaw(t, path); raw != "" {
		t.Fatalf("record = %s", raw)
	}
}
