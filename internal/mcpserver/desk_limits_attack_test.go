package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// #115 through MCP: text over the limits is refused for a local-only task, the limit
// itself is accepted, and a refused write to a deleted task leaves no backup of its text.
func TestDeskLimitsAttackMCP(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	cs := connectAs(t, s, "claude-code")

	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": strings.Repeat("名", desk.MaxNameLen), "local_only": true}, &w)
	wantError(t, cs, "create_task", map[string]any{"name": strings.Repeat("名", desk.MaxNameLen+1), "local_only": true})
	wantError(t, cs, "create_task", map[string]any{"name": "n", "notes": strings.Repeat("あ", desk.MaxTextLen+1), "local_only": true})
	wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "name": strings.Repeat("a", desk.MaxNameLen+1)})
	wantError(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "notes": strings.Repeat("a", desk.MaxTextLen+1)})
	wantError(t, cs, "add_comment", map[string]any{"gid": w.TaskGID, "text": strings.Repeat("a", desk.MaxTextLen+1)})
	mustCall(t, cs, "add_comment", map[string]any{"gid": w.TaskGID, "text": strings.Repeat("あ", desk.MaxTextLen)}, nil)

	// a task that is gone: refused for the length, nothing kept in a backup file
	var gone WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "消える", "local_only": true}, &gone)
	mustCall(t, cs, "delete_task", map[string]any{"gid": gone.TaskGID}, nil)
	huge := strings.Repeat("SECRETTEXT", desk.MaxTextLen/10+10)
	wantError(t, cs, "update_task", map[string]any{"gid": gone.TaskGID, "notes": huge})
	wantError(t, cs, "add_comment", map[string]any{"gid": gone.TaskGID, "text": huge})
	filepath.WalkDir(s.BackupDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "SECRETTEXTSECRETTEXTSECRETTEXT") {
				t.Errorf("%s holds the refused long text", p)
			}
		}
		return nil
	})
}
