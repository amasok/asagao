package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/wire"
)

// resolve_outbox refused writes one refused line whatever the reason (#383): the approvals
// became required after the server started (the tool is listed, and refuses itself), they
// were from the start (the tool is hidden), or there is no such entry.
func TestAuditResolveOutboxRefused(t *testing.T) {
	approval := func(v string) {
		t.Helper()
		if err := os.WriteFile(config.FilePath(), []byte("[write]\napproval = \""+v+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, atStart, later, code string
	}{
		{"required later", "off", "required", ""},
		{"required from the start", "required", "required", ""},
		{"no such entry", "off", "off", audit.ReasonNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, "[write]\napproval = \""+tc.atStart+"\"\n", 0o600)
			st := seed(t)
			path := filepath.Join(t.TempDir(), "audit.log")
			log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
			st.SetAudit(log)
			s := &Server{App: wire.UseCases(st), Tools: toolSet(t, "all"), Audit: log}
			cs := connectAsEn(t, s, "claude-code")
			approval(tc.later)
			wantError(t, cs, "resolve_outbox", map[string]any{"id": 999, "action": "discard"})
			ls := auditLines(t, path)
			if len(ls) != 1 {
				t.Fatalf("lines = %v", ls)
			}
			r, _ := ls[0]["reason"].(map[string]any)
			if ls[0]["event"] != "refused" || ls[0]["tool"] != "resolve_outbox" || ls[0]["by"] != "mcp:claude-code" ||
				r["code"] == "" || tc.code != "" && r["code"] != tc.code {
				t.Errorf("line = %v", ls[0])
			}
			if ops, err := st.ListOps(context.Background()); err != nil || len(ops) != 0 {
				t.Errorf("ops = %v, %v", ops, err)
			}
		})
	}
}
