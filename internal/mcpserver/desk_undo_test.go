package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
)

// list_local_activity tells neither what a change replaced nor that it is kept (Issue #329).
func TestListLocalActivityHasNoBefore(t *testing.T) {
	s, db := activityStore(t)
	if _, err := db.Exec(`UPDATE desk_activity SET before = '[{"field":"notes","before":"BEFORE-MARK","after_hash":"aa"}]'`); err != nil {
		t.Fatal(err)
	}
	res := call(t, connectEn(t, s), "list_local_activity", map[string]any{}, nil)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if out := string(b); !strings.Contains(out, "complete_task") || strings.Contains(out, "BEFORE-MARK") ||
		strings.Contains(out, "after_hash") || strings.Contains(out, "before") {
		t.Errorf("list_local_activity: %s", out)
	}
}
