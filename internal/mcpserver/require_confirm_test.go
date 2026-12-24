package mcpserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #189: a confirm token required (asagao mcp --require-confirm, [write]
// require_confirm), and the hook's allowing of dry runs.

// requiredStore is confirmFields with two comments of mine on t1 (c-me, c-me2).
func requiredStore(t *testing.T) *store.Store {
	t.Helper()
	st := confirmFields(t)
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c-me", Type: "comment", Text: "元の文", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}},
		{GID: "c-me2", Type: "comment", Text: "消す", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}},
	}, testNow); err != nil {
		t.Fatal(err)
	}
	return st
}

// Every write of the table, without a token, is refused and queues nothing; with
// --require-confirm the server says so in its instructions and descriptions.
func TestRequireConfirmRefusesWithoutToken(t *testing.T) {
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	before := take(t, st, "t1")
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}, "confirm is required"},
		{"update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}}, "confirm is required"},
		{"update_task", map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "newline"}, "confirm is required"},
		// with other changes: none of them is written
		{"update_task", map[string]any{"gid": "t1", "name": "新しい名前", "custom_fields": map[string]any{"優先度": "高"}}, "their own call"},
		{"update_task", map[string]any{"gid": "t1", "add_tags": []string{"新タグ"}, "append_custom_fields": map[string]any{"PR": "B"}}, "their own call"},
		{"update_task", map[string]any{"gid": "t1", "completed": true, "add_missing_options": true, "custom_fields": map[string]any{"優先度": "特急"}}, "their own call"},
		{"add_comment", map[string]any{"gid": "t1", "text": "x"}, "confirm is required"},
		{"update_comment", map[string]any{"gid": "c-me", "text": "y"}, "confirm is required"},
		{"delete_comment", map[string]any{"gid": "c-me2"}, "confirm is required"},
	} {
		wantError(t, cs, c.tool, c.args, c.want)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused call wrote:\nbefore %+v\nafter  %+v", before, after)
	}

	// what is not covered is written as before
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "名前だけ"}, &w)
	var lt WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "手元", "local_only": true}, &lt)
	mustCall(t, cs, "add_comment", map[string]any{"gid": lt.TaskGID, "text": "手元のコメント"}, &w)

	// with the token of a dry run, it is written
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "札付き", "dry_run": true}, &w)
	n := opCount(t, st)
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "札付き", "confirm": w.Confirm}, &w)
	set := map[string]any{"優先度": "高"}
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": set, "dry_run": true}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": w.Confirm}, &w)
	if got := opCount(t, st); got != n+2 {
		t.Fatalf("%d queued with tokens, want %d", got, n+2)
	}
}

// write_batch asks for its token too with --require-confirm alone (nothing in the settings).
func TestRequireConfirmBatch(t *testing.T) {
	for name, w := range map[string]map[string]any{
		"comment": {"op": "add_comment", "args": map[string]any{"gid": "t1", "text": "x"}},
		"fields":  {"op": "update_task", "args": map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}},
		"append":  {"op": "update_task", "args": map[string]any{"gid": "t1", "append_custom_fields": map[string]any{"PR": "B"}}},
	} {
		t.Run(name, func(t *testing.T) {
			st := requiredStore(t)
			cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
			before := take(t, st, "t1")
			batch := map[string]any{"writes": []any{w}}
			wantError(t, cs, "write_batch", batch, "dry_run")
			var out WriteBatchOutput
			batch["dry_run"] = true
			mustCall(t, cs, "write_batch", batch, &out)
			if out.Confirm == "" {
				t.Fatal("the dry run gave no confirm")
			}
			delete(batch, "dry_run")
			batch["confirm"] = out.Confirm + "x"
			wantError(t, cs, "write_batch", batch, "dry_run")
			if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
				t.Fatalf("a refused call wrote:\nbefore %+v\nafter  %+v", before, after)
			}
			n := opCount(t, st)
			batch["confirm"] = out.Confirm
			mustCall(t, cs, "write_batch", batch, &out)
			if got := opCount(t, st); got != n+1 {
				t.Errorf("%d queued with the token, want %d", got, n+1)
			}
		})
	}
}

func TestRequireConfirmWords(t *testing.T) {
	ctx := context.Background()
	descs := func(s *Server) (string, map[string]string) {
		cs := connect(t, s)
		tools, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, tool := range tools.Tools {
			out[tool.Name] = tool.Description
		}
		return cs.InitializeResult().Instructions, out
	}
	ins, d := descs(&Server{app: wire.AgentUseCases(seed(t)), RequireConfirm: true})
	if !strings.HasPrefix(ins, instructions) || !strings.Contains(ins, "requires a confirm token") ||
		!strings.Contains(ins, "not a proof that the user saw or approved them") {
		t.Errorf("instructions:\n%s", ins)
	}
	checkEnglish(t, "instructions", ins)
	for _, tool := range []string{"update_task", "add_comment", "update_comment", "delete_comment"} {
		if !strings.Contains(d[tool], "requires a confirm token") {
			t.Errorf("%s: %s", tool, d[tool])
		}
		checkEnglish(t, tool, d[tool])
	}
	if strings.Contains(d["create_task"], "requires a confirm token") {
		t.Error("create_task says it")
	}
	ins, d = descs(&Server{app: wire.AgentUseCases(seed(t))})
	if ins != instructions || strings.Contains(d["add_comment"], "requires a confirm token") {
		t.Errorf("not required, but said: %s", d["add_comment"])
	}
	ins, _ = descs(&Server{app: wire.AgentUseCases(seed(t)), RequireConfirm: true, ReadOnly: true})
	if ins != instructions {
		t.Error("a read-only server says it")
	}
}

// [write] require_confirm is read at every write; a settings file that cannot be read
// counts as on; the flag cannot be turned off by the settings.
func TestRequireConfirmSetting(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfgFile := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(cfgFile, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("[write]\nrequire_confirm = true\n")
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"gid": "t1", "text": "x"}
	wantError(t, cs, "add_comment", args, "confirm is required")
	write("[write\nrequire_confirm = false\n") // broken
	wantError(t, cs, "add_comment", args, "cannot be read", "confirm is required")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "name": "x", "custom_fields": map[string]any{"優先度": "高"}},
		"their own call", "cannot be read")
	if n := opCount(t, st); n != 0 {
		t.Fatalf("queued %d", n)
	}
	write("[write]\nrequire_confirm = false\n")
	var w WriteOutput
	mustCall(t, cs, "add_comment", args, &w)
	flagged := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	wantError(t, flagged, "add_comment", args, "confirm is required")
}

// The calls the hook allows without asking (dry_run true, no confirm) write nothing on
// the server, required or not, wherever they work.
func TestHookAllowedDryRunsWriteNothing(t *testing.T) {
	for _, required := range []bool{false, true} {
		st := requiredStore(t)
		cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: required})
		var lt WriteOutput
		mustCall(t, cs, "create_task", map[string]any{"name": "手元", "local_only": true}, &lt)
		deskTask := func() string {
			t.Helper()
			var m map[string]any
			mustCall(t, cs, "get_task", map[string]any{"gid": lt.TaskGID}, &m)
			return fmt.Sprint(m)
		}
		before, beforeDesk := take(t, st, "t1"), deskTask()
		calls := []struct {
			tool string
			args map[string]any
		}{
			{"update_task", map[string]any{"gid": "t1", "dry_run": true, "custom_fields": map[string]any{"優先度": "高"}}},
			{"update_task", map[string]any{"gid": "t1", "dry_run": true, "append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "newline"}},
			{"update_task", map[string]any{"gid": "t1", "dry_run": true, "name": "名前"}}, // refused: dry_run takes fields only
			{"update_task", map[string]any{"gid": "t1", "dry_run": true, "completed": true, "custom_fields": map[string]any{"優先度": "高"}}},
			{"update_task", map[string]any{"gid": "t1", "dry_run": true, "add_missing_options": true, "custom_fields": map[string]any{"優先度": "特急"}}},
			{"update_task", map[string]any{"gid": lt.TaskGID, "dry_run": true, "name": "名前"}},
			{"add_comment", map[string]any{"gid": "t1", "dry_run": true, "text": "x"}},
			{"add_comment", map[string]any{"gid": lt.TaskGID, "dry_run": true, "text": "x"}},
			{"update_comment", map[string]any{"gid": "c-me", "dry_run": true, "text": "y"}},
			{"delete_comment", map[string]any{"gid": "c-me2", "dry_run": true}},
			{"update_task", map[string]any{"gid": "gh:PVTI_x", "dry_run": true, "custom_fields": map[string]any{"Status": "Done"}}},
		}
		for _, c := range calls {
			if !AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__"+c.tool, c.args) {
				t.Fatalf("the hook does not allow %s %v", c.tool, c.args)
			}
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
			if err != nil {
				t.Fatalf("%s: %v", c.tool, err)
			}
			_ = res // an error or a dry run: either way nothing is written
		}
		if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
			t.Fatalf("required %v: a dry run wrote to t1", required)
		}
		if after := deskTask(); after != beforeDesk {
			t.Fatalf("required %v: a dry run wrote to the local-only task", required)
		}
		if n := opCount(t, st); n != 0 {
			t.Fatalf("required %v: %d queued", required, n)
		}
	}
}
