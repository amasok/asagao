package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/poll"
	"github.com/amasok/asagao/internal/wire"
)

// take_agent_request and answer_agent_request (Issue #361, openspec/changes/archive/2026-12-23-agent-watch
// design-ask.md 3・4 章).

// tuiAsks are the use cases of the TUI's user on st, the server's store.
func tuiAsks(st *store.Store) *app.AgentRequests {
	return wire.UseCases(st).ForTUI("").AgentRequests(func() time.Time { return testNow })
}

// askServer makes s wait once and asks it in as the user does in the TUI: the request's id.
func askServer(t *testing.T, s *Server, st *store.Store, cs *mcp.ClientSession, in app.NewAgentRequest) string {
	t.Helper()
	addRow(t, s, st)
	mustCall(t, cs, "wait_for_activity", map[string]any{"cursor": "l0.a0"}, nil)
	poll.Until(t, "it takes requests", func() bool { return watcherOf(t, st).Takes })
	in.Watcher = s.watcherID()
	r, _, err := tuiAsks(st).Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

var askT1 = app.NewAgentRequest{Task: "t1", Scope: app.AskScopeTask, TargetName: "x", Question: "いつ終わる？"}

func TestTakeAndAnswerAgentRequest(t *testing.T) {
	s, st := watchServer(t)
	cs := connectAsEn(t, s, "claude-code")
	id := askServer(t, s, st, cs, askT1)
	wantError(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": "a"}, "not_taken: ")

	var took TakeAgentRequestOutput
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id}, &took)
	if took.ID != id || took.Scope != "task" || took.TargetGID != "t1" || took.Turn != 1 || !strings.Contains(took.Note, "answer_agent_request") ||
		!strings.Contains(took.Text, "いつ終わる？") || !strings.Contains(took.Text, "with answer_agent_request") || !strings.Contains(took.Text, "with get_task and list_tasks") {
		t.Errorf("%+v", took)
	}
	wantError(t, cs, "take_agent_request", map[string]any{"id": id}, "already_taken: ")
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id, "again": true}, nil)

	for _, args := range []map[string]any{{"id": id}, {"id": id, "answer": "a", "return_reason": "b"}, {"id": id, "answer": "", "return_reason": ""}} {
		wantError(t, cs, "answer_agent_request", args, "exactly one")
	}
	wantError(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": strings.Repeat("a", 64<<10+1)}, "at most 64 KiB")
	var out AnswerAgentRequestOutput
	// (a text that begins as a local-only gid is an answer as any other)
	mustCall(t, cs, "answer_agent_request", map[string]any{"id": strings.ToUpper(id), "answer": "desk:0123456789abcdef です"}, &out)
	if out.ID != id || out.Status != "answered" || out.Chat == "" || out.Turn != 1 {
		t.Errorf("%+v", out)
	}
	wantError(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": "b"}, "closed: ")
	ch, err := wire.UseCases(st).AgentChats(s.Now).Get(context.Background(), out.Chat)
	if err != nil || len(ch.TurnList) != 1 || ch.TurnList[0].Answer != "desk:0123456789abcdef です" || ch.TurnList[0].AnsweredBy != "mcp:claude-code" || ch.TurnList[0].AskedBy != "tui" {
		t.Errorf("%+v, %v", ch, err)
	}

	// it goes on in the conversation; given back, it leaves no turn
	in := askT1
	in.ChatID = out.Chat
	id = askServer(t, s, st, cs, in)
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id}, &took)
	if took.Turn != 2 || !strings.Contains(took.Text, "desk:0123456789abcdef です") {
		t.Errorf("%+v", took)
	}
	wantError(t, cs, "answer_agent_request", map[string]any{"id": id, "return_reason": strings.Repeat("x", 501)}, "500")
	mustCall(t, cs, "answer_agent_request", map[string]any{"id": id, "return_reason": "できない"}, &out)
	r, err := tuiAsks(st).Get(context.Background(), id)
	if err != nil || out.Status != "returned" || out.Chat != "" || r.State != agentwatch.Returned || r.Reason != "できない" {
		t.Errorf("%+v, %+v, %v", out, r, err)
	}
}

// get_agent_chat says who answered.
func TestAgentChatAnsweredBy(t *testing.T) {
	s, st := watchServer(t)
	s.Tools = nil
	cs := connectAsEn(t, s, "claude-code")
	id := askServer(t, s, st, cs, askT1)
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id}, nil)
	var out AnswerAgentRequestOutput
	mustCall(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": "a"}, &out)
	var chat GetAgentChatOutput
	mustCall(t, cs, "get_agent_chat", map[string]any{"chat": out.Chat}, &chat)
	if len(chat.TurnList) != 1 || chat.TurnList[0].AnsweredBy != "mcp:claude-code" || chat.TurnList[0].AskedBy != "tui" {
		t.Errorf("%+v", chat)
	}
}

// Another server on the same store, of the same name and lane, cannot take, answer nor give
// back the request: it is told as of one that is not there, whether it waited or not. A
// server that calls itself something else later still answers as what it was.
func TestAgentRequestOfAnotherServer(t *testing.T) {
	s, st := watchServer(t)
	cs := connectAsEn(t, s, "claude-code")
	id := askServer(t, s, st, cs, askT1)
	o := &Server{app: wire.AgentUseCases(st), Tools: toolSet(t, "core,watch"), Lane: "app", TUIFolder: "/home/someone/asagao"}
	t.Cleanup(o.StopWatching)
	other := connectAsEn(t, o, "claude-code")
	refused := func() {
		t.Helper()
		none := wantError(t, other, "take_agent_request", map[string]any{"id": "req:0000000000000000"}, "not_found: ")
		for tool, args := range map[string]map[string]any{
			"take_agent_request": {"id": id, "again": true}, "answer_agent_request": {"id": id, "answer": "a"},
		} {
			if got := wantError(t, other, tool, args); got != none || strings.Contains(got, "w:") {
				t.Errorf("%s: %q, want %q", tool, got, none)
			}
		}
		wantError(t, other, "take_agent_request", map[string]any{"id": id}, "not_found: ")
		wantError(t, other, "answer_agent_request", map[string]any{"id": id, "return_reason": "a"}, "not_found: ")
	}
	refused()
	mustCall(t, other, "wait_for_activity", map[string]any{"cursor": "l0.a0"}, nil)
	refused()
	mustCall(t, cs, "take_agent_request", map[string]any{"id": id}, nil)
	refused()
	mustCall(t, cs, "answer_agent_request", map[string]any{"id": id, "answer": "a"}, nil)
	refused()
}

// What a server that writes less may do with requests (design.md 4.5).
func TestAgentRequestToolsListed(t *testing.T) {
	both := []string{"answer_agent_request", "take_agent_request"}
	for name, c := range map[string]struct {
		change func(*Server)
		want   []string
		takes  bool
	}{
		"plain":          {func(*Server) {}, both, true},
		"pull-only":      {func(s *Server) { s.PullOnly = true }, both, true},
		"read-only":      {func(s *Server) { s.ReadOnly = true }, nil, false},
		"other writes":   {func(s *Server) { s.AllowWrite = allowOf(t, "create_task") }, nil, false},
		"one is allowed": {func(s *Server) { s.AllowWrite = allowOf(t, "take_agent_request") }, both[1:], false},
		"both are":       {func(s *Server) { s.AllowWrite = allowOf(t, both...) }, both, true},
		"one is listed":  {func(s *Server) { s.Tools = toolSet(t, "core,wait_for_activity,take_agent_request") }, both[1:], false},
	} {
		s, st := watchServer(t)
		c.change(s)
		cs := connectEn(t, s)
		var got []string
		for _, n := range listedTools(t, cs) {
			if slices.Contains(both, n) {
				got = append(got, n)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || s.takesRequests() != c.takes {
			t.Errorf("%s: %v, takes %v", name, got, s.takesRequests())
		}
		startWait(t, cs, map[string]any{"wait_sec": 600})
		poll.Until(t, name+" waits", func() bool { return watcherOf(t, st).Waiting == 1 })
		if watcherOf(t, st).Takes != c.takes {
			t.Errorf("%s: recorded otherwise", name)
		}
		if got := watcherOf(t, st).ReadOnly; got != s.ReadOnly {
			t.Errorf("%s: recorded as read-only %v", name, got)
		}
		for _, n := range both {
			if !slices.Contains(c.want, n) {
				res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: n, Arguments: map[string]any{"id": "req:0000000000000000", "answer": "a"}})
				if err == nil && (!res.IsError || strings.Contains(toolError(res), "not_found")) {
					t.Errorf("%s: %s is called", name, n)
				}
			}
		}
	}
}

// The material's text is given as it is with --tool-prefix, asagao's own words with the
// prefix; no answer or error says the id.
func TestTakeAgentRequestPrefix(t *testing.T) {
	s, st := watchServer(t)
	prefix, err := ParseToolPrefix("zz_")
	if err != nil {
		t.Fatal(err)
	}
	s.ToolPrefix = prefix
	cs := connectEn(t, s)
	startWaitNamed := func(args map[string]any, name string) string {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		if id := s.watcherID(); id != "" && strings.Contains(string(b), id) {
			t.Errorf("%s says the id: %s", name, b)
		}
		return string(b)
	}
	addRow(t, s, st)
	startWaitNamed(map[string]any{"cursor": "l0.a0"}, "zz_wait_for_activity")
	poll.Until(t, "it takes requests", func() bool { return watcherOf(t, st).Takes })
	in := askT1
	in.Watcher, in.Question = s.watcherID(), "list_tasks とは？"
	r, _, err := tuiAsks(st).Create(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	got := startWaitNamed(map[string]any{"id": r.ID, "redact": true}, "zz_take_agent_request")
	for _, want := range []string{"with zz_answer_agent_request.", "with zz_get_task and zz_list_tasks", `\nlist_tasks とは？`, "then call zz_answer_agent_request"} {
		if !strings.Contains(got, want) && !strings.Contains(got, strings.ReplaceAll(want, `\n`, `\\n`)) {
			t.Errorf("without %q: %s", want, got)
		}
	}
	if strings.Contains(got, "assignee: Me ") || !strings.Contains(got, "assignee: "+readmodel.RoleMe) {
		t.Errorf("redact: %s", got)
	}
	if plain := startWaitNamed(map[string]any{"id": r.ID, "again": true}, "zz_take_agent_request"); !strings.Contains(plain, "assignee: Me ") {
		t.Errorf("without redact: %s", plain)
	}
	startWaitNamed(map[string]any{"id": s.watcherID()}, "zz_take_agent_request")
	startWaitNamed(map[string]any{"id": s.watcherID(), "answer": "a"}, "zz_answer_agent_request")
	startWaitNamed(map[string]any{"id": r.ID, "answer": "a"}, "zz_answer_agent_request")
}
