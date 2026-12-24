package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/wire"
)

// Breaking apply_agent_chat_proposals and its hook rule (Issue #262 段 4,
// design-proposals.md 4・5 章).

// rawText is the result as it goes to the client (the structured content as JSON).
func rawText(res *mcp.CallToolResult) string {
	sc, _ := json.Marshal(res.StructuredContent)
	return string(sc)
}

// decodedHasControl reports whether a string of the JSON in raw, once decoded, has a
// character that drives a terminal (what a client prints).
func decodedHasControl(t *testing.T, raw string) (string, bool) {
	t.Helper()
	var walk func(v any) (string, bool)
	walk = func(v any) (string, bool) {
		switch x := v.(type) {
		case string:
			for _, r := range x {
				if r != '\n' && r != '\t' && oneline.Dropped(r) {
					return x, true
				}
			}
		case []any:
			for _, e := range x {
				if s, bad := walk(e); bad {
					return s, true
				}
			}
		case map[string]any:
			for _, e := range x {
				if s, bad := walk(e); bad {
					return s, true
				}
			}
		}
		return "", false
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	return walk(v)
}

const evil = `\u001b]52;c;Zm9v\u0007‮⁦\u0085\u009b[2J`

func TestApplyAgentChatProposalsControlCharsAttack(t *testing.T) {
	st := seedNumeric(t)
	u := wire.UseCases(st)
	s := &Server{app: u.ForAgents(), BackupDir: filepath.Join(t.TempDir(), "backups")}
	cs := connectAs(t, s, "claude-code")
	ans := "答え\n```asagao-proposals\n" +
		`{"kind":"subtask","name":"N` + evil + `","notes":"T` + evil + `"}` + "\n" +
		`{"kind":"memo","text":"M` + evil + `"}` + "\n" +
		`{"kind":"subtask","parent":"9` + evil + `9","name":"置けない` + evil + `"}` + "\n```\n"
	id := addChatTurn(t, u, "", app.AskScopeTask, "1002", "Q"+"\x1b[2J", ans)

	for _, call1 := range []struct {
		name string
		args map[string]any
	}{
		{"get_agent_chat", map[string]any{"chat": id}},
		{"apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2}, "dry_run": true}},
		{"apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2}}},
		{"get_agent_chat", map[string]any{"chat": id}},
		{"apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2}}}, // refused: made already
	} {
		res := call(t, cs, call1.name, call1.args, nil)
		raw := rawText(res)
		if res.IsError {
			raw = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(toolError(res)) + `"`
		}
		if s, bad := decodedHasControl(t, raw); bad {
			t.Errorf("%s: control character in %q", call1.name, s)
		}
	}
}

// A proposal cannot be made under another writer: the client's name decides, a control
// character in it does not reach what is made, and --read-only has no such tool.
func TestApplyAgentChatProposalsWriterAttack(t *testing.T) {
	st := seedNumeric(t)
	u := wire.UseCases(st)
	s := &Server{app: u.ForAgents(), BackupDir: filepath.Join(t.TempDir(), "backups")}
	cs := connectAs(t, s, "ev\x1b[2Jil‮")
	id := addChatTurn(t, u, "", app.AskScopeTask, "1002", "Q", "```asagao-proposals\n"+`{"kind":"subtask","name":"x","by":"tui","created_by":"tui"}`+"\n```\n")
	var out ApplyAgentChatProposalsOutput
	res := call(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1}}, &out)
	if res.IsError {
		t.Skipf("a client name with control characters is refused: %s", toolError(res))
	}
	r, err := u.Query().ReadTask(context.Background(), out.Made[0].GID)
	if err != nil || r.Task == nil {
		t.Fatalf("%v %+v", err, out)
	}
	if !strings.HasPrefix(r.Task.CreatedBy, "mcp:") || strings.ContainsFunc(r.Task.CreatedBy, oneline.Dropped) {
		t.Errorf("created by %q", r.Task.CreatedBy)
	}
	// no outbox
	if ops, _ := st.ListOps(context.Background()); len(ops) > 0 {
		t.Errorf("outbox %d", len(ops))
	}

	ro := connectAs(t, &Server{app: u.ForAgents(), ReadOnly: true}, "x")
	tools, err := ro.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "apply_agent_chat_proposals" {
			t.Error("a read-only server has apply_agent_chat_proposals")
		}
	}
}

// Two calls at once: one makes the proposal, the other is refused whole.
func TestApplyAgentChatProposalsConcurrentAttack(t *testing.T) {
	st := seedNumeric(t)
	u := wire.UseCases(st)
	s := &Server{app: u.ForAgents(), BackupDir: filepath.Join(t.TempDir(), "backups")}
	cs := connectAs(t, s, "claude-code")
	id := addChatTurn(t, u, "", app.AskScopeTask, "1002", "Q", "```asagao-proposals\n"+`{"kind":"subtask","name":"一度"}`+"\n```\n")
	before := deskTaskCount(t, s)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "apply_agent_chat_proposals",
				Arguments: map[string]any{"chat": id, "turn": 1, "pick": []int{1}}})
			if err == nil && !res.IsError {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 || deskTaskCount(t, s) != before+1 {
		t.Errorf("succeeded %d, tasks %d → %d", ok, before, deskTaskCount(t, s))
	}
}

// The hook (design-proposals.md 4 章): only a dry run that is the JSON boolean true, with
// nothing that could be confirm or dry_run in another case; the same under --tool-prefix.
func TestApplyAgentChatProposalsHookAttack(t *testing.T) {
	const d = "desk:0123456789abcdef"
	cases := []struct {
		name  string
		input map[string]any
		want  bool
	}{
		{"dry run true", map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1.0}, "dry_run": true}, true},
		{"only dry_run", map[string]any{"dry_run": true}, true},
		{"no dry_run", map[string]any{"chat": "c", "turn": 1, "pick": []any{1.0}}, false},
		{"dry_run false", map[string]any{"dry_run": false}, false},
		{"dry_run string", map[string]any{"dry_run": "true"}, false},
		{"dry_run number", map[string]any{"dry_run": 1.0}, false},
		{"dry_run null", map[string]any{"dry_run": nil}, false},
		{"dry_run list", map[string]any{"dry_run": []any{true}}, false},
		{"upper-case key", map[string]any{"DRY_RUN": true}, false},
		{"both keys", map[string]any{"dry_run": true, "Dry_Run": false}, false},
		{"confirm", map[string]any{"dry_run": true, "confirm": "x"}, false},
		{"confirm false", map[string]any{"dry_run": true, "confirm": false}, false},
		{"Confirm", map[string]any{"dry_run": true, "Confirm": true}, false},
		{"desk gids do not help", map[string]any{"chat": d, "gid": d, "project": d, "local_only": true}, false},
		{"nil input", nil, false},
	}
	p, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		for _, server := range []string{"", "work"} {
			reg := server
			if reg == "" {
				reg = "asana"
			}
			if got := AllowLocalOnlyCall(server, ToolPrefix{}, "mcp__"+reg+"__apply_agent_chat_proposals", c.input); got != c.want {
				t.Errorf("%s (server %q): %v, want %v", c.name, server, got, c.want)
			}
			if got := AllowLocalOnlyCall(server, p, "mcp__"+reg+"__asagao_apply_agent_chat_proposals", c.input); got != c.want {
				t.Errorf("%s prefixed (server %q): %v, want %v", c.name, server, got, c.want)
			}
			if AllowLocalOnlyCall(server, p, "mcp__"+reg+"__apply_agent_chat_proposals", c.input) {
				t.Errorf("%s: the name without the prefix is allowed", c.name)
			}
			if AllowLocalOnlyCall(server, ToolPrefix{}, "mcp__"+reg+"__asagao_apply_agent_chat_proposals", c.input) {
				t.Errorf("%s: a prefixed name is allowed with no prefix", c.name)
			}
			// near names are not the tool
			for _, name := range []string{"apply_agent_chat_proposals_", "Apply_Agent_Chat_Proposals", "apply_agent_chat_proposal", " apply_agent_chat_proposals"} {
				if AllowLocalOnlyCall(server, ToolPrefix{}, "mcp__"+reg+"__"+name, c.input) {
					t.Errorf("%s: %q allowed", c.name, name)
				}
			}
		}
	}
	// read tools stay allowed whatever the input; the proposals' reads are not writes
	for _, tool := range []string{"list_agent_chats", "get_agent_chat"} {
		if !AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__"+tool, map[string]any{}) {
			t.Errorf("%s not allowed", tool)
		}
	}
}
