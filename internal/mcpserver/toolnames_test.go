package mcpserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/wire"
)

// toolPrefix is ParseToolPrefix of a value the test knows is right.
func toolPrefix(t *testing.T, s string) ToolPrefix {
	t.Helper()
	p, err := ParseToolPrefix(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The name lists are what the server registers in any mode (design.md 3.4-1): a tool or
// prompt added without its name in the list fails here.
func TestToolNameListIsRegistered(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	tools, prompts := map[string]bool{}, map[string]bool{}
	for _, s := range []*Server{
		{ReadOnly: false},
		{ReadOnly: true},
		{OutDir: out},
	} {
		s.app = wire.AgentUseCases(seed(t))
		s.ContextDir = t.TempDir()
		s.New(context.Background())
		for _, n := range s.registered {
			tools[n] = true
		}
		for _, n := range s.registeredPrompts {
			prompts[n] = true
		}
	}
	same := func(kind string, got map[string]bool, list []string) {
		t.Helper()
		want := map[string]bool{}
		for _, n := range list {
			if want[n] {
				t.Errorf("%s %s is twice in the list", kind, n)
			}
			want[n] = true
		}
		for n := range got {
			if !want[n] {
				t.Errorf("%s %s is registered but not in the list", kind, n)
			}
		}
		for n := range want {
			if !got[n] {
				t.Errorf("%s %s is in the list but not registered", kind, n)
			}
		}
	}
	same("tool", tools, toolNameList)
	same("prompt", prompts, promptNameList)

	// design.md 4.3: no name the hook may allow ends another name of the list, nor has one
	// as its end (a prefix could then make one look like the other)
	all := slices.Concat(toolNameList, promptNameList)
	for rule := range LocalOnlyHookRules {
		for _, n := range all {
			if n != rule && (strings.HasSuffix(n, rule) || strings.HasSuffix(rule, n)) {
				t.Errorf("hook rule %s and %s: one ends the other", rule, n)
			}
		}
	}
}

func TestParseToolPrefix(t *testing.T) {
	for _, ok := range []string{"", "asagao_", "asagao", "a", "0", "_", "abcdefghij012345"} {
		p, err := ParseToolPrefix(ok)
		if err != nil || p.String() != ok {
			t.Errorf("%q: %v %q", ok, err, p.String())
		}
	}
	for _, bad := range []string{" ", "asagao_ ", " asagao_", "Asagao_", "asagao-", "abcdefghij0123456", "as.", "あ", "a\x1b", "a\n", "un"} {
		if _, err := ParseToolPrefix(bad); err == nil {
			t.Errorf("%q was taken", bad)
		} else if msg := i18n.Message(i18n.En, err); !strings.Contains(msg, "--tool-prefix") {
			t.Errorf("%q: %s", bad, msg)
		}
	}
	// a prefix that makes a name of the list another one (design.md 1)
	_, err := ParseToolPrefix("un")
	if en := i18n.Message(i18n.En, err); !strings.Contains(en, "unlink_pull_request") || !strings.Contains(en, "link_pull_request") {
		t.Errorf("en: %s", en)
	}
	if ja := i18n.Message(i18n.Ja, err); !strings.Contains(ja, "un + link_pull_request") || !strings.Contains(ja, "(unlink_pull_request)") {
		t.Errorf("ja: %s", ja)
	}
}

// Without a prefix, Public and Internal give the name as it is (design.md 3.4-7).
func TestToolPrefixNone(t *testing.T) {
	var p ToolPrefix
	for _, n := range append(slices.Concat(toolNameList, promptNameList), "", "asagao_get_task", "Get Task") {
		if got := p.Public(n); got != n {
			t.Errorf("Public(%q) = %q", n, got)
		}
		if got, ok := p.Internal(n); !ok || got != n {
			t.Errorf("Internal(%q) = %q %v", n, got, ok)
		}
		if _, ok := p.InternalTool(n); ok {
			t.Errorf("InternalTool(%q) without a prefix", n)
		}
	}
	q := toolPrefix(t, "asagao_")
	if got, ok := q.InternalTool("asagao_add_comment"); !ok || got != "add_comment" {
		t.Errorf("InternalTool = %q %v", got, ok)
	}
	for _, n := range []string{"add_comment", "asagao_", "asagao_nothing", "asagao_standup"} {
		if got, ok := q.InternalTool(n); ok {
			t.Errorf("InternalTool(%q) = %q", n, got)
		}
	}
}

// connectWatched is connect with an outermost middleware that keeps the tools of each
// tools/list as the server answered them (before they are written to the client).
func connectWatched(t *testing.T, s *Server) (*mcp.ClientSession, *[][]*mcp.Tool) {
	t.Helper()
	s.Now = func() time.Time { return testNow }
	ctx := context.Background()
	srv := s.New(ctx)
	var lists [][]*mcp.Tool
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if r, ok := res.(*mcp.ListToolsResult); ok {
				lists = append(lists, slices.Clone(r.Tools))
			}
			return res, err
		}
	})
	ct, st := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, &lists
}

// Without --tool-prefix nothing changes: the names are as before, and New adds no
// middleware (tools/list gives the tools as registered, the same pointers each time).
func TestToolPrefixNoneChangesNothing(t *testing.T) {
	ctx := context.Background()
	cs, lists := connectWatched(t, &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir()})
	names := listedTools(t, cs)
	listedTools(t, cs)
	if !slices.Contains(names, "list_tasks") || !slices.Contains(names, "add_comment") {
		t.Fatalf("names = %v", names)
	}
	if len(*lists) < 2 {
		t.Fatalf("lists = %d", len(*lists))
	}
	a, b := (*lists)[0], (*lists)[1]
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("tool %s is not the registered one", a[i].Name)
		}
	}
	if res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("list_tasks: %v %v", res, err)
	}
	if _, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "standup"}); err != nil {
		t.Fatal(err)
	}
}

// With a prefix every tool and prompt is listed and called by its name with it, the names
// without it are unknown, and listing again does not add it twice.
func TestToolPrefixNames(t *testing.T) {
	ctx := context.Background()
	plain := listedTools(t, connect(t, &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir()}))
	s := &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, "asagao_")}
	cs, lists := connectWatched(t, s)
	for range 2 {
		got := listedTools(t, cs)
		if len(got) != len(plain) {
			t.Fatalf("%d tools, %d without the prefix", len(got), len(plain))
		}
		for i, n := range got {
			if n != "asagao_"+plain[i] {
				t.Fatalf("tool %d = %s, want asagao_%s", i, n, plain[i])
			}
		}
	}
	// the registered tools keep their names: what the server lists are copies
	for _, list := range *lists {
		for _, tool := range list {
			if strings.HasPrefix(tool.Name, "asagao_asagao_") {
				t.Fatalf("twice: %s", tool.Name)
			}
		}
	}
	// a copy, made once for each tool (design.md 3.2), with the public name: the registered
	// tool keeps its name (listing again did not add the prefix twice, above)
	for _, list := range *lists {
		if !strings.HasPrefix(list[0].Name, "asagao_") {
			t.Fatalf("tools/list gives the registered tool %s, not a copy", list[0].Name)
		}
	}
	if len(*lists) >= 2 && (*lists)[0][0] != (*lists)[1][0] {
		t.Fatal("tools/list made the copy again")
	}
	var prompts []string
	for p, err := range cs.Prompts(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		prompts = append(prompts, p.Name)
	}
	slices.Sort(prompts)
	if want := []string{"asagao_ask_project", "asagao_ask_task", "asagao_standup", "asagao_triage_overdue", "asagao_weekly_review"}; !slices.Equal(prompts, want) {
		t.Fatalf("prompts = %v", prompts)
	}

	if res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "asagao_list_tasks", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("asagao_list_tasks: %v %v", res, err)
	}
	if res, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "asagao_standup"}); err != nil || len(res.Messages) == 0 {
		t.Fatalf("asagao_standup: %v %v", res, err)
	}
	for _, name := range []string{"list_tasks", "asagao_", "asagao_nothing", "asagao_asagao_list_tasks", "ASAGAO_list_tasks", "asagao_standup", ""} {
		_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		wantUnknown(t, err, "unknown tool", name)
	}
	for _, name := range []string{"standup", "asagao_", "asagao_list_tasks", "asagao_asagao_standup"} {
		_, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: name})
		wantUnknown(t, err, "unknown prompt", name)
	}
}

// A list with a wrong cursor is invalid params, as without a prefix: the middleware does
// not read the (typed nil) result of an error, which would stop the server.
func TestToolPrefixBadCursor(t *testing.T) {
	ctx := context.Background()
	s := &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, "asagao_")}
	cs := connect(t, s)
	for range 2 {
		_, err := cs.ListTools(ctx, &mcp.ListToolsParams{Cursor: "!!bad"})
		var je *jsonrpc.Error
		if !errors.As(err, &je) || je.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("tools/list: %v", err)
		}
		_, err = cs.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: "!!bad"})
		if !errors.As(err, &je) || je.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("prompts/list: %v", err)
		}
	}
	// the server is still there
	if names := listedTools(t, cs); len(names) == 0 || !strings.HasPrefix(names[0], "asagao_") {
		t.Fatalf("names = %v", names)
	}
}

// wantUnknown: err is the SDK's invalid params error naming name as the client gave it.
func wantUnknown(t *testing.T, err error, what, name string) {
	t.Helper()
	var je *jsonrpc.Error
	if !errors.As(err, &je) {
		t.Fatalf("%q: %v", name, err)
	}
	if je.Code != jsonrpc.CodeInvalidParams || !strings.Contains(je.Message, what+" \""+name+"\"") {
		t.Fatalf("%q: %d %s", name, je.Code, je.Message)
	}
}

// --allow-write keeps the internal names: with add_comment allowed, the only write tool
// listed is asagao_add_comment.
func TestToolPrefixAllowWrite(t *testing.T) {
	s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "add_comment")
	s.ToolPrefix = toolPrefix(t, "asagao_")
	var writes []string
	for _, n := range listedTools(t, connectEn(t, s)) {
		name, ok := strings.CutPrefix(n, "asagao_")
		if !ok {
			t.Fatalf("listed %s", n)
		}
		if writeTools[name] {
			writes = append(writes, n)
		}
	}
	if !slices.Equal(writes, []string{"asagao_add_comment"}) {
		t.Fatalf("writes = %v", writes)
	}
}

// A write --allow-write hides, called by its public name, is refused by the server as
// without a prefix, and the record names it by its internal name.
func TestToolPrefixRefusedIsRecordedInternally(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "create_task")
	s.ToolPrefix = toolPrefix(t, "asagao_")
	cs := connectAsEn(t, s, "claude-code")
	before, _, _, _ := st.OutboxCounts(ctx)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "asagao_add_comment", Arguments: map[string]any{"gid": "1002", "text": "hi"}})
	if err != nil || !res.IsError {
		t.Fatalf("%v %v", res, err)
	}
	ls := auditLines(t, path)
	if len(ls) != 1 {
		t.Fatalf("lines = %v", ls)
	}
	if l := ls[0]; l["event"] != "refused" || l["tool"] != "add_comment" {
		t.Fatalf("line = %v", l)
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
	// a write --read-only hides is unknown, as it is without a prefix
	ro := &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true, ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, "asagao_")}
	_, err = connect(t, ro).CallTool(ctx, &mcp.CallToolParams{Name: "asagao_add_comment", Arguments: map[string]any{"gid": "t1", "text": "hi"}})
	wantUnknown(t, err, "unknown tool", "asagao_add_comment")
}
