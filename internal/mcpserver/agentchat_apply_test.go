package mcpserver

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/wire"
)

// get_agent_chat's proposals and apply_agent_chat_proposals (Issue #262 段 4,
// openspec/changes/archive/2026-12-15-agent-chat design-proposals.md 4 章).

const applyAnswer = "答えです。\n\n```asagao-proposals\n" +
	`{"kind":"subtask","name":"見積もり\u001b]52;c;Zm9v\u0007を頼む","notes":"12/20 まで‮"}` + "\n" +
	`{"kind":"memo","text":"A 社は年明けまで動けない。"}` + "\n" +
	`{"kind":"subtask","parent":"999","name":"置けない"}` + "\n```\n"

func TestApplyAgentChatProposals(t *testing.T) {
	st := seedNumeric(t)
	u := wire.UseCases(st)
	s := &Server{app: u.ForAgents(), BackupDir: filepath.Join(t.TempDir(), "backups")}
	cs := connectAs(t, s, "claude-code")
	id := addChatTurn(t, u, "", app.AskScopeTask, "1002", "どうする？", applyAnswer)

	var got GetAgentChatOutput
	mustCall(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
	ps := got.TurnList[0].Proposals
	if len(ps) != 3 || !ps[0].Placeable || !ps[1].Placeable || ps[2].Placeable || ps[2].Reason == "" || ps[2].Parent != "999" ||
		ps[1].Kind != "memo" || got.TurnList[0].ProposalSource != "block" || ps[0].PlacedOn != "1002" {
		t.Fatalf("proposals %+v", ps)
	}
	if strings.ContainsAny(ps[0].Name+ps[0].Text, "\x1b\x07‮") {
		t.Errorf("control characters: %q %q", ps[0].Name, ps[0].Text)
	}
	before := deskTaskCount(t, s)

	// refused, nothing made: an unplaceable one picked, 11 picked, a number twice, no turn,
	// an argument that is not one (a name cannot be given)
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 3}}, "3")
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2, 3, 1, 2, 3, 1, 2, 3, 1, 2}})
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 1}})
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "pick": []int{1}})
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1}, "name": "上書き"})
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 2, "pick": []int{1}})
	var out ApplyAgentChatProposalsOutput
	mustCall(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2}, "dry_run": true}, &out)
	if !out.DryRun || len(out.Picked) != 2 || len(out.Made) != 0 || !out.LocalOnly {
		t.Errorf("dry run %+v", out)
	}
	if deskTaskCount(t, s) != before {
		t.Fatal("written before the real call")
	}

	mustCall(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1, 2}}, &out)
	if len(out.Made) != 2 || out.Made[0].Kind != "subtask" || out.Made[1].Kind != "memo" || out.Sent {
		t.Fatalf("made %+v", out)
	}
	r, err := u.Query().ReadTask(context.Background(), out.Made[0].GID)
	if err != nil || r.Task == nil || r.Task.CreatedBy != "mcp:claude-code" || r.Task.ParentGID != "1002" ||
		!strings.Contains(r.Task.Notes, "— エージェントとの会話 "+id+" の回 1 の案 1 から (") {
		t.Errorf("subtask %v %+v", err, r.Task)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) > 0 {
		t.Errorf("outbox %d", len(ops))
	}
	// the second time: refused, nothing made
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": id, "turn": 1, "pick": []int{1}}, out.Made[0].GID)
	mustCall(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
	if a := got.TurnList[0].Proposals[0].Applied; len(a) != 1 || a[0] != out.Made[0].GID {
		t.Errorf("applied %v", a)
	}
}

// deskTaskCount is how many local-only tasks there are.
func deskTaskCount(t *testing.T, s *Server) int {
	t.Helper()
	tasks, err := s.query().ListTasksWhere(context.Background(), app.TaskList{Where: app.WhereLocal})
	if err != nil {
		t.Fatal(err)
	}
	return len(tasks)
}

// The modes: not with --read-only; with --allow-write only when named (refused by name
// otherwise); the hook allows its dry run alone, with --tool-prefix too.
func TestApplyAgentChatProposalsModes(t *testing.T) {
	ro := connect(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true})
	if slices.Contains(listedTools(t, ro), "apply_agent_chat_proposals") {
		t.Error("listed with --read-only")
	}
	other, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "add_comment")
	cs := connect(t, other)
	if slices.Contains(listedTools(t, cs), "apply_agent_chat_proposals") {
		t.Error("listed with --allow-write of another tool")
	}
	wantError(t, cs, "apply_agent_chat_proposals", map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []int{1}, "dry_run": true})
	named, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "apply_agent_chat_proposals")
	if !slices.Contains(listedTools(t, connect(t, named)), "apply_agent_chat_proposals") {
		t.Error("not listed when named")
	}
	in := map[string]any{"chat": "chat:0123456789abcdef", "turn": 1, "pick": []any{1}, "dry_run": true}
	p := toolPrefix(t, "zz_")
	if !AllowLocalOnlyCall("asana", p, "mcp__asana__zz_apply_agent_chat_proposals", in) ||
		AllowLocalOnlyCall("asana", p, "mcp__asana__apply_agent_chat_proposals", in) {
		t.Error("the hook and --tool-prefix")
	}
	delete(in, "dry_run")
	if AllowLocalOnlyCall("asana", p, "mcp__asana__zz_apply_agent_chat_proposals", in) ||
		AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__apply_agent_chat_proposals", in) {
		t.Error("the hook allows the call that makes them")
	}
}
