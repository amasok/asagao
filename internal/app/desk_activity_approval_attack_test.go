package app_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
)

// Issue #292 (design 3.1・10・12 章 7・8): an approval's row, and a row from before, as read
// from outside.
func TestAttackLocalActivityApprovalRowJSON(t *testing.T) {
	e := newActEnv(t)
	ins := `INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids, sent_to, approval_id, approval_kind)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	for _, r := range [][]any{
		{actAt, "system", "approval_failed", "desk:t", "", "SECRET-SUMMARY", `["desk:p","111"]`, "777", "apv_x", "send_to_asana"},
		{actAt, "system", "approval_held", "", "", "SECRET-SUMMARY", `[]`, "", "apv_y", "update_project"},
		{actAt, "tui", "create_task", "desk:t", "desk:p", "SECRET-NAME", `[]`, "", "", ""}, // from before
		{actAt, "tui", "create_task", "desk:t", "", "SECRET-NAME", `[]`, "", "", ""},
	} {
		if _, err := e.db.Exec(ins, r...); err != nil {
			t.Fatal(err)
		}
	}
	p := e.read(app.LocalActivityInput{})
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "SECRET") || strings.Contains(string(b), `"name"`) || strings.Contains(string(b), "summary") {
		t.Fatalf("name or summary out: %s", b)
	}
	it := p.Items // newest first
	if x := it[3]; x.ApprovalID != "apv_x" || x.Kind != "send_to_asana" || x.TaskGID != "desk:t" || x.SentTo != "777" ||
		!slices.Equal(x.ProjectGIDs, []string{"desk:p", "111"}) || x.ProjectGID != "" {
		t.Fatalf("failed: %+v", x)
	}
	if x := it[2]; x.TaskGID != "" || x.Kind != "update_project" || x.ProjectGIDs == nil || len(x.ProjectGIDs) != 0 {
		t.Fatalf("held: %+v", x)
	}
	if x := it[1]; !slices.Equal(x.ProjectGIDs, []string{"desk:p"}) {
		t.Fatalf("from before: %+v", x)
	}
	if x := it[0]; x.ProjectGIDs == nil || len(x.ProjectGIDs) != 0 {
		t.Fatalf("no project: %+v", x)
	}
	if !strings.Contains(string(b), `"project_gids":[]`) {
		t.Fatalf("an empty list must be written as []: %s", b)
	}
}
