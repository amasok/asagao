package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
)

// Issue #108: the hook's rules moved from app to this package. This is the old rule table
// (as it was in app/hook.go), kept as the oracle: every tool, with every mix of the
// arguments the rules look at, must be decided as before.
var oldHookRules = map[string]func(in map[string]any) bool{
	"create_task":    func(in map[string]any) bool { return in["local_only"] == true || oldDeskArg(in, "parent") },
	"update_task":    func(in map[string]any) bool { return oldDeskArg(in, "gid") },
	"delete_task":    func(in map[string]any) bool { return oldDeskArg(in, "gid") },
	"add_comment":    func(in map[string]any) bool { return oldDeskArg(in, "gid") },
	"update_comment": func(in map[string]any) bool { return oldDeskArg(in, "gid") },
	"delete_comment": func(in map[string]any) bool { return oldDeskArg(in, "gid") },
	"move_task": func(in map[string]any) bool {
		return oldDeskArg(in, "gid") && oldAbsentOrDesk(in, "project") && oldAbsentOrDesk(in, "section")
	},
	"set_parent":     func(in map[string]any) bool { return oldDeskArg(in, "gid") && oldAbsentOrDesk(in, "parent") },
	"create_section": func(in map[string]any) bool { return oldDeskArg(in, "project") },
	"rename_section": func(in map[string]any) bool { return oldDeskArg(in, "project") },
	"move_section":   func(in map[string]any) bool { return oldDeskArg(in, "project") },
	"delete_section": func(in map[string]any) bool { return oldDeskArg(in, "project") },
	"update_project": func(in map[string]any) bool { return oldDeskArg(in, "project") },
}

func oldDeskArg(in map[string]any, key string) bool {
	s, ok := in[key].(string)
	return ok && strings.HasPrefix(s, gid.DeskPrefix)
}

func oldAbsentOrDesk(in map[string]any, key string) bool {
	v, ok := in[key]
	if !ok || v == nil || v == "" {
		return true
	}
	return oldDeskArg(in, key)
}

func oldAllow(server, toolName string, input map[string]any) bool {
	if server == "" {
		server = "asana"
	}
	tool, ok := strings.CutPrefix(toolName, "mcp__"+server+"__")
	if !ok || input == nil {
		return false
	}
	rule, ok := oldHookRules[tool]
	return ok && rule(input)
}

// absent is a marker for "the key is not in the input".
type absentT struct{}

func TestHookRulesMatchTheOldTable(t *testing.T) {
	values := []any{
		absentT{}, nil, "", "desk:", "desk:abc", " desk:abc", "p1", 123, true, "true",
	}
	keys := []string{"gid", "project", "section", "parent", "local_only"}
	tools := slices.Sorted(func(yield func(string) bool) {
		for k := range oldHookRules {
			if !yield(k) {
				return
			}
		}
	})
	got := slices.DeleteFunc(LocalOnlyHookTools(), func(name string) bool {
		r := LocalOnlyHookRules[name]
		// Always, or a dry run alone (apply_agent_chat_proposals, Issue #262): no desk argument
		return r.Always || r.Flag == "" && len(r.Desk) == 0 && r.DryRun
	})
	if !slices.Equal(got, tools) {
		t.Fatalf("the hook lists %v, the old table had %v", got, tools)
	}
	tools = append(tools, "send_to_asana", "delete_local_project", "")
	n := 0
	var walk func(i int, in map[string]any, tool string)
	walk = func(i int, in map[string]any, tool string) {
		if i == len(keys) {
			n++
			for _, server := range []string{"", "other"} {
				name := "mcp__" + server + "__" + tool
				if server == "" {
					name = "mcp__asana__" + tool
				}
				if got, want := AllowLocalOnlyCall(server, ToolPrefix{}, name, in), oldAllow(server, name, in); got != want {
					t.Fatalf("%s server %q input %v: allow = %v, the old table said %v", tool, server, in, got, want)
				}
			}
			return
		}
		for _, v := range values {
			next := make(map[string]any, len(in)+1)
			for k, x := range in {
				next[k] = x
			}
			if _, none := v.(absentT); !none {
				next[keys[i]] = v
			}
			walk(i+1, next, tool)
		}
	}
	for _, tool := range tools {
		walk(0, map[string]any{}, tool)
	}
	if n < 1000 {
		t.Fatalf("only %d inputs tried", n)
	}
}

func TestHookRulesOddCalls(t *testing.T) {
	d := "desk:0123456789abcdef"
	in := map[string]any{"gid": d}
	for _, tc := range []struct {
		name   string
		server string
		tool   string
		in     map[string]any
		want   bool
	}{
		{"nil input", "", "mcp__asana__update_task", nil, false},
		{"empty input", "", "mcp__asana__update_task", map[string]any{}, false},
		{"default server", "", "mcp__asana__update_task", in, true},
		{"named server", "work", "mcp__work__update_task", in, true},
		{"named server, other prefix", "work", "mcp__asana__update_task", in, false},
		{"no prefix", "", "update_task", in, false},
		{"prefix with no tool", "", "mcp__asana__", in, false},
		{"unknown tool", "", "mcp__asana__zzz", in, false},
		{"send_to_asana is always asked", "", "mcp__asana__send_to_asana", map[string]any{"gid": d, "project": d, "local_only": true}, false},
		{"copy_to_local is always asked", "", "mcp__asana__copy_to_local", map[string]any{"gid": d}, false},
		{"delete_local_project is always asked", "", "mcp__asana__delete_local_project", map[string]any{"project": d}, false},
		{"create_task flag", "", "mcp__asana__create_task", map[string]any{"local_only": true}, true},
		{"create_task flag false", "", "mcp__asana__create_task", map[string]any{"local_only": false}, false},
		{"create_task flag as string", "", "mcp__asana__create_task", map[string]any{"local_only": "true"}, false},
		{"create_task desk parent", "", "mcp__asana__create_task", map[string]any{"parent": d}, true},
		{"create_task asana parent, flag", "", "mcp__asana__create_task", map[string]any{"parent": "123", "local_only": true}, true},
		{"create_task a desk in the notes", "", "mcp__asana__create_task", map[string]any{"notes": d}, false},
		{"move_task desk gid, asana project", "", "mcp__asana__move_task", map[string]any{"gid": d, "project": "p1"}, false},
		{"move_task desk gid, empty project", "", "mcp__asana__move_task", map[string]any{"gid": d, "project": ""}, true},
		{"move_task asana gid, desk project", "", "mcp__asana__move_task", map[string]any{"gid": "t1", "project": d}, false},
		{"set_parent to the top", "", "mcp__asana__set_parent", map[string]any{"gid": d, "parent": ""}, true},
		{"set_parent under an asana task", "", "mcp__asana__set_parent", map[string]any{"gid": d, "parent": "t1"}, false},
		{"update_project asana", "", "mcp__asana__update_project", map[string]any{"project": "p1"}, false},
		// A local thread is on this computer only (Issue #151); add_comment to an Asana task is still asked.
		{"add_local_comment an Asana task", "", "mcp__asana__add_local_comment", map[string]any{"gid": "123", "text": "x"}, true},
		{"get_local_thread", "", "mcp__asana__get_local_thread", map[string]any{"gid": "123"}, true},
		{"add_comment an Asana task", "", "mcp__asana__add_comment", map[string]any{"gid": "123", "text": "x"}, false},
		{"add_local_comment of another server", "", "mcp__other__add_local_comment", map[string]any{"gid": "123"}, false},
		{"update_project by gid arg only", "", "mcp__asana__update_project", map[string]any{"gid": d}, false},
		// The proposals of a conversation (Issue #262): the dry run alone, never the call that makes them.
		{"apply_agent_chat_proposals dry run", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}, "dry_run": true}, true},
		{"apply_agent_chat_proposals", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}}, false},
		{"apply_agent_chat_proposals dry run false", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}, "dry_run": false}, false},
		{"apply_agent_chat_proposals dry run \"true\"", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}, "dry_run": "true"}, false},
		{"apply_agent_chat_proposals dry run with DRY_RUN", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}, "dry_run": true, "DRY_RUN": false}, false},
		{"apply_agent_chat_proposals with a desk gid", "", "mcp__asana__apply_agent_chat_proposals",
			map[string]any{"chat": "desk:0123456789abcdef", "gid": d, "turn": 1, "pick": []any{1}}, false},
		// A GitHub item's fields are written to GitHub: always asked (#106).
		{"update_task a GitHub item", "", "mcp__asana__update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, false},
		{"update_task a GitHub item named desk-like", "", "mcp__asana__update_task", map[string]any{"gid": "gh:desk:1"}, false},
	} {
		if got := AllowLocalOnlyCall(tc.server, ToolPrefix{}, tc.tool, tc.in); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// every rule is of a tool the server registers (checked by TestHookAllowsOnlyListedTools)
	for name, r := range LocalOnlyHookRules {
		if r.Flag == "" && len(r.Desk) == 0 && !r.Always && !r.DryRun {
			t.Errorf("rule %s allows nothing (no flag, no desk argument): a call could never be allowed", name)
		}
	}
}

// commentGIDs are the gids of the comments of task g, as get_task lists them.
func commentGIDs(t *testing.T, cs *mcp.ClientSession, g string) []string {
	t.Helper()
	var out struct {
		Comments []CommentOutput `json:"comments"`
		Task     struct {
			Comments []CommentOutput `json:"comments"`
		} `json:"task"`
	}
	mustCall(t, cs, "get_task", map[string]any{"gid": g}, &out)
	var gs []string
	for _, c := range append(out.Comments, out.Task.Comments...) {
		gs = append(gs, c.GID)
	}
	return gs
}

// The write tools on Asana data send at once (Sent, not local-only); on local-only data
// they send nothing and say local-only, and ask Asana nothing.
func TestPlacesMCPWritesSendOrStay(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(func(ctx context.Context) (*sync.Syncer, error) {
		y, err := fake.syncer(st)(ctx)
		if y != nil {
			y.RichText = richtext.Converter{} // as wire.Syncer sets it
		}
		return y, err
	}, nil)
	cs := connectAsEn(t, s, "claude-code")

	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "下書", "local_only": true}, &p)
	var d, d2 WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "手元", "project": p.ProjectGID}, &d)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元2", "project": p.ProjectGID}, &d2)
	var sec WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": p.ProjectGID, "name": "段"}, &sec)
	mustCall(t, cs, "add_comment", map[string]any{"gid": d.TaskGID, "text": "メモ"}, nil)
	dcs := commentGIDs(t, cs, d.TaskGID)
	if len(dcs) == 0 {
		t.Fatal("no comment on the local-only task")
	}
	if n := len(fake.requests()); n != 0 {
		t.Fatalf("local-only writes asked Asana: %v", fake.requests())
	}

	local := func(tool string, args map[string]any) {
		t.Helper()
		before := len(fake.requests())
		var w WriteOutput
		mustCall(t, cs, tool, args, &w)
		if !w.LocalOnly || w.Sent || !strings.HasPrefix(w.Note, "local-only: kept on this computer, nothing to send to Asana") {
			t.Errorf("%s %v on the desk = %+v", tool, args, w)
		}
		if got := len(fake.requests()); got != before {
			t.Errorf("%s %v asked Asana: %v", tool, args, fake.requests()[before:])
		}
	}
	local("update_task", map[string]any{"gid": d.TaskGID, "completed": true})
	local("update_task", map[string]any{"gid": d.TaskGID, "assignee": "me"})
	local("rename_section", map[string]any{"project": p.ProjectGID, "section": sec.SectionGID, "name": "段2"})
	local("move_section", map[string]any{"project": p.ProjectGID, "section": sec.SectionGID, "before": desk.FirstSectionName(i18n.Ja)})
	local("move_task", map[string]any{"gid": d.TaskGID, "section": sec.SectionGID})
	local("set_parent", map[string]any{"gid": d2.TaskGID, "parent": d.TaskGID})
	local("set_parent", map[string]any{"gid": d2.TaskGID, "parent": ""})
	local("update_comment", map[string]any{"gid": dcs[0], "text": "書き直し"})
	local("delete_comment", map[string]any{"gid": dcs[0]})
	local("add_comment", map[string]any{"gid": d.TaskGID, "text": "もう一つ"})
	local("update_project", map[string]any{"project": p.ProjectGID, "notes": "説明", "color": "dark-pink"})
	local("update_project", map[string]any{"project": p.ProjectGID, "archived": true})
	local("update_project", map[string]any{"project": p.ProjectGID, "archived": false})
	local("move_task", map[string]any{"gid": d.TaskGID, "section": desk.FirstSectionName(i18n.Ja)})
	local("delete_task", map[string]any{"gid": d2.TaskGID})
	local("delete_section", map[string]any{"project": p.ProjectGID, "section": sec.SectionGID})

	sent := func(tool string, args map[string]any, wantReq string) {
		t.Helper()
		before := len(fake.requests())
		var w WriteOutput
		mustCall(t, cs, tool, args, &w)
		if !w.Sent || w.LocalOnly {
			t.Errorf("%s %v on Asana = %+v, want sent", tool, args, w)
		}
		if got := strings.Join(fake.requests()[before:], "\n"); !strings.Contains(got, wantReq) {
			t.Errorf("%s %v: requests %q lack %q", tool, args, got, wantReq)
		}
	}
	sent("update_task", map[string]any{"gid": "t1", "completed": true}, "PUT /tasks/t1")
	sent("add_comment", map[string]any{"gid": "t1", "text": "こんにちは"}, "/tasks/t1/stories")
	sent("create_section", map[string]any{"project": "p1", "name": "新しい段"}, "/projects/p1/sections")
	sent("delete_task", map[string]any{"gid": "t3"}, "DELETE /tasks/t3")
	sent("set_parent", map[string]any{"gid": "t2", "parent": "t1"}, "/tasks/t2/setParent")
	sent("move_task", map[string]any{"gid": "t1", "section": "s2"}, "/sections/s2/addTask")
	fake.noDesk(t)
}

// What a local-only task or project does not have is refused with the words, the order and
// the "supported" list it had before the capability table, all at once, and nothing is
// written or asked.
func TestPlacesMCPUnsupportedWords(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "claude-code")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "下書", "local_only": true}, &p)
	var d WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "手元", "project": p.ProjectGID}, &d)

	const taskTail = " cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on, resource_subtype, assignee, dependencies, dependents); send_to_asana it first"
	const projTail = " cannot be set on a local-only project (supported: name, notes, color, archived); send_to_asana it first"
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"add_tags": []string{"a"}}, "tags"},
		{map[string]any{"remove_tags": []string{"a"}}, "tags"},
		{map[string]any{"add_followers": []string{"me"}}, "followers"},
		{map[string]any{"liked": false}, "liked"},
		{map[string]any{"remove_projects": []string{"p1"}}, "projects"},
		{map[string]any{"custom_type": "x"}, "custom_type"},
		{map[string]any{"custom_type_status": "x"}, "custom_type_status"},
		{map[string]any{"approval_status": "approved"}, "approval_status"},
		{map[string]any{"custom_fields": map[string]any{"a": 1}}, "custom_fields"},
		{map[string]any{"add_missing_options": true}, "custom_fields"},
		{map[string]any{"name": "ok", "assignee": "u2", "liked": true, "add_missing_options": true}, "liked, custom_fields"},
		{map[string]any{
			"assignee": "u2", "add_tags": []string{"a"}, "add_followers": []string{"me"}, "liked": true, "add_projects": []string{"p1"},
			"resource_subtype": "approval", "custom_type": "x", "custom_type_status": "x", "approval_status": "approved",
			"add_dependencies": []string{"t1"}, "add_dependents": []string{"t1"}, "custom_fields": map[string]any{"a": 1},
		}, "tags, followers, liked, projects, custom_type, custom_type_status, approval_status, custom_fields"},
	} {
		args := map[string]any{"gid": d.TaskGID}
		for k, v := range tc.args {
			args[k] = v
		}
		got := wantError(t, cs, "update_task", args)
		if want := "task " + d.TaskGID + ": " + tc.want + taskTail; got != want {
			t.Errorf("update_task %v:\n got %q\nwant %q", tc.args, got, want)
		}
	}
	// a local-only task has dependencies of its own (Issue #296): an Asana task is not one
	for _, args := range []map[string]any{
		{"gid": d.TaskGID, "remove_dependencies": []string{"t1"}},
		{"gid": d.TaskGID, "add_dependents": []string{"t1"}},
	} {
		if got := wantError(t, cs, "update_task", args); !strings.Contains(got, "cannot be a local-only task's dependency") || strings.Contains(got, "t1") {
			t.Errorf("update_task %v: %q", args, got)
		}
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"owner": "me"}, "owner"},
		{map[string]any{"start_on": "2026-12-01"}, "start_on"},
		{map[string]any{"due_on": ""}, "due_on"},
		{map[string]any{"add_members": []string{"me"}}, "members"},
		{map[string]any{"remove_members": []string{"me"}}, "members"},
		{map[string]any{"name": "ok", "due_on": "2026-12-01", "owner": "me", "remove_members": []string{"me"}}, "owner, due_on, members"},
		{map[string]any{"owner": "me", "start_on": "2026-12-01", "due_on": "2026-12-01", "add_members": []string{"me"}}, "owner, start_on, due_on, members"},
	} {
		args := map[string]any{"project": p.ProjectGID}
		for k, v := range tc.args {
			args[k] = v
		}
		got := wantError(t, cs, "update_project", args)
		if want := "project " + p.ProjectGID + ": " + tc.want + projTail; got != want {
			t.Errorf("update_project %v:\n got %q\nwant %q", tc.args, got, want)
		}
	}
	if len(fake.requests()) != 0 {
		t.Errorf("a refusal asked Asana: %v", fake.requests())
	}
	// an update that has nothing (only the fields the desk does not have) did not write
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("a refusal queued %d entries", len(ops))
	}
}
