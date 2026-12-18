package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// The TUI says who it is but no tool: what it resolves is written with resolve_outbox
// (not the entry's kind); an entry point that says its tool keeps it.
func TestResolveRecordsTheTool(t *testing.T) {
	for _, tc := range []struct {
		name string
		who  audit.Who
		tool string
	}{
		{"tui", audit.Who{By: "tui"}, "resolve_outbox"},
		{"cli", audit.Who{By: "cli", Tool: "outbox resolve"}, "outbox resolve"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := resolveStore(t)
			id := queue(t, st, store.OpUpdateTask)
			path := filepath.Join(t.TempDir(), "audit.log")
			st.SetAudit(audit.New("tui", func() (settings.AuditConfig, error) {
				return settings.AuditConfig{File: path}, nil
			}))
			o := &app.Outbox{Store: st}
			if _, err := o.Resolve(app.DecideApproval(audit.WithWho(context.Background(), tc.who), false, tc.who.By, tc.who.Tool, ""), id, app.Discard); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var ls []map[string]any
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				var m map[string]any
				if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
					t.Fatal(err)
				}
				ls = append(ls, m)
			}
			r, _ := ls[0]["reason"].(map[string]any)
			if len(ls) != 1 || ls[0]["result"] != "discarded" || r["code"] != "user_discarded" ||
				ls[0]["by"] != tc.who.By || ls[0]["tool"] != tc.tool {
				t.Fatalf("lines = %v", ls)
			}
		})
	}
}
