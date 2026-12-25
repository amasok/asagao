package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

// The text that names the tools, with --tool-prefix (Issue #258, design.md 3).

// leaks are the internal names left in s (design.md 3.4-2): a name with "_" as a word
// where Text would change it, and a name without "_" in backquotes. Written apart from
// Text, so that a mistake in Text is not repeated here.
func leaks(s string) []string {
	var out []string
	for _, name := range slices.Concat(toolNameList, promptNameList) {
		if !strings.Contains(name, "_") {
			if strings.Contains(s, "`"+name+"`") {
				out = append(out, "`"+name+"`")
			}
			continue
		}
		if !strings.Contains(s, name) {
			continue // the regexp cannot match, and is slow under -race
		}
		re := regexp.MustCompile(`(^|[^A-Za-z0-9_])` + name + `([^A-Za-z0-9_]|$)`)
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			i, j := m[3], m[4] // the name: after the first group, before the second
			before, after := s[:i], s[j:]
			switch {
			case strings.HasSuffix(before, "asagao "),
				before != "" && strings.ContainsAny(before[len(before)-1:], `/\~.-"=`),
				after != "" && strings.ContainsAny(after[:1], `/\-"=`),
				strings.Count(before, "「") > strings.Count(before, "」"):
				continue
			}
			out = append(out, name)
		}
	}
	return out
}

func TestToolPrefixTextRules(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	for _, c := range []struct{ in, want string }{
		{"see sync_status", "see zz_sync_status"},
		{"sync_status を見てください", "zz_sync_status を見てください"},
		{"sync_statusを見て", "zz_sync_statusを見て"},
		{"（get_task）で", "（zz_get_task）で"},
		{"(get_task, list_tasks / search_tasks)", "(zz_get_task, zz_list_tasks / zz_search_tasks)"},
		{"get_task.", "zz_get_task."},
		{"update_task:due_on", "zz_update_task:due_on"},
		{"update_task's custom_fields", "zz_update_task's custom_fields"},
		{"`get_task`", "`zz_get_task`"},
		{"get_task", "zz_get_task"},
		// a command of the CLI
		{"the TUI or `asagao sync` sends them", "the TUI or `asagao sync` sends them"},
		{"asagao sync_status", "asagao sync_status"},
		// the user's values: paths, quoted, a field's name
		{`--allow-write "update_task:due_on"`, `--allow-write "update_task:due_on"`},
		{`"get_task"`, `"get_task"`},
		{"/home/u/get_task/x", "/home/u/get_task/x"},
		{"~/get_task", "~/get_task"},
		{`C:\get_task\x`, `C:\get_task\x`},
		{"./get_task", "./get_task"},
		{"get_task/", "get_task/"},
		{"custom_fields=get_task", "custom_fields=get_task"},
		{"get_task=1", "get_task=1"},
		{"get_task-like", "get_task-like"},
		{"x-get_task", "x-get_task"},
		{"「get_task」", "「get_task」"},
		{"「「get_task」 get_task」 get_task", "「「get_task」 get_task」 zz_get_task"},
		{"」get_task", "」zz_get_task"},
		// sync and standup are words too: only in backquotes
		{"call sync, then dry_run again", "call sync, then dry_run again"},
		{"call `sync`, then dry_run again", "call `zz_sync`, then dry_run again"},
		{"a daily standup", "a daily standup"},
		{"Prompts `standup`, triage_overdue", "Prompts `zz_standup`, zz_triage_overdue"},
		{"「`sync`」", "「`sync`」"},
		{"`sync", "`sync"},
		{"`sync_status`", "`zz_sync_status`"},
		{"次の同期で `sync` を", "次の同期で `zz_sync` を"},
		{"sync and sync_status", "sync and zz_sync_status"},
		// not a name of the list
		{"async", "async"},
		{"`async`", "`async`"},
		{"async_status", "async_status"},
		{"sync_statuses", "sync_statuses"},
		{"Get_Task", "Get_Task"},
		{"zz_get_task", "zz_get_task"},
		{"", ""},
	} {
		if got := zz.Text(c.in); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
		if got := (ToolPrefix{}).Text(c.in); got != c.in {
			t.Errorf("without a prefix, Text(%q) = %q", c.in, got)
		}
	}

	// a prefix that is the start of names: put once, and a second pass changes nothing
	get := toolPrefix(t, "get_")
	for _, c := range []struct{ in, want string }{
		{"get_task and `sync`", "get_get_task and `get_sync`"},
		{"list_tasks, get_task", "get_list_tasks, get_get_task"},
	} {
		got := get.Text(c.in)
		if got != c.want {
			t.Errorf("get_: Text(%q) = %q, want %q", c.in, got, c.want)
		}
		if again := get.Text(got); again != got {
			t.Errorf("get_: a second Text(%q) = %q", got, again)
		}
	}
}

// Every text of the i18n pairs (design.md 3.4-3), through Text, names the tools by their
// public names; without a prefix Text gives each as it is (3.4-7).
func TestToolPrefixTextEveryPair(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	n := 0
	i18n.Each(func(ja string, en ...string) {
		for _, s := range append([]string{ja}, en...) {
			n++
			if got := zz.Text(s); len(leaks(got)) > 0 {
				t.Errorf("%q: %v left in %q", s, leaks(got), got)
			}
			if got := (ToolPrefix{}).Text(s); got != s {
				t.Errorf("without a prefix, Text(%q) = %q", s, got)
			}
		}
	})
	if n < 500 {
		t.Fatalf("only %d texts", n)
	}
}

// visibleTexts are what a client reads of the server: instructions, the tools (with their
// input schemas), the prompts and the bodies of the routine three.
func visibleTexts(t *testing.T, cs *mcp.ClientSession) map[string]string {
	t.Helper()
	ctx := context.Background()
	out := map[string]string{"instructions": cs.InitializeResult().Instructions}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		out["tool "+tool.Name] = string(b)
	}
	for p, err := range cs.Prompts(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(p)
		out["prompt "+p.Name] = string(b)
		if strings.HasSuffix(p.Name, "ask_task") || strings.HasSuffix(p.Name, "ask_project") {
			continue // the task's (project's) text and the question (design.md 3.2)
		}
		for _, project := range []string{"", "p1"} {
			res, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: p.Name, Arguments: map[string]string{"project": project}})
			if err != nil {
				t.Fatalf("%s: %v", p.Name, err)
			}
			for i, m := range res.Messages {
				out["prompt body "+p.Name+" "+project+" "+string(rune('0'+i))] = m.Content.(*mcp.TextContent).Text
			}
		}
	}
	return out
}

// Everything a client reads names the tools and prompts by their public names, in each
// language and mode (design.md 3.4-2).
func TestToolPrefixVisibleText(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(outDir, 0o700); err != nil {
		t.Fatal(err)
	}
	od, err := privfile.OpenDir(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	allow, err := ParseAllowWrite([]string{"create_task", "add_comment", "update_task:due_on", "update_task:custom_fields=Priority"})
	if err != nil {
		t.Fatal(err)
	}
	modes := map[string]func(*Server){
		"plain":            func(*Server) {},
		"read-only":        func(s *Server) { s.ReadOnly = true },
		"allow-write":      func(s *Server) { s.AllowWrite = allow },
		"require-confirm":  func(s *Server) { s.RequireConfirm = true },
		"require-approval": func(s *Server) { s.RequireApproval = true },
		"out-dir":          func(s *Server) { s.OutDir = od },
	}
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for mode, set := range modes {
			s := &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir(), Lang: lang, ToolPrefix: toolPrefix(t, "zz_")}
			set(s)
			texts := visibleTexts(t, connect(t, s))
			for what, text := range texts {
				l := leaks(text)
				if tool, ok := strings.CutPrefix(what, "tool zz_"); ok { // its values, not tools (Issue #437)
					l = slices.DeleteFunc(l, func(name string) bool { return slices.Contains(toolValues[tool], name) })
				}
				if len(l) > 0 {
					t.Errorf("%v %s: %s names %v without the prefix:\n%s", lang, mode, what, l, text)
				}
			}
			for _, want := range []string{"zz_list_tasks", "`zz_sync`", "`zz_standup`"} {
				if !strings.Contains(texts["instructions"], want) {
					t.Errorf("%v %s: instructions without %s", lang, mode, want)
				}
			}
		}
	}
}

// The results of a call name the tools by their public names: a refusal by --allow-write,
// a tool's error, the note of a result (its text too), a prompt's error (design.md 3.4-4).
func TestToolPrefixCallTexts(t *testing.T) {
	ctx := context.Background()
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "add_comment", "send_to_asana")
	s.ToolPrefix = toolPrefix(t, "zz_")
	cs := connectEn(t, s)
	check := func(what, text string, want ...string) {
		t.Helper()
		if l := leaks(text); len(l) > 0 {
			t.Errorf("%s names %v without the prefix: %s", what, l, text)
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s without %s: %s", what, w, text)
			}
		}
	}

	// refused by --allow-write (s.receive)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_create_task", Arguments: map[string]any{"name": "x"}})
	if err != nil || !res.IsError {
		t.Fatalf("create_task: %v %v", res, err)
	}
	check("refusal", toolError(res), "zz_create_task")

	// a tool's error
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_send_to_asana", Arguments: map[string]any{"gid": "1002"}})
	if err != nil || !res.IsError {
		t.Fatalf("send_to_asana: %v %v", res, err)
	}
	check("error", toolError(res), "zz_send_to_asana")

	// a note that names tools (the one called, put in with %s, and another): the structured
	// content and its JSON text
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "zz_add_comment", Arguments: map[string]any{"gid": "1002", "text": "@Someone hello", "dry_run": true}})
	if err != nil || res.IsError {
		t.Fatalf("add_comment: %v %s", err, toolError(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	check("note", string(b), "zz_list_users", "call zz_add_comment again")
	var note struct{ Note string }
	if err := json.Unmarshal(b, &note); err != nil || !strings.Contains(note.Note, "(the gid from zz_list_users)") {
		t.Errorf("note = %q %v", note.Note, err)
	}
	found := false
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok && json.Valid([]byte(tc.Text)) {
			found = true
			var a, b2 any
			_ = json.Unmarshal([]byte(tc.Text), &a)
			_ = json.Unmarshal(b, &b2)
			if !reflect.DeepEqual(a, b2) {
				t.Errorf("text %s is not the structured content %s", tc.Text, b)
			}
		}
	}
	if !found {
		t.Errorf("no JSON text: %v", res.Content)
	}

	// ask_task's body is not passed through Text (the task's text is in it): its fixed
	// text names no tool (app/text_ask.go, design.md 3.2)
	pr, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "zz_ask_task", Arguments: map[string]string{"task": "1002", "question": "what is left?"}})
	if err != nil || len(pr.Messages) == 0 {
		t.Fatalf("ask_task: %v %v", pr, err)
	}
	check("ask_task", pr.Messages[0].Content.(*mcp.TextContent).Text)

	// a prompt's error
	_, err = cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "zz_standup", Arguments: map[string]string{"project": "no such project"}})
	if err == nil {
		t.Fatal("standup with no such project")
	}
	check("prompt error", err.Error())
}

// rewriteJSON keeps the keys' order, the numbers' text and the rest of the JSON, and
// changes only the strings under the keys (design.md 3.3).
func TestRewriteJSON(t *testing.T) {
	zz := toolPrefix(t, "zz_")
	in := `{"z":1.50,"note":"see get_task","tasks":[{"name":"get_task","notes":"get_task","reason":"get_task"}],` +
		`"warnings":[{"text":"call sync_status","n":12345678901234567890},"get_task"],"local_note":null,"html":"<b>&get_task</b>","big":-0e10}`
	want := `{"z":1.50,"note":"see zz_get_task","tasks":[{"name":"get_task","notes":"get_task","reason":"zz_get_task"}],` +
		`"warnings":[{"text":"call zz_sync_status","n":12345678901234567890},"zz_get_task"],"local_note":null,"html":"\u003cb\u003e\u0026get_task\u003c/b\u003e","big":-0e10}`
	out, changed, err := rewriteJSON([]byte(in), guideKeys, true, zz.Text)
	if err != nil || !changed || string(out) != want {
		t.Fatalf("rewriteJSON = %s %v %v\nwant %s", out, changed, err, want)
	}
	// nothing to change: the data as it is
	same := `{"b":"x",  "a":[1, 2]}`
	if out, changed, err := rewriteJSON([]byte(same), guideKeys, true, zz.Text); err != nil || changed || string(out) != same {
		t.Fatalf("rewriteJSON = %s %v %v", out, changed, err)
	}
	// a schema: only the descriptions, not a property named description
	schema := `{"type":"object","properties":{"description":{"type":"string","description":"for get_task"},"note":{"type":"string","description":"get_task"}},"required":["get_task"]}`
	wantSchema := `{"type":"object","properties":{"description":{"type":"string","description":"for zz_get_task"},"note":{"type":"string","description":"zz_get_task"}},"required":["get_task"]}`
	if out, _, err := rewriteJSON([]byte(schema), schemaKeys, false, zz.Text); err != nil || string(out) != wantSchema {
		t.Fatalf("schema = %s %v", out, err)
	}
	for _, bad := range []string{``, `{`, `{"a":1}{}`, `{"a":}`, `[1,]`} {
		if _, _, err := rewriteJSON([]byte(bad), guideKeys, true, zz.Text); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// notGuideFields are fields of the results whose names look like guidance but are not
// (design.md 3.3): the task's text, what a service or a person wrote.
var notGuideFields = map[string]bool{
	// the text of a task or project
	"notes": true, "html_notes": true,
	// what Asana or GitHub said (an outbox row's last error, a provider's sync error, why
	// an issue was closed), and why .asana.json's entry is not in the cache: no tool named
	"last_error": true, "error": true, "state_reason": true,
	// whether write_batch kept the agent's reason with its approval (a bool)
	"reason_kept": true,
}

// Every field of a tool's result whose name looks like guidance is passed through Text,
// or said here not to be (design.md 3.4-5).
func TestToolPrefixGuideFields(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(outDir, 0o700); err != nil {
		t.Fatal(err)
	}
	od, err := privfile.OpenDir(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var types []reflect.Type
	for _, s := range []*Server{{}, {ReadOnly: true}, {OutDir: od}} {
		s.app = wire.AgentUseCases(seed(t))
		s.ContextDir = t.TempDir()
		s.New(context.Background())
		types = append(types, s.outTypes...)
	}
	if len(types) < len(toolNameList) {
		t.Fatalf("%d types", len(types))
	}
	looks := regexp.MustCompile(`note|warning|reason|hint|message|advice|error`)
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type, string)
	walk = func(ty reflect.Type, at string) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice || ty.Kind() == reflect.Array || ty.Kind() == reflect.Map {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || seen[ty] {
			return
		}
		seen[ty] = true
		for f := range ty.Fields() {
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "-" {
				continue
			}
			if name == "" && f.Anonymous {
				walk(f.Type, at) // its fields are this one's
				continue
			}
			if name == "" {
				name = f.Name
			}
			if looks.MatchString(strings.ToLower(name)) && !guideKeys[name] && !notGuideFields[name] {
				t.Errorf("%s.%s (json %q): guidance passed through Text (guideKeys) or not (notGuideFields)?", at, f.Name, name)
			}
			walk(f.Type, at+"."+f.Name)
		}
	}
	for _, ty := range types {
		walk(ty, ty.String())
	}
}

// The user's values are not changed: folders, a project's name, --allow-write's fields
// (design.md 3.4-6).
func TestToolPrefixKeepsValues(t *testing.T) {
	base := filepath.Join(t.TempDir(), "sync", "get_task")
	up := filepath.Join(base, "standup")
	outDir := filepath.Join(base, "list_tasks")
	ctxDir := filepath.Join(base, "sync_status")
	for _, d := range []string{up, outDir, ctxDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	od, err := privfile.OpenDir(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, ".asana.json"), []byte(`{"project":"p9"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	allow, err := ParseAllowWrite([]string{"upload_attachment", "update_task:custom_fields=sync", "update_task:append_custom_fields=get_task"})
	if err != nil {
		t.Fatal(err)
	}
	st := seed(t)
	if err := st.UpsertProjects(context.Background(), "w1", []asana.Project{{GID: "p9", Name: "get_task"}, {GID: "p8", Name: "standup"}}, "me"); err != nil {
		t.Fatal(err)
	}
	s := &Server{app: wire.AgentUseCases(st), ContextDir: ctxDir, OutDir: od, Upload: UploadPolicy{Allowed: []string{up}},
		AllowWrite: allow, ToolPrefix: toolPrefix(t, "zz_"), Lang: i18n.En}
	cs := connect(t, s)
	texts := visibleTexts(t, cs)
	all := strings.Join(slices.Collect(func(yield func(string) bool) {
		for _, v := range texts {
			if !yield(v) {
				return
			}
		}
	}), "\n")
	// --allow-write's tools are named by their public names, its fields' names are not changed
	for _, want := range []string{up, od.Path(), `zz_update_task (custom_fields: "sync"; append_custom_fields: "get_task")`,
		`the project "get_task" (gid p9)`, filepath.Join(ctxDir, ".asana.json")} {
		if !strings.Contains(all, want) {
			t.Errorf("%q was changed", want)
		}
	}
	res, err := cs.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "zz_weekly_review", Arguments: map[string]string{"project": "p8"}})
	if err != nil {
		t.Fatal(err)
	}
	if body := res.Messages[0].Content.(*mcp.TextContent).Text; !strings.Contains(body, `the project "standup" (gid p8)`) {
		t.Errorf("body = %s", body)
	}
}

// s.receive's refusal of a desk: gid for a tool of Asana only (refuseDesk) names the tool
// by its public name (design.md 3.4-4 (a)).
func TestToolPrefixRefuseDeskNamesPublic(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
		s := &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir(), Lang: lang, ToolPrefix: toolPrefix(t, "zz_")}
		cs := connect(t, s)
		for _, tool := range []string{"duplicate_task", "get_attachment"} {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "zz_" + tool, Arguments: map[string]any{"gid": "desk:1"}})
			if err != nil || !res.IsError {
				t.Fatalf("%s: %v %v", tool, res, err)
			}
			text := toolError(res)
			if !strings.Contains(text, "zz_"+tool) || len(leaks(text)) > 0 || strings.Contains(text, "zz_zz_") {
				t.Errorf("%v %s: %s", lang, tool, text)
			}
		}
	}
}

// The errors of tools/call and prompts/get name the tools by their public names and keep
// their code and data; a plain error that wraps a JSON-RPC one keeps its code underneath
// (design.md 2, the tools/call and prompts/get rows).
func TestToolPrefixErrorsKeepCode(t *testing.T) {
	s := &Server{ToolPrefix: toolPrefix(t, "zz_"), registered: []string{"get_task"}, registeredPrompts: []string{"standup"}}
	// a new request each time: the middleware gives the next handler the internal name
	reqs := map[string]func() mcp.Request{
		"tools/call":  func() mcp.Request { return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "zz_get_task"}} },
		"prompts/get": func() mcp.Request { return &mcp.GetPromptRequest{Params: &mcp.GetPromptParams{Name: "zz_standup"}} },
	}
	data := json.RawMessage(`{"tool":"get_task"}`)
	for method, newReq := range reqs {
		var next mcp.MethodHandler = func(context.Context, string, mcp.Request) (mcp.Result, error) {
			return nil, &jsonrpc.Error{Code: 4242, Message: "call get_task, then `sync`", Data: data}
		}
		_, err := s.publicNames(next)(context.Background(), method, newReq())
		var je *jsonrpc.Error
		if !errors.As(err, &je) || je.Code != 4242 || je.Message != "call zz_get_task, then `zz_sync`" || string(je.Data) != string(data) {
			t.Errorf("%s: %#v", method, err)
		}
		next = func(context.Context, string, mcp.Request) (mcp.Result, error) {
			return nil, fmt.Errorf("see get_task: %w", &jsonrpc.Error{Code: 4343, Message: "inner"})
		}
		_, err = s.publicNames(next)(context.Background(), method, newReq())
		if err == nil || err.Error() != "see zz_get_task: inner" || !errors.As(err, &je) || je.Code != 4343 {
			t.Errorf("%s wrapped: %v", method, err)
		}
	}
	// the other methods' errors are as they were
	next := func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return nil, errors.New("get_task")
	}
	if _, err := s.publicNames(next)(context.Background(), "tools/list", &mcp.ListToolsRequest{}); err == nil || err.Error() != "get_task" {
		t.Errorf("tools/list: %v", err)
	}
}
