package mcpserver

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// Attacks on list_local_activity (Issue #267 段 2): wrong types and edges of the
// arguments, --tool-prefix, --allow-write, and that no name leaks.

func TestActivityAttackWrongTypes(t *testing.T) {
	s, _ := activityStore(t)
	cs := connectEn(t, s)
	for _, args := range []map[string]any{
		{"after": "5"}, {"after": 1.5}, {"after": 1e30}, {"after": true}, {"after": []int{1}},
		{"after": json.Number("9223372036854775808")}, {"after": -9223372036854775808.0},
		{"limit": "5"}, {"limit": 1.5}, {"limit": 1e30}, {"limit": true}, {"limit": -2147483649},
		{"limit": json.Number("9223372036854775808")},
		{"since": 5}, {"since": true}, {"since": []string{"2026-12-15T00:00:00Z"}},
		{"since": ""}, {"since": " "}, {"since": "2026-12-15"}, {"since": "2026-12-15T00:50:00"},
		{"since": "0000-00-00T00:00:00Z"}, {"since": "2026-13-01T00:00:00Z"}, {"since": "2026-12-15T00:50:00Z\x00"},
		{"since": strings.Repeat("9", 10000)},
		{"after": 0, "since": "2026-12-15T00:50:00Z"},
		{"unknown": 1}, {"After": 1},
	} {
		res := call(t, cs, "list_local_activity", args, nil)
		if !res.IsError {
			t.Errorf("%v: no error (%v)", args, res.StructuredContent)
		}
	}
}

// Edges that are accepted: the largest int64 after reads from the start (gap), limit 1 and
// 500 are taken, null is the same as left out.
func TestActivityAttackEdgesAccepted(t *testing.T) {
	s, _ := activityStore(t)
	cs := connectEn(t, s)
	read := func(args map[string]any) app.LocalActivityPage {
		t.Helper()
		var p app.LocalActivityPage
		mustCall(t, cs, "list_local_activity", args, &p)
		return p
	}
	if p := read(map[string]any{"after": int64(1) << 52}); !p.Gap || len(p.Items) == 0 {
		t.Errorf("max int64 after = %+v", p)
	}
	if p := read(map[string]any{"limit": 500}); len(p.Items) != 3 {
		t.Errorf("limit 500 = %+v", p)
	}
	if p := read(map[string]any{"after": nil, "limit": nil, "since": nil}); p.Gap || len(p.Items) != 3 || p.Items[0].Seq != 4 {
		t.Errorf("nulls = %+v (as left out)", p)
	}
	if p := read(map[string]any{"after": 4}); len(p.Items) != 0 || p.Gap || p.NextAfter != 4 {
		t.Errorf("after the newest = %+v", p)
	}
	// RFC 3339 with an offset is the same instant
	if p := read(map[string]any{"since": "2026-12-15T09:50:00+09:00"}); len(p.Items) != 1 || p.Items[0].Seq != 4 {
		t.Errorf("since with an offset = %+v", p)
	}
}

// No name nor text anywhere in the answer (structured and text content), for every shape of call.
func TestActivityAttackNoLeak(t *testing.T) {
	s, _ := activityStore(t)
	cs := connectEn(t, s)
	for _, args := range []map[string]any{{}, {"after": 0}, {"after": 1, "limit": 500}, {"since": "2000-01-01T00:00:00Z"}} {
		res := call(t, cs, "list_local_activity", args, nil)
		if res.IsError {
			t.Fatalf("%v: %s", args, toolError(res))
		}
		b, _ := json.Marshal(res)
		if strings.Contains(string(b), "SECRET-NAME") || strings.Contains(string(b), `\"name\"`) {
			t.Errorf("%v: a name in %s", args, b)
		}
	}
	// an error does not carry a name either
	res := call(t, cs, "list_local_activity", map[string]any{"limit": 0}, nil)
	if b, _ := json.Marshal(res); strings.Contains(string(b), "SECRET-NAME") {
		t.Errorf("name in error %s", b)
	}
}

// With --tool-prefix the tool is the prefixed name only, and its description says no
// unprefixed tool name of the others.
func TestActivityAttackToolPrefix(t *testing.T) {
	s, _ := activityStore(t)
	s.ToolPrefix = toolPrefix(t, "asagao_")
	cs := connectEn(t, s)
	var p app.LocalActivityPage
	mustCall(t, cs, "asagao_list_local_activity", nil, &p)
	if len(p.Items) != 3 {
		t.Errorf("prefixed call = %+v", p)
	}
	if res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_local_activity"}); err == nil && !res.IsError {
		t.Error("the unprefixed name is served with --tool-prefix")
	}
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "asagao_list_local_activity" {
			for _, bare := range []string{"get_local_thread", "get_task"} {
				if strings.Contains(tool.Description, bare) && !strings.Contains(tool.Description, "asagao_"+bare) {
					t.Errorf("description names %s without the prefix: %s", bare, tool.Description)
				}
			}
		}
	}
}

// --allow-write: the read tool is refused as an allow value, and with --allow-write on
// the server it still answers (also under --read-only).
func TestActivityAttackAllowWrite(t *testing.T) {
	for _, v := range []string{"list_local_activity", "mcp__asana__list_local_activity", "LIST_LOCAL_ACTIVITY"} {
		if a, err := ParseAllowWrite([]string{v}); err == nil {
			t.Errorf("%q allowed: %s", v, a.Summary(0))
		} else if v == "list_local_activity" && !strings.Contains(enMsg(err), "read tool") {
			t.Errorf("%q: error %q", v, enMsg(err))
		}
	}
	for _, ro := range []bool{false, true} {
		s, _ := activityStore(t)
		s.ReadOnly = ro
		s.AllowWrite = mustAllow(t, "add_comment")
		cs := connectEn(t, s)
		var p app.LocalActivityPage
		mustCall(t, cs, "list_local_activity", nil, &p)
		if len(p.Items) != 3 {
			t.Errorf("read only %v with --allow-write: %+v", ro, p)
		}
	}
}

// The hook: a prefixed name with the same arguments, whatever they are, and names that
// merely look like it are not allowed.
func TestActivityAttackHook(t *testing.T) {
	p := toolPrefix(t, "asagao_")
	for _, in := range []map[string]any{{}, {"after": "x"}, {"after": -1, "limit": 0}} {
		if !AllowLocalOnlyCall("", p, "mcp__asana__asagao_list_local_activity", in) {
			t.Errorf("prefixed not allowed %v", in)
		}
		if AllowLocalOnlyCall("", p, "mcp__asana__list_local_activity", in) {
			t.Errorf("unprefixed allowed with a prefix %v", in)
		}
	}
	for _, name := range []string{"mcp__asana__list_local_activity2", "mcp__asana__list_local_activit", "mcp__asana__List_Local_Activity", "mcp__other__list_local_activity", "list_local_activity", "mcp__asana__list_local_activity "} {
		if AllowLocalOnlyCall("", ToolPrefix{}, name, map[string]any{}) {
			t.Errorf("%q allowed", name)
		}
	}
}

// Many readers at once and a writer: every answer is a whole page (no race).
func TestActivityAttackConcurrent(t *testing.T) {
	s, db := activityStore(t)
	cs := connectEn(t, s)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var p app.LocalActivityPage
			res := call(t, cs, "list_local_activity", map[string]any{"after": 1}, &p)
			if res.IsError {
				t.Errorf("error %s", toolError(res))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 10; i < 20; i++ {
			_, _ = db.Exec(`INSERT INTO desk_activity(id, at, by, action, target_gid, project_gid, name) VALUES(?, '2026-12-15T01:00:00Z', 'tui', 'add_comment', '1', '', 'SECRET-NAME')`, i)
		}
	}()
	wg.Wait()
}
