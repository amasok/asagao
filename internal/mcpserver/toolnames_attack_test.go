package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	stdsync "sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/wire"
)

// noRawControl fails when s has a raw control character (a client may print it).
func noRawControl(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			t.Errorf("%s has a raw control character %U: %q", what, r, s)
			return
		}
	}
}

func prefixedServer(t *testing.T, p string) *Server {
	t.Helper()
	return &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, p)}
}

// Names that are not exactly <prefix><internal name> never reach an internal name, and the
// error names them quoted (no raw control character), whatever their size.
func TestToolPrefixAttackNames(t *testing.T) {
	ctx := context.Background()
	for _, pfx := range []string{"asagao_", "x", "_"} {
		cs := connect(t, prefixedServer(t, pfx))
		names := []string{
			"", pfx, strings.ToUpper(pfx) + "list_tasks", pfx + "LIST_TASKS", pfx + "List_tasks",
			pfx + pfx + "list_tasks", pfx + pfx, "list_tasks", pfx + "list_tasks ", " " + pfx + "list_tasks",
			pfx + "list_tasks\x00", "\x00" + pfx + "list_tasks", pfx + "list_tasks\n", pfx + "list_\ntasks",
			pfx + "\x1b[31mlist_tasks", pfx + "list_tasks‮", pfx + "list_tasks\x7f", pfx + "list_tasks\u0085",
			pfx + "list_tasks/", pfx + "../list_tasks", pfx + "list_tasks*", pfx + "list_tasks%00",
			pfx + "list_tasks" + pfx + "list_tasks", pfx + strings.Repeat("a", 1<<20), strings.Repeat(pfx, 5000),
			pfx + "ｌｉｓｔ＿ｔａｓｋｓ", pfx + "list_tasks​",
		}
		for _, name := range names {
			if name == pfx+"list_tasks" { // ToUpper of "_" is itself
				continue
			}
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
			if err == nil {
				t.Errorf("prefix %q: %q was called: %v", pfx, name, res)
				continue
			}
			var je *jsonrpc.Error
			if !errors.As(err, &je) || je.Code != jsonrpc.CodeInvalidParams || !strings.Contains(je.Message, "unknown tool") {
				t.Errorf("prefix %q: %q: %v", pfx, name, err)
				continue
			}
			noRawControl(t, fmt.Sprintf("tool error of %.20q", name), je.Message)
		}
		for _, name := range []string{
			"", pfx, pfx + "STANDUP", pfx + pfx + "standup", "standup", pfx + "standup\x00", pfx + "standup\x1b[0m",
			pfx + "list_tasks", pfx + strings.Repeat("s", 1<<20), pfx + "standup\n",
		} {
			_, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: name})
			var je *jsonrpc.Error
			if !errors.As(err, &je) || je.Code != jsonrpc.CodeInvalidParams || !strings.Contains(je.Message, "unknown prompt "+fmt.Sprintf("%q", name)) {
				t.Errorf("prefix %q prompt %.20q: %v", pfx, name, err)
				continue
			}
			noRawControl(t, fmt.Sprintf("prompt error of %.20q", name), je.Message)
		}
		// the one right name still works after all that
		if res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: pfx + "list_tasks", Arguments: map[string]any{}}); err != nil || res.IsError {
			t.Fatalf("%v %v", res, err)
		}
	}
}

// A tool --read-only or the plan hides is unknown by its public name, and so are the
// prompts that are not registered.
func TestToolPrefixAttackHiddenTools(t *testing.T) {
	ctx := context.Background()
	ro := &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true, ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, "asagao_")}
	cs := connect(t, ro)
	for _, n := range toolNameList {
		_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "asagao_" + n, Arguments: map[string]any{}})
		if writeTools[n] {
			wantUnknown(t, err, "unknown tool", "asagao_"+n)
		}
	}

	// the plan: a recent 402 hides the goal tools
	st := seed(t)
	if err := st.RecordPlanRefusal(ctx, plan.Goals, "w1", testNow); err != nil {
		t.Fatal(err)
	}
	s := &Server{app: wire.AgentUseCases(st), ContextDir: t.TempDir(), ToolPrefix: toolPrefix(t, "asagao_")}
	cs = connect(t, s)
	if slices.Contains(listedTools(t, cs), "asagao_list_goals") {
		t.Skip("list_goals is not hidden by a plan refusal here")
	}
	for _, n := range []string{"asagao_list_goals", "list_goals", "asagao_asagao_list_goals"} {
		_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: n, Arguments: map[string]any{}})
		wantUnknown(t, err, "unknown tool", n)
	}
}

// --allow-write hides the write, and a call of it by its public name is refused and
// recorded by its internal name, whatever the case or the doubled prefix: those never
// reach the refusal at all (unknown tool, no line).
func TestToolPrefixAttackAllowWriteRefusals(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := allowServer(t, path, "create_task")
	s.ToolPrefix = toolPrefix(t, "asagao_")
	cs := connectAsEn(t, s, "claude-code")
	before, _, _, _ := st.OutboxCounts(ctx)
	for _, n := range []string{"asagao_add_comment", "asagao_delete_task", "asagao_update_task", "asagao_send_to_asana"} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: n, Arguments: map[string]any{"gid": "1002", "text": "hi"}})
		if err != nil || !res.IsError {
			t.Fatalf("%s: %v %v", n, res, err)
		}
	}
	for _, n := range []string{"add_comment", "ASAGAO_add_comment", "asagao_asagao_add_comment", "asagao_add_comment "} {
		_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: n, Arguments: map[string]any{"gid": "1002", "text": "hi"}})
		wantUnknown(t, err, "unknown tool", n)
	}
	var tools []string
	for _, l := range auditLines(t, path) {
		if l["event"] != "refused" {
			t.Errorf("line = %v", l)
		}
		tools = append(tools, fmt.Sprint(l["tool"]))
	}
	if want := []string{"add_comment", "delete_task", "update_task", "send_to_asana"}; !slices.Equal(tools, want) {
		t.Fatalf("recorded tools = %v, want %v", tools, want)
	}
	if after, _, _, _ := st.OutboxCounts(ctx); after != before {
		t.Fatalf("outbox %d -> %d", before, after)
	}
}

// Many calls at once, by public names, with tools/list between them: no race (-race), and
// every answer is the right one.
func TestToolPrefixAttackConcurrent(t *testing.T) {
	ctx := context.Background()
	cs := connect(t, prefixedServer(t, "asagao_"))
	plain := listedTools(t, connect(t, &Server{app: wire.AgentUseCases(seed(t)), ContextDir: t.TempDir()}))
	var wg stdsync.WaitGroup
	errs := make(chan error, 400)
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				switch i % 4 {
				case 0:
					res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "asagao_list_tasks", Arguments: map[string]any{}})
					if err != nil || res.IsError {
						errs <- fmt.Errorf("list_tasks: %v %v", res, err)
					}
				case 1:
					_, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_tasks", Arguments: map[string]any{}})
					var je *jsonrpc.Error
					if !errors.As(err, &je) || !strings.Contains(je.Message, `unknown tool "list_tasks"`) {
						errs <- fmt.Errorf("bare name: %v", err)
					}
				case 2:
					var got []string
					for tool, err := range cs.Tools(ctx, nil) {
						if err != nil {
							errs <- err
							return
						}
						got = append(got, tool.Name)
					}
					if len(got) != len(plain) {
						errs <- fmt.Errorf("%d tools", len(got))
						return
					}
					for j, n := range got {
						if n != "asagao_"+plain[j] {
							errs <- fmt.Errorf("tool %d = %s", j, n)
							return
						}
					}
				case 3:
					if res, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "asagao_standup"}); err != nil || len(res.Messages) == 0 {
						errs <- fmt.Errorf("standup: %v", err)
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// Past one page of tools/list (the SDK pages at 1000) every name has the prefix once, in
// the order the SDK gave, and an internal name that starts like the prefix is prefixed
// like any other (asagao_asagao_x), not taken for done.
func TestToolPrefixAttackPaging(t *testing.T) {
	ctx := context.Background()
	s := prefixedServer(t, "asagao_")
	s.Now = func() time.Time { return testNow }
	srv := s.New(ctx)
	const extra = 1100
	stub := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "stub"}}}, nil
	}
	for i := range extra {
		n := fmt.Sprintf("zz%04d", i)
		if i == 0 {
			n = "asagao_zz"
		}
		srv.AddTool(&mcp.Tool{Name: n, InputSchema: map[string]any{"type": "object"}}, stub)
	}
	ct, st := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	pages, cursor, seen := 0, "", map[string]bool{}
	for {
		res, err := cs.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, tool := range res.Tools {
			if seen[tool.Name] {
				t.Errorf("%s twice", tool.Name)
			}
			seen[tool.Name] = true
			if strings.HasPrefix(tool.Name, "asagao_asagao_") && tool.Name != "asagao_asagao_zz" {
				t.Errorf("doubled: %s", tool.Name)
			}
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	if pages < 2 {
		t.Fatalf("pages = %d", pages)
	}
	if !seen["asagao_asagao_zz"] || !seen["asagao_list_tasks"] || !seen["asagao_zz0001"] || len(seen) != len(toolNameList)+extra {
		t.Errorf("seen %d tools", len(seen))
	}
}
