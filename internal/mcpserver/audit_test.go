package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/wire"
)

// auditLines reads the lines of the record at path (none when there is no file).
func auditLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<21), 1<<21)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		m["_size"] = float64(len(sc.Bytes()))
		out = append(out, m)
	}
	return out
}

// auditServer is an offline server whose store and tools record to path.
func auditServer(t *testing.T, path string) *Server {
	t.Helper()
	st := seedNumeric(t)
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	return &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups"), Audit: log}
}

// A write through MCP is recorded as the client that called, with the tool and the call.
func TestAuditMCPWriteIsTheClients(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	var out WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12"}, &out)
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	if l["event"] != "queued" || l["by"] != "mcp:claude-code" || l["tool"] != "update_task" || len(l["call"].(string)) != 16 {
		t.Fatalf("line = %v", l)
	}
	cs2, _ := l["changes"].(map[string]any)
	if c, _ := cs2["due_on"].(map[string]any); c["before"] != "2026-11-10" || c["after"] != "2026-11-12" {
		t.Fatalf("changes = %v", cs2)
	}
}

// A refused upload_attachment says which task it was for: its argument is task_gid, not
// task or gid as the other tools' (Issue #385).
func TestAuditRefusedUploadNamesItsTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	wantError(t, cs, "upload_attachment", map[string]any{"task_gid": "1002", "path": "/nowhere/a.txt"})
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	target, _ := ls[0]["target"].(map[string]any)
	if ls[0]["event"] != "refused" || target["kind"] != "task" || target["gid"] != "1002" {
		t.Errorf("line = %v", ls[0])
	}
}

// A write tool that fails having written nothing is refused, with its target as given and
// the reason; a huge target keeps the line small; a call on the local-only data alone, and
// a read tool, are not recorded.
func TestAuditMCPRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	wantError(t, cs, "update_task", map[string]any{"gid": "99999999", "due_on": "2026-11-12"})
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	l := ls[0]
	tg, _ := l["target"].(map[string]any)
	r, _ := l["reason"].(map[string]any)
	if l["event"] != "refused" || l["by"] != "mcp:claude-code" || l["tool"] != "update_task" || l["call"] == nil ||
		tg["kind"] != "task" || tg["gid"] != "99999999" || r["code"] != "not_found" || r["message"] == "" {
		t.Fatalf("line = %v", l)
	}

	huge := strings.Repeat("9", 1<<20)
	wantError(t, cs, "update_task", map[string]any{"gid": huge, "due_on": "2026-11-12"})
	ls = auditLines(t, path)
	if len(ls) != 2 || ls[1]["event"] != "refused" || ls[1]["_size"].(float64) > 4096 {
		t.Fatalf("huge: %d lines, last %v", len(ls), ls[len(ls)-1]["_size"])
	}

	wantError(t, cs, "update_task", map[string]any{"gid": "desk:nothing", "name": "x"})
	wantError(t, cs, "get_task", map[string]any{"gid": "99999999", "offline": true})
	if ls := auditLines(t, path); len(ls) != 2 {
		t.Fatalf("local-only or read calls recorded: %v", ls[2:])
	}
}

// A call that queued something before its error is not refused (no second line for it).
func TestAuditMCPNoRefusedAfterAWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s := auditServer(t, path)
	notes := &auditNotes{}
	ctx := s.auditCall(context.Background(), "update_task", "", notes)
	_ = (*audit.Log)(nil).Write(ctx, audit.Record{Event: audit.EventQueued}) // a line of the call
	s.auditDone(ctx, "update_task", nil, nil, errors.New("failed after"), notes)
	if ls := auditLines(t, path); len(ls) != 0 {
		t.Fatalf("lines = %v", ls)
	}
	ctx = s.auditCall(context.Background(), "update_task", "", notes)
	s.auditDone(ctx, "update_task", nil, nil, errors.New("failed before"), notes)
	if ls := auditLines(t, path); len(ls) != 1 || ls[0]["event"] != "refused" {
		t.Fatalf("lines = %v", ls)
	}
}

// When the record cannot be written, the write goes ahead and its answer says so in note.
func TestAuditMCPCannotWriteIsANote(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-such-folder", "audit.log")
	cs := connectAs(t, auditServer(t, path), "claude-code")
	var out WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "1002", "due_on": "2026-11-12"}, &out)
	if !strings.Contains(out.Note, path) {
		t.Fatalf("note = %q", out.Note)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": "99999999", "due_on": "2026-11-12"}, path)
}
