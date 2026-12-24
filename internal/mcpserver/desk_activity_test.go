package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/wire"
)

// activityStore is a store with activity rows put as they are (Issue #267): seqs 2 to 4
// kept, the row before them dropped (activity_dropped 1), and a name in every row.
func activityStore(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for i, r := range []struct{ at, by, action, target string }{
		{"2026-12-15T00:47:00Z", "tui", "add_comment", "1209876543210"},
		{"2026-12-15T00:48:00Z", "tui", "add_comment", "1209876543210"},
		{"2026-12-15T00:49:12Z", "mcp:claude-code", "complete_task", "desk:8f3a1c0e5b7d2a94"},
		{"2026-12-15T00:50:00.5Z", "cli", "create_section", "desk:5d6e7f8091a2b3c4"},
	} {
		if _, err := db.Exec(`INSERT INTO desk_activity(id, at, by, action, target_gid, project_gid, name) VALUES(?, ?, ?, ?, ?, 'desk:0b1c2d3e4f5a6b7c', 'SECRET-NAME')`,
			i+1, r.at, r.by, r.action, r.target); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`DELETE FROM desk_activity WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO desk_meta(key, value) VALUES('activity_dropped', '1')`); err != nil {
		t.Fatal(err)
	}
	return &Server{app: wire.AgentUseCases(st), ReadOnly: true}, db
}

// 9: the read-only server has list_local_activity, and it returns what `local activity
// --json` prints (Query.LocalActivity as it is), with no name.
func TestListLocalActivityReadOnly(t *testing.T) {
	s, _ := activityStore(t)
	cs := connectEn(t, s)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == "list_local_activity" {
			found = true
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
				t.Errorf("annotations = %+v", tool.Annotations)
			}
		}
	}
	if !found {
		t.Fatal("--read-only does not list list_local_activity")
	}
	after := int64(2)
	for _, tc := range []struct {
		args map[string]any
		in   app.LocalActivityInput
	}{
		{map[string]any{}, app.LocalActivityInput{Limit: app.LocalActivityDefaultLimit}},
		{map[string]any{"after": 2, "limit": 1}, app.LocalActivityInput{After: &after, Limit: 1}},
	} {
		res := call(t, cs, "list_local_activity", tc.args, nil)
		if res.IsError {
			t.Fatalf("%v: %s", tc.args, toolError(res))
		}
		got, _ := json.Marshal(res.StructuredContent)
		page, err := s.query().LocalActivity(context.Background(), tc.in)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(page) // what the CLI's printJSON writes
		var g, w any
		_ = json.Unmarshal(got, &g)
		_ = json.Unmarshal(want, &w)
		if gs, ws := mustJSON(t, g), mustJSON(t, w); gs != ws {
			t.Errorf("%v: MCP %s, CLI %s", tc.args, gs, ws)
		}
		if strings.Contains(string(got), "SECRET-NAME") || strings.Contains(string(got), `"name"`) {
			t.Errorf("%v: a name in %s", tc.args, got)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 6b (MCP): after left out is not after 0; an after past the newest seq reads from the
// start with gap, its next_after from there; since is read as a time; limit left out is
// the default, a wrong input an error.
func TestListLocalActivityArgs(t *testing.T) {
	s, _ := activityStore(t)
	cs := connectEn(t, s)
	read := func(args map[string]any) app.LocalActivityPage {
		t.Helper()
		var p app.LocalActivityPage
		mustCall(t, cs, "list_local_activity", args, &p)
		return p
	}
	seqs := func(p app.LocalActivityPage) []int64 {
		var out []int64
		for _, it := range p.Items {
			out = append(out, it.Seq)
		}
		return out
	}

	none := read(map[string]any{})
	if none.Gap || none.HasMore || none.NextAfter != 4 || len(none.Items) != 3 || none.Items[0].Seq != 4 {
		t.Errorf("no after = %+v", none)
	}
	zero := read(map[string]any{"after": 0})
	if !zero.Gap || zero.NextAfter != 4 || len(zero.Items) != 3 {
		t.Errorf("after 0 = %+v (row 1 was dropped: gap)", zero)
	}
	if p := read(map[string]any{"after": 1}); p.Gap || len(p.Items) != 3 {
		t.Errorf("after 1 = %+v (nothing unread dropped)", p)
	}
	// made again: after 99 > the newest seq 4
	if p := read(map[string]any{"after": 99, "limit": 2}); !p.Gap || !p.HasMore || p.NextAfter != 3 || len(p.Items) != 2 || p.Items[0].Seq != 3 {
		t.Errorf("after 99 limit 2 = %+v (from the start: 2, 3; next_after 3)", p)
	}
	// reading on: every row once
	p := read(map[string]any{"after": 1, "limit": 2})
	got := seqs(p)
	for p.HasMore {
		p = read(map[string]any{"after": p.NextAfter, "limit": 2})
		got = append(got, seqs(p)...)
	}
	if mustJSON(t, got) != "[3,2,4]" || p.NextAfter != 4 {
		t.Errorf("read on = %v, next_after %d", got, p.NextAfter)
	}
	// since as a time: …:50:00.5Z is after …:50:00Z (not as strings)
	if p := read(map[string]any{"since": "2026-12-15T00:50:00Z"}); len(p.Items) != 1 || p.Items[0].Seq != 4 || p.Gap || p.NextAfter != 4 {
		t.Errorf("since = %+v", p)
	}
	if p := read(map[string]any{"limit": 1}); len(p.Items) != 1 || p.Items[0].Seq != 4 {
		t.Errorf("limit 1 = %+v", p)
	}

	for _, args := range []map[string]any{
		{"limit": 0}, {"limit": 501}, {"limit": -1}, {"after": -1},
		{"since": "yesterday"}, {"after": 1, "since": "2026-12-15T00:50:00Z"},
	} {
		if res := call(t, cs, "list_local_activity", args, nil); !res.IsError {
			t.Errorf("%v: no error", args)
		}
	}
}

// 10: asagao hook allow-local-only allows list_local_activity, whatever its arguments.
func TestHookAllowsListLocalActivity(t *testing.T) {
	if !deskTools["list_local_activity"] || !readTools["list_local_activity"] {
		t.Error("list_local_activity is not in deskTools / readTools")
	}
	for _, in := range []map[string]any{{}, {"after": 0}, {"since": "2026-12-15T00:00:00Z", "limit": 500}} {
		if !AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__list_local_activity", in) {
			t.Errorf("the hook does not allow list_local_activity %v", in)
		}
		if !AllowLocalOnlyCall("work", ToolPrefix{}, "mcp__work__list_local_activity", in) {
			t.Errorf("the hook does not allow list_local_activity %v on server work", in)
		}
	}
}
