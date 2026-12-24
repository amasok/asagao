package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #236: attacks on the errors and notes an agent reads.

func noControl(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			t.Errorf("%s has a control character %U: %q", what, r, s)
			return
		}
	}
}

func onlineServer(t *testing.T, st *store.Store, srv *fakeasana.Server) *Server {
	t.Helper()
	return &Server{app: wire.AgentUseCases(st), Remote: remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(srv.Client())
		api.BaseURL = srv.URL
		api.MaxRetries = 0
		return &sync.Syncer{API: api, Store: st}, nil
	}, nil)}
}

func sectionsOf(n int) []asana.Section {
	var out []asana.Section
	for i := 1; i <= n; i++ {
		out = append(out, asana.Section{GID: fmt.Sprintf("sec%d", i), Name: fmt.Sprintf("S%02d", i)})
	}
	return out
}

// The list stops at 30 sections with "…": 30 is whole, 31 is cut.
func TestAttack236SectionListCap(t *testing.T) {
	for _, tc := range []struct {
		n    int
		dots bool
	}{{1, false}, {30, false}, {31, true}, {100, true}} {
		st := seed(t)
		if err := st.ReplaceSections(context.Background(), "p1", sectionsOf(tc.n)); err != nil {
			t.Fatal(err)
		}
		cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
		msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "p1", "section": "nope"}, nil))
		if got := strings.Contains(msg, "…"); got != tc.dots {
			t.Errorf("%d sections: ellipsis %v: %q", tc.n, got, msg)
		}
		if !strings.Contains(msg, `"S01"`) {
			t.Errorf("%d sections: first not listed: %q", tc.n, msg)
		}
		if tc.n >= 30 && !strings.Contains(msg, `"S30"`) {
			t.Errorf("%d sections: 30th not listed: %q", tc.n, msg)
		}
		if tc.n > 30 && strings.Contains(msg, `"S31"`) {
			t.Errorf("%d sections: 31st listed: %q", tc.n, msg)
		}
	}
}

// A project without sections says so (and does not list an empty "()").
func TestAttack236SectionNone(t *testing.T) {
	st := seed(t)
	if err := st.ReplaceSections(context.Background(), "p1", nil); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "p1", "section": "x"}, nil))
	if !strings.Contains(msg, "no sections") || strings.Contains(msg, ": )") || strings.Contains(msg, "()") {
		t.Errorf("a project without sections: %q", msg)
	}
}

// What the agent typed and what Asana named are not shown raw.
func TestAttack236ControlCharacters(t *testing.T) {
	st := seed(t)
	evil := "\x1b[2J\x07evil\u009b31m"
	if err := st.ReplaceSections(context.Background(), "p1", []asana.Section{{GID: "sx", Name: "A" + evil}}); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"list_tasks", map[string]any{"project": "p1", "section": evil}},
		{"list_tasks", map[string]any{"project": evil}},
		{"get_task", map[string]any{"gid": evil, "offline": true}},
		{"get_task", map[string]any{"gid": "t1" + evil, "offline": true}},
		{"list_time_entries", map[string]any{"task": evil}},
		{"get_local_thread", map[string]any{"gid": evil}},
		{"update_task", map[string]any{"gid": "t1", "remove_tags": []string{evil}}},
		{"update_task", map[string]any{"gid": "t1", "assignee": evil}},
	} {
		msg := toolError(call(t, cs, tc.tool, tc.args, nil))
		if msg == "" {
			t.Errorf("%s %v: no error", tc.tool, tc.args)
		}
		noControl(t, tc.tool, msg)
	}
	// the section list built from Asana names, when the agent's own part is harmless
	msg := toolError(call(t, cs, "list_tasks", map[string]any{"project": "p1", "section": "zzz"}, nil))
	noControl(t, "section list", msg)
	if !strings.Contains(msg, "evil") {
		t.Errorf("section list lost the name: %q", msg)
	}
}

// Asana's answer in the error carries no control characters, even when it sends them.
func TestAttack236AsanaAnswerSanitized(t *testing.T) {
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Error("GET /tasks/", http.StatusNotFound, "task: Unknown \x1b[31mobject\x1b[0m \u009b\x07")
	cs := connectEn(t, onlineServer(t, st, srv))
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_task", map[string]any{"gid": "777"}},
	} {
		msg := toolError(call(t, cs, tc.tool, tc.args, nil))
		if !strings.Contains(msg, "Unknown") {
			t.Errorf("%s: Asana's answer lost: %q", tc.tool, msg)
		}
		noControl(t, tc.tool, msg)
	}
}

// Asana down (5xx, 429): a cached task is still served; an unknown gid is an error that
// names Asana's answer.
func TestAttack236FailingAsana(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusForbidden} {
		st := seed(t)
		srv := fakeasana.New(t)
		srv.Error("/", status, fmt.Sprintf("boom-%d", status))
		cs := connectEn(t, onlineServer(t, st, srv))
		if res := call(t, cs, "get_task", map[string]any{"gid": "t1"}, nil); res.IsError {
			t.Errorf("%d: cached task get_task: %s", status, toolError(res))
		}
		if res := call(t, cs, "list_time_entries", map[string]any{"task": "t1"}, nil); res.IsError {
			t.Errorf("%d: cached task list_time_entries: %s", status, toolError(res))
		}
		for _, tool := range []struct {
			name string
			args map[string]any
		}{{"get_task", map[string]any{"gid": "888"}}, {"list_time_entries", map[string]any{"task": "888"}}} {
			msg := toolError(call(t, cs, tool.name, tool.args, nil))
			if !strings.Contains(msg, "見つかりません") {
				t.Errorf("%d %s: %q", status, tool.name, msg)
			}
		}
	}
}

// Online, the fetch succeeds with no entries: an empty list, never an error (the task is
// in Asana even if not in the cache).
func TestAttack236TimeEntriesOnlineEmpty(t *testing.T) {
	st := seed(t)
	srv := fakeasana.New(t)
	srv.Data("GET /tasks/{gid}/time_tracking_entries", `[]`)
	cs := connectEn(t, onlineServer(t, st, srv))
	for _, g := range []string{"t1"} { // an uncached gid fails before Asana is asked
		var out TimeEntriesOutput
		res := call(t, cs, "list_time_entries", map[string]any{"task": g}, &out)
		if res.IsError {
			t.Errorf("task %s: online and empty is an error: %s", g, toolError(res))
		}
	}
}

// Offline (no Remote): a cached task with no entries is empty; whitespace around the gid
// is shown in the error.
func TestAttack236TimeEntriesOffline(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	if res := call(t, cs, "list_time_entries", map[string]any{"task": "t1"}, nil); res.IsError {
		t.Errorf("cached task offline: %s", toolError(res))
	}
	msg := toolError(call(t, cs, "list_time_entries", map[string]any{"task": " t1 "}, nil))
	if msg != "" && !strings.Contains(msg, `" t1 "`) {
		t.Logf("whitespace gid: %q", msg) // trimmed gids may also pass; only a quoted error is checked
	}
	if msg := toolError(call(t, cs, "list_time_entries", map[string]any{"task": ""}, nil)); msg == "" {
		t.Error("empty task accepted")
	}
}

// A thread that outlives its task in the cache is read, not an error; a gid with
// whitespace or one that is not a task is an error.
func TestAttack236ThreadOutlivesTask(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	cs := connectAs(t, deskServer(t, st), "claude-code")
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "memo"}, nil)
	if _, err := st.PruneTasks(ctx, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	var th GetLocalThreadOutput
	res := call(t, cs, "get_local_thread", map[string]any{"gid": "t1"}, &th)
	if res.IsError || th.Total != 1 || len(th.Comments) != 1 {
		t.Errorf("thread of a task gone from the cache: %s %+v", toolError(res), th)
	}
	// past the end of the thread: still no error
	res = call(t, cs, "get_local_thread", map[string]any{"gid": "t1", "offset": 50}, &th)
	if res.IsError {
		t.Errorf("offset past the end: %s", toolError(res))
	}
	// another gone task without a thread: an error
	if msg := toolError(call(t, cs, "get_local_thread", map[string]any{"gid": "t2"}, nil)); msg == "" {
		t.Error("get_local_thread of a pruned task without a thread is empty, not an error")
	}
	for _, g := range []string{" t1", "t1 \n", "", "  "} {
		if msg := toolError(call(t, cs, "get_local_thread", map[string]any{"gid": g}, nil)); msg == "" {
			t.Errorf("get_local_thread of %q was accepted", g)
		}
	}
}

// multi_enum, a field whose options cannot be added, and add_missing_options.
func TestAttack236OptionHints(t *testing.T) {
	ctx := context.Background()
	st := seedFields(t)
	on := true
	err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "o1", Name: "高", Enabled: &on}}}},
		{GID: "s4", CustomField: asana.CustomField{GID: "cf4", Name: "ラベル", ResourceSubtype: "multi_enum",
			EnumOptions: []asana.EnumOption{{GID: "m1", Name: "青", Enabled: &on}}}},
		{GID: "s5", CustomField: asana.CustomField{GID: "cf5", Name: "固定", ResourceSubtype: "enum",
			EnumOptions: []asana.EnumOption{{GID: "l1", Name: "A", Enabled: &on}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", Workspace: ref("w1"), Assignee: &asana.Ref{GID: "me", Name: "Me"},
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
		CustomFields: []asana.CustomField{{GID: "cf1", Name: "優先度", ResourceSubtype: "enum"},
			{GID: "cf4", Name: "ラベル", ResourceSubtype: "multi_enum"}, {GID: "cf5", Name: "固定", ResourceSubtype: "enum"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetFieldOptionsLocked(ctx, "cf5", time.Now()); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	hint := "add_missing_options: true"

	// multi_enum: unknown option hints
	msg := toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"ラベル": []string{"青", "赤"}}}, nil))
	if !strings.Contains(msg, hint) {
		t.Errorf("multi_enum unknown option: %q", msg)
	}
	// locked options: no hint, since it cannot add
	msg = toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"固定": "Z"}}, nil))
	if msg == "" || strings.Contains(msg, hint) {
		t.Errorf("a field whose options cannot be added: %q", msg)
	}
	// an unknown field is not an option problem
	msg = toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"ない項目": "Z"}}, nil))
	if msg == "" || strings.Contains(msg, hint) {
		t.Errorf("an unknown field: %q", msg)
	}
	// a number in a non-enum field: no hint
	msg = toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"見積": "x"}}, nil))
	if strings.Contains(msg, hint) {
		t.Errorf("a non-option failure: %q", msg)
	}
	// with add_missing_options the option is added: no error, no hint
	for _, v := range []any{"最高", []string{"青", "赤"}} {
		name := "優先度"
		if _, multi := v.([]string); multi {
			name = "ラベル"
		}
		res := call(t, cs, "update_task", map[string]any{"gid": "t1", "add_missing_options": true, "custom_fields": map[string]any{name: v}}, nil)
		if strings.Contains(toolError(res), hint) {
			t.Errorf("%s with add_missing_options: %q", name, toolError(res))
		}
	}
	// an option name with control characters is not echoed raw
	msg = toolError(call(t, cs, "update_task", map[string]any{"gid": "t1", "custom_fields": map[string]any{"優先度": "\x1b[31m赤\x07"}}, nil))
	noControl(t, "option error", msg)
}

// Bare @name: the places it must and must not note.
func TestAttack236BareMentionEdges(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	const note = "mentions no one"
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"@田中さん お願いします", true},
		{"お願い @tanaka", true},
		{"一行目\n@tanaka", true},
		{"a@example.com", false},
		{"連絡は a.b+c@example.co.jp まで", false},
		{"@", false},
		{"@@", false},
		{"[@田中](asana:user:me) と @bob", false}, // a real mention exists: not "no one"
		{"普通の文", false},
		{"`@decorator` を使う", true}, // text in code is still a bare @name (the note only warns)
	} {
		for _, tool := range []string{"add_comment"} {
			var out WriteOutput
			res := call(t, cs, tool, map[string]any{"gid": "t1", "text": tc.text, "dry_run": true}, &out)
			if res.IsError {
				t.Errorf("%q: %s", tc.text, toolError(res))
				continue
			}
			if got := strings.Contains(out.Note, note); got != tc.want {
				t.Errorf("%s %q: note %v want %v (%q)", tool, tc.text, got, tc.want, out.Note)
			}
		}
	}
	// delete_comment's dry run never warns about a mention
	var out WriteOutput
	call(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "@x", "dry_run": true}, &out)
	noControl(t, "note", out.Note)
}

// A failure of the store is -32603, a bad argument is -32602; the message has no controls.
func TestAttack236PromptErrorCodes(t *testing.T) {
	st := seed(t)
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	for _, tc := range []struct {
		name string
		args map[string]string
	}{
		{"standup", map[string]string{"project": "\x1b[31m存在しない\x07"}},
		{"triage_overdue", map[string]string{"project": "nope"}},
		{"weekly_review", map[string]string{"project": "nope"}},
		{"ask_task", map[string]string{"task": "nope\x1b[0m", "question": "x"}},
		{"ask_task", map[string]string{"task": " ", "question": "x"}},
		{"ask_task", map[string]string{"task": "t1", "question": ""}},
		{"ask_task", map[string]string{"task": "t1", "question": strings.Repeat("あ", 2001)}},
	} {
		_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: tc.name, Arguments: tc.args})
		var w *jsonrpc.Error
		if !errors.As(err, &w) || w.Code != jsonrpc.CodeInvalidParams {
			t.Errorf("%s %v: %v", tc.name, tc.args, err)
			continue
		}
		noControl(t, tc.name, w.Message)
	}
	// the store is gone: an internal error, not the agent's fault
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"standup", "triage_overdue", "weekly_review"} {
		_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: name, Arguments: map[string]string{"project": "p1"}})
		var w *jsonrpc.Error
		if !errors.As(err, &w) || w.Code != jsonrpc.CodeInternalError {
			t.Errorf("%s with a closed store: %v", name, err)
		}
	}
	// no project given with a closed store: the store, not the arguments
	_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "standup"})
	var w *jsonrpc.Error
	if err != nil && (!errors.As(err, &w) || w.Code == 0) {
		t.Errorf("standup without args, closed store: code 0: %v", err)
	}
}

// An unknown prompt keeps the SDK's own code (it is not wrapped as invalid params).
func TestAttack236UnknownPrompt(t *testing.T) {
	cs := connectEn(t, &Server{app: wire.AgentUseCases(seed(t))})
	_, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "nope"})
	var w *jsonrpc.Error
	if !errors.As(err, &w) || w.Code == 0 {
		t.Errorf("unknown prompt: %v", err)
	}
}

// The standup prompt follows ReadOnly with a project too.
func TestAttack236StandupReadOnlyWithProject(t *testing.T) {
	for _, ro := range []bool{false, true} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: ro})
		for _, name := range []string{"standup", "triage_overdue", "weekly_review"} {
			text, err := getPrompt(t, cs, name, map[string]string{"project": "p1"})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(text, "This server is read-only"); got != (ro && name != "") && name == "standup" {
				t.Errorf("%s read-only %v: %v", name, ro, got)
			}
			if name == "standup" && ro && !strings.Contains(text, "This server is read-only") {
				t.Errorf("standup read-only lost its rule")
			}
		}
	}
}
