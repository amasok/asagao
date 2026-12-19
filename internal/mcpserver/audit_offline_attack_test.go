package mcpserver

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// A write that stopped before connecting (no login, login replaced) ends as one refused
// line with the reason offline in MCP too, wrapped or not (Issue #202).
func TestAuditMCPOfflineBeforeConnectingAttack(t *testing.T) {
	for name, err := range map[string]error{
		"not logged in":        readmodel.ErrNotLoggedIn,
		"wrapped":              fmt.Errorf("send: %w", readmodel.ErrNotLoggedIn),
		"login replaced":       readmodel.ErrLoginReplaced,
		"login replaced, wrap": fmt.Errorf("x: %w", readmodel.ErrLoginReplaced),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.log")
			s := auditServer(t, path)
			notes := &auditNotes{}
			ctx := s.auditCall(context.Background(), "update_task", "", notes)
			s.auditDone(ctx, "update_task", nil, nil, err, notes)
			ls := auditLines(t, path)
			if len(ls) != 1 {
				t.Fatalf("lines = %v", ls)
			}
			r, _ := ls[0]["reason"].(map[string]any)
			if ls[0]["event"] != "refused" || r["code"] != "offline" {
				t.Fatalf("line = %v", ls[0])
			}
		})
	}
}
