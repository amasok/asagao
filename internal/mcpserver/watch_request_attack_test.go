package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/wire"
)

// Attacks on take_agent_request and answer_agent_request (Issue #361,
// openspec/changes/archive/2026-12-23-agent-watch design.md 4.3・4.5).

// With writes waiting for approval and a record of writes, taking and answering work, ask
// for no approval, send nothing and record nothing; no answer of any tool, to this server
// or another, says a watcher's id.
func TestAttackRequestWithApprovalAndAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	s, st := watchServer(t)
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	s.Audit, s.RequireApproval, s.Tools = log, true, nil
	cs := connectAsEn(t, s, "claude-code")
	id := askServer(t, s, st, cs, askT1)
	watcher := s.watcherID()
	secret := strings.TrimPrefix(watcher, "w:")
	o, _ := watchServer(t)
	o.app, o.Tools = s.app, nil
	other := connectAsEn(t, o, "other")

	said := func(who *mcp.ClientSession, name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := who.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(name, err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), secret) {
			t.Errorf("%s says the id: %s", name, b)
		}
		return string(b), res.IsError
	}
	ok := func(who *mcp.ClientSession, name string, args map[string]any) string {
		t.Helper()
		got, isErr := said(who, name, args)
		if isErr {
			t.Errorf("%s: %s", name, got)
		}
		return got
	}
	ok(cs, "take_agent_request", map[string]any{"id": id})
	out := ok(cs, "answer_agent_request", map[string]any{"id": id, "answer": "a"})
	said(cs, "answer_agent_request", map[string]any{"id": id, "answer": "a"}) // closed
	said(other, "take_agent_request", map[string]any{"id": id})
	for _, who := range []*mcp.ClientSession{cs, other} {
		ok(who, "wait_for_activity", map[string]any{"cursor": "l0.a0", "wait_sec": 0})
		ok(who, "list_agent_chats", nil)
		said(who, "list_local_activity", nil)
		said(who, "list_task_changes", nil)
	}
	_, chat, found := strings.Cut(out, `"chat":"`)
	chat, _, _ = strings.Cut(chat, `"`)
	if !found || chat == "" {
		t.Fatalf("no chat: %s", out)
	}
	ok(other, "get_agent_chat", map[string]any{"chat": chat})

	if waiting, err := st.ListApprovals(context.Background(), true); err != nil || len(waiting) != 0 {
		t.Errorf("approvals: %+v, %v", waiting, err)
	}
	if ops, err := st.PendingOps(context.Background()); err != nil || len(ops) != 0 {
		t.Errorf("outbox: %+v, %v", ops, err)
	}
	if b, err := os.ReadFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Error(err)
	} else if len(b) != 0 {
		t.Errorf("recorded: %s", b)
	}
}

// Many calls at once on one server: one takes, one ends, and the conversation has one turn.
func TestAttackRequestToolsAtOnce(t *testing.T) {
	s, st := watchServer(t)
	s.Tools = nil
	cs := connectAsEn(t, s, "claude-code")
	for range 5 {
		id := askServer(t, s, st, cs, askT1)
		atOnce := func(name string, args func(int) map[string]any, lost string) {
			t.Helper()
			var wg stdsync.WaitGroup
			res := make([]*mcp.CallToolResult, 6)
			for i := range res {
				wg.Add(1)
				go func() {
					defer wg.Done()
					res[i], _ = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args(i)})
				}()
			}
			wg.Wait()
			won := 0
			for _, r := range res {
				switch {
				case r == nil:
					t.Errorf("%s: no result", name)
				case !r.IsError:
					won++
				case !strings.HasPrefix(toolError(r), lost):
					t.Errorf("%s: %s", name, toolError(r))
				}
			}
			if won != 1 {
				t.Errorf("%s: %d won", name, won)
			}
		}
		atOnce("take_agent_request", func(int) map[string]any { return map[string]any{"id": id} }, "already_taken: ")
		atOnce("answer_agent_request", func(i int) map[string]any {
			if i%2 == 1 {
				return map[string]any{"id": id, "return_reason": "no"}
			}
			return map[string]any{"id": id, "answer": "a"}
		}, "closed: ")
		r, err := tuiAsks(st).Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		var chats ListAgentChatsOutput
		mustCall(t, cs, "list_agent_chats", nil, &chats)
		turns := 0
		for _, c := range chats.Chats {
			turns += c.Turns
		}
		want := 0
		if r.ChatID != "" {
			want = 1
		}
		if turns != want {
			t.Errorf("%s: %d turns", r.State, turns)
		}
		for _, c := range chats.Chats {
			if err := wire.UseCases(st).AgentChats(s.Now).Delete(context.Background(), c.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// An answer of control characters only, or over 64 KiB, is refused through the wire too.
func TestAttackRequestAnswerRefused(t *testing.T) {
	s, st := watchServer(t)
	cs := connectAsEn(t, s, "claude-code")
	id := askServer(t, s, st, cs, askT1)
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id}, nil)
	for _, args := range []map[string]any{
		{"id": id, "answer": "\x1b\x07\u202e \n"},
		{"id": id, "answer": strings.Repeat("あ", (64<<10)/3+1)},
		{"id": id, "return_reason": "\x1b\n\u202e"},
		{"id": id, "return_reason": "  "},
	} {
		if res := call(t, cs, "answer_agent_request", args, nil); !res.IsError {
			t.Errorf("accepted: %.60q", args)
		}
	}
	mustCall(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": strings.Repeat("a", 64<<10)}, nil)
}
