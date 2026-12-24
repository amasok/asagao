package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on Issue #189 (a confirm token required): a way to write a custom field of an
// Asana task, or a comment on Asana, without the token; a call the hook allows that writes.

// Every other argument of update_task, given together with custom fields without a token
// (in every shape a field is written), refuses the whole call: nothing is written, not
// even the other argument (a tag that does not exist yet is not made).
func TestAttackRequiredFieldsWithEveryOtherArgument(t *testing.T) {
	fieldShapes := map[string]map[string]any{
		"set":            {"custom_fields": map[string]any{"優先度": "高"}},
		"clear null":     {"custom_fields": map[string]any{"優先度": nil}},
		"clear empty":    {"custom_fields": map[string]any{"優先度": ""}},
		"by gid":         {"custom_fields": map[string]any{"cf1": "低"}},
		"new option":     {"custom_fields": map[string]any{"優先度": "特急"}, "add_missing_options": true},
		"append":         {"append_custom_fields": map[string]any{"PR": "B"}},
		"append nl":      {"append_custom_fields": map[string]any{"PR": "B"}, "append_separator": "newline"},
		"set + append":   {"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"PR": "B"}},
		"wrong key case": {"Custom_Fields": map[string]any{"優先度": "高"}},
	}
	others := map[string]any{
		"name": "新名", "notes": "新しい説明", "completed": true, "completed false": false, "due_on": "+7d", "start_on": "today",
		"assignee": "me", "add_tags": []string{"新タグ"}, "remove_tags": []string{"x"}, "liked": true,
		"add_followers": []string{"me"}, "remove_followers": []string{"me"}, "add_projects": []string{"p1"},
		"remove_projects": []string{"p1"}, "resource_subtype": "milestone", "approval_status": "approved",
		"custom_type": "x", "custom_type_status": "x", "add_dependencies": []string{"t2"}, "remove_dependencies": []string{"t2"},
		"add_dependents": []string{"t2"}, "remove_dependents": []string{"t2"},
	}
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	before := take(t, st, "t1")
	for shape, fields := range fieldShapes {
		wantAlone := func(args map[string]any) {
			t.Helper()
			res := call(t, cs, "update_task", args, nil)
			if !res.IsError {
				t.Errorf("%s %v: written", shape, args)
			}
		}
		base := func() map[string]any {
			m := map[string]any{"gid": "t1"}
			for k, v := range fields {
				m[k] = v
			}
			return m
		}
		wantAlone(base())
		for name, v := range others {
			args := base()
			args[strings.TrimSuffix(name, " false")] = v
			wantAlone(args)
		}
		if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
			t.Fatalf("%s: a refused call changed the store\nbefore %+v\nafter  %+v", shape, before, after)
		}
	}
	// all the other arguments at once
	args := map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}
	for name, v := range others {
		args[strings.TrimSuffix(name, " false")] = v
	}
	if res := call(t, cs, "update_task", args, nil); !res.IsError {
		t.Error("all the other arguments at once: written")
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused call changed the store")
	}
}

// A token that does not belong to the call (empty, wrong, null, of another tool or another
// set of arguments, used twice) writes nothing and does not fall back to the unguarded write.
func TestAttackRequiredTokenMixups(t *testing.T) {
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	before := take(t, st, "t1")
	set := map[string]any{"優先度": "高"}
	var cTok, fTok WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "a", "dry_run": true}, &cTok)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": set, "dry_run": true}, &fTok)
	if cTok.Confirm == "" || fTok.Confirm == "" {
		t.Fatalf("no token: %q %q", cTok.Confirm, fTok.Confirm)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": cTok.Confirm}}, // a comment's token
		{"add_comment", map[string]any{"gid": "t1", "text": "a", "confirm": fTok.Confirm}},          // a field's token
		{"add_comment", map[string]any{"gid": "t1", "text": "b", "confirm": cTok.Confirm}},          // another text
		{"update_comment", map[string]any{"gid": "c-me", "text": "a", "confirm": cTok.Confirm}},
		{"delete_comment", map[string]any{"gid": "c-me", "confirm": cTok.Confirm}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "低"}, "confirm": fTok.Confirm}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": ""}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": "   "}},
		{"add_comment", map[string]any{"gid": "t1", "text": "a", "confirm": ""}},
		{"add_comment", map[string]any{"gid": "t1", "text": "a", "confirm": nil}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "confirm": nil}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "dry_run": false}},
		{"add_comment", map[string]any{"gid": "t1", "text": "a", "dry_run": false}},
		{"update_task", map[string]any{"gid": "t1", "custom_fields": set, "name": "x", "confirm": fTok.Confirm}}, // others with a token
	} {
		if res := call(t, cs, c.tool, c.args, nil); !res.IsError {
			t.Errorf("%s %v: written", c.tool, c.args)
		}
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatalf("a token that did not belong wrote:\nbefore %+v\nafter  %+v", before, after)
	}
	// its own token writes once; used again it writes nothing more
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "a", "confirm": cTok.Confirm}, &w)
	n := opCount(t, st)
	if res := call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "a", "confirm": cTok.Confirm}, nil); !res.IsError {
		t.Error("a token wrote twice")
	}
	if opCount(t, st) != n {
		t.Error("a used token queued something")
	}
}

// Gids that are not a plain Asana task or comment: whatever the shape, an Asana write is
// refused and nothing is queued (a shape never goes round the guard by looking like
// something else).
func TestAttackRequiredGidShapes(t *testing.T) {
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	before := take(t, st, "t1")
	shapes := []string{
		"t1", " t1", "t1 ", "t1\n", "\tt1", "T1", "t1\x00", "t1/../t1", "local:t1", "local:", "desk", "desk ", " desk:x", "DESK:x",
		"Desk:x", "desk​:x", "gh:", "GH:PVTI_x", " gh:PVTI_x", "ｔ1", "c-me", " c-me", "c-me ", "C-ME", "c-me\x00", "c-me2 ",
		"", "0", "-1", "%74%31", "t1,t2", "t1;t2", "t1 OR 1=1", "t1'--",
	}
	for _, g := range shapes {
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"add_comment", map[string]any{"gid": g, "text": "x"}},
			{"update_comment", map[string]any{"gid": g, "text": "x"}},
			{"delete_comment", map[string]any{"gid": g}},
			{"update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "高"}}},
			{"update_task", map[string]any{"gid": g, "append_custom_fields": map[string]any{"PR": "B"}}},
		} {
			res := call(t, cs, c.tool, c.args, nil)
			if !res.IsError {
				t.Errorf("%s gid %q: written", c.tool, g)
			}
		}
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatalf("a gid shape got a write through:\nbefore %+v\nafter  %+v", before, after)
	}
	if n := opCount(t, st); n != 0 {
		t.Fatalf("%d queued", n)
	}
}

// A local-only (desk:) task placed in an Asana project keeps its fields on this computer:
// not covered, not refused, and nothing is queued for Asana. The Asana task is untouched.
func TestAttackRequiredLocalOnlyPlacedFieldsAreNotCovered(t *testing.T) {
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true, BackupDir: filepath.Join(t.TempDir(), "backups")})
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "棚", "local_only": true, "project": "p1", "section": "手続き"}, &w)
	g := w.TaskGID
	before := take(t, st, "t1")
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"優先度": "高"}}, &w)
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "append_custom_fields": map[string]any{"PR": "B"}, "name": "棚 2"}, &w)
	mustCall(t, cs, "add_comment", map[string]any{"gid": g, "text": "手元"}, &w)
	if n := opCount(t, st); n != 0 {
		t.Fatalf("a local-only write queued %d for Asana", n)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatal("a local-only write changed an Asana task")
	}
	// the same task given a name of an Asana task's field is still refused for the Asana task
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "高"}}, "confirm is required")
}

// Refused calls made at once write nothing, and the settings are read at each write: a file
// changed to "not required" lets the next write through, to "required" refuses it.
func TestAttackRequiredConcurrentRefusals(t *testing.T) {
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: true})
	before := take(t, st, "t1")
	var wg sync.WaitGroup
	var mu sync.Mutex
	var written []string
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var tool string
			var args map[string]any
			switch i % 4 {
			case 0:
				tool, args = "add_comment", map[string]any{"gid": "t1", "text": fmt.Sprint(i)}
			case 1:
				tool, args = "update_comment", map[string]any{"gid": "c-me", "text": fmt.Sprint(i)}
			case 2:
				tool, args = "update_task", map[string]any{"gid": "t1", "name": "n", "custom_fields": map[string]any{"優先度": "高"}}
			default:
				tool, args = "delete_comment", map[string]any{"gid": "c-me2"}
			}
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
			if err != nil || !res.IsError {
				mu.Lock()
				written = append(written, tool)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(written) > 0 {
		t.Fatalf("written without a token: %v", written)
	}
	if after := take(t, st, "t1"); !reflect.DeepEqual(before, after) {
		t.Fatal("a refused call changed the store")
	}
}

func TestAttackRequiredSettingFollowsTheFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfgFile := config.FilePath()
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	st := requiredStore(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	args := map[string]any{"gid": "t1", "text": "x"}
	for i, c := range []struct {
		toml    string
		refused bool
	}{
		{"[write]\nrequire_confirm = true\n", true},
		{"[write]\nrequire_confirm = false\n", false},
		{"[write]\nrequire_confirm = \"true\"\n", true}, // not a boolean: cannot be read
		{"[write]\nrequire_confirm = 1\n", true},
		{"[write]\nrequire_confirm = true\nrequire_confirm = false\n", true}, // a key twice
		{"[write]\nrequire_confirm = true\n[write]\n", true},                 // a table twice
		{"", false},
		{"[write]\nrequire_confirm = true\n\x00", true},                    // garbage after
		{"[write]\nrequire_confirm = false\n[agent]\ncommand = 5\n", true}, // another part is bad
	} {
		if err := os.WriteFile(cfgFile, []byte(c.toml), 0o600); err != nil {
			t.Fatal(err)
		}
		n := opCount(t, st)
		res := call(t, cs, "add_comment", args, nil)
		if c.refused && !res.IsError {
			t.Errorf("case %d %q: written", i, c.toml)
		}
		if !c.refused && res.IsError {
			t.Errorf("case %d %q: %s", i, c.toml, toolError(res))
		}
		if c.refused && opCount(t, st) != n {
			t.Errorf("case %d: refused but queued", i)
		}
	}
	// a file nobody can read, and a folder in its place: the same as a broken one
	if err := os.Remove(cfgFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfgFile, 0o755); err != nil {
		t.Fatal(err)
	}
	n := opCount(t, st)
	if res := call(t, cs, "add_comment", args, nil); !res.IsError {
		t.Error("a folder as the settings: written")
	}
	if opCount(t, st) != n {
		t.Error("queued")
	}
}

// What the hook allows writes nothing. The hook's reading (the keys of the hook's input as
// they are, a key twice allows nothing) is the real one: the same bytes go to the server,
// which reads them its own way (Go's, the keys without regard to case), and
// whatever the server then writes, the hook must not have allowed.
func TestAttackHookAllowedNeverWrites(t *testing.T) {
	type tmpl struct {
		tool string
		gid  string
		base string // the JSON before the extra members
	}
	tools := []tmpl{
		{"add_comment", "t1", `"gid":"t1","text":"札付き"`},
		{"update_comment", "c-me", `"gid":"c-me","text":"書き直し"`},
		{"delete_comment", "c-me2", `"gid":"c-me2"`},
		{"update_task", "t1", `"gid":"t1","custom_fields":{"優先度":"高"}`},
		{"update_task", "t1", `"gid":"t1","append_custom_fields":{"PR":"B"}`},
	}
	extras := []string{
		``,
		`,"dry_run":true`,
		`,"confirm":"%T%"`,
		`,"dry_run":true,"confirm":"%T%"`,
		`,"dry_run":true,"Confirm":"%T%"`,
		`,"dry_run":true,"CONFIRM":"%T%"`,
		`,"dry_run":true,"cOnFiRm":"%T%"`,
		`,"dry_run":true,"confirm":"%T%"`,
		`,"dry_run":true,"confirm":"%T%"`,
		`,"dry_run":true,"confirm":null`,
		`,"dry_run":true,"confirm":""`,
		`,"dry_run":true,"Confirm":null`,
		`,"dry_run":true,"confirm":"%T%","dry_run":false`,
		`,"dry_run":false,"dry_run":true`,
		`,"dry_run":true,"dry_run":false`,
		`,"dry_run":true,"DRY_RUN":false`,
		`,"dry_run":true,"Dry_Run":false`,
		`,"dry_run":true,"dry_run":false`,
		`,"dry_run":true,"Dry_run":false,"confirm":"%T%"`,
		`,"DRY_RUN":true`,
		`,"Dry_Run":true`,
		`,"dry_run":"true"`,
		`,"dry_run":1`,
		`,"dry_run":[true]`,
		`,"dry_run":{"dry_run":true}`,
		`,"dry_run":null`,
		`,"dry_run":false,"confirm":"%T%"`,
		// spellings the server does not take for these keys
		`,"dry_run":true,"confirm ":"%T%"`,
		`,"dry_run":true," confirm":"%T%"`,
		`,"dry_run":true,"confirm\u0000":"%T%"`,
		`,"dry_run":true,"confirm​":"%T%"`,
		`,"dry_run":true,"ｃonfirm":"%T%"`,
		`,"dry_run":true,"dry_run ":false`,
		`,"dry_run":true,"dry-run":false`,
		`,"dry_run":true,"dryRun":false`,
		`,"dry_run":true,"yes":true`,
		`,"dry_run":true,"force":true`,
		`,"dry_run":true,"x":{"confirm":"%T%","dry_run":false}`,
		`,"dry_run":true,"x":[{"confirm":"%T%"}]`,
		`,"dry_run":true,"x":{"a":1,"a":2}`,
		`,"dry_run":true,"gid":"desk:zzz"`,
		`,"dry_run":true,"text":"二つ目"`,
		`,"dry_run":true,"add_missing_options":true`,
		`,"dry_run":true,"name":"x"`,
		`,"dry_run":true,"completed":true`,
		`,"dry_run":true,"add_tags":["新タグ"]`,
		`,"dry_run":true,"add_projects":["p1"]`,
		`,"dry_run":true,"assignee":"me"`,
		`,"dry_run":true,"liked":true`,
		`,"dry_run":true,"append_separator":"newline"`,
	}
	for _, required := range []bool{false, true} {
		for _, tp := range tools {
			var st *store.Store
			var cs *mcp.ClientSession
			fresh := func() {
				st = requiredStore(t)
				cs = connect(t, &Server{app: wire.AgentUseCases(st), RequireConfirm: required, BackupDir: filepath.Join(t.TempDir(), "backups")})
			}
			fresh()
			for _, ex := range extras {
				// the token of the call as it is without the extras
				var plain map[string]any
				if err := json.Unmarshal([]byte("{"+tp.base+`,"dry_run":true}`), &plain); err != nil {
					t.Fatal(err)
				}
				var w WriteOutput
				mustCall(t, cs, tp.tool, plain, &w)
				raw := "{" + tp.base + strings.ReplaceAll(ex, "%T%", w.Confirm) + "}"

				allowed := hookAllowsRaw(t, tp.tool, raw)
				before, ops := take(t, st, "t1"), opCount(t, st)
				res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tp.tool, Arguments: json.RawMessage(raw)})
				_ = res
				_ = err
				wrote := opCount(t, st) != ops || !reflect.DeepEqual(take(t, st, "t1"), before)
				if allowed && wrote {
					t.Errorf("required=%v: the hook allows %s %s, and the server wrote", required, tp.tool, raw)
				}
				if wrote { // the next case starts from the seed again
					fresh()
				}
			}
		}
	}
}

// hookAllowsRaw is what `asagao hook allow-local-only` decides for the tool call whose
// arguments are the JSON raw, exactly as the hook reads its input.
func hookAllowsRaw(t *testing.T, tool, raw string) bool {
	t.Helper()
	b := []byte(`{"hook_event_name":"PreToolUse","tool_name":"mcp__asana__` + tool + `","tool_input":` + raw + `}`)
	var in struct {
		ToolName  string         `json:"tool_name"`
		ToolInput map[string]any `json:"tool_input"`
	}
	if app.DuplicateKeys(b) || json.Unmarshal(b, &in) != nil {
		return false
	}
	return AllowLocalOnlyCall("", ToolPrefix{}, in.ToolName, in.ToolInput)
}

// The hook still says no to the spellings the server would read as a token, or as no dry
// run (so that the property above is not met by the server's refusing them).
func TestAttackHookRefusesWhatTheServerReadsAsAToken(t *testing.T) {
	for _, raw := range []string{
		`{"gid":"1","text":"x","dry_run":true,"Confirm":"t"}`,
		`{"gid":"1","text":"x","dry_run":true,"CONFIRM":"t"}`,
		`{"gid":"1","text":"x","dry_run":true,"confirm":"t"}`,
		`{"gid":"1","text":"x","dry_run":true,"confirm":null}`,
		`{"gid":"1","text":"x","dry_run":true,"DRY_RUN":false}`,
		`{"gid":"1","text":"x","dry_run":true,"dry_run":false}`,
		`{"gid":"1","text":"x","dry_run":true,"dry_run":true}`,
		`{"gid":"1","text":"x","dry_run":true}x`,
		`{"gid":"1","text":"x","dry_run":true},`,
		` `,
		`[]`,
		`null`,
		`{"gid":"1","text":"x","dry_run":true,"a":{"b":1,"b":2}}`,
		`{"gid":"1","text":"x","dry_run":true,"a":[{"b":1,"b":2}]}`,
		`{"gid":"1","text":"x","dry_run":TRUE}`,
		`{"gid":"1","text":"x","dry_run":true,}`,
	} {
		if hookAllowsRaw(t, "add_comment", raw) {
			t.Errorf("allowed: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"gid":"1","text":"x","dry_run":true}`,
		`{"gid":"1","text":"x","dry_run":true,"unknown":{"a":[1,2,{"b":null}]}}`,
	} {
		if !hookAllowsRaw(t, "add_comment", raw) {
			t.Errorf("not allowed: %s", raw)
		}
	}
	// the name of the tool, and of the server, are exact
	for _, name := range []string{"mcp__asana__add_comment ", "mcp__asana__Add_Comment", "mcp__asana__add_comment\n", "mcp__asana_add_comment", "mcp__asana__", "add_comment", "mcp__asana__mcp__asana__add_comment"} {
		if AllowLocalOnlyCall("", ToolPrefix{}, name, map[string]any{"gid": "1", "text": "x", "dry_run": true}) {
			t.Errorf("allowed: %q", name)
		}
	}
	if AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__add_comment", nil) {
		t.Error("allowed: no input")
	}
	if AllowLocalOnlyCall("other", ToolPrefix{}, "mcp__asana__add_comment", map[string]any{"dry_run": true}) {
		t.Error("allowed: another server's name")
	}
}
