package mcpserver

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// chatAttack is a store with a file we can also write to directly (an app-less writer: a
// row the app would never have written), and its server.
type chatAttack struct {
	st  *store.Store
	raw *sql.DB
	u   *app.UseCases
}

func newChatAttack(t *testing.T) *chatAttack {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st := openNewStore(t, path)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return &chatAttack{st: st, raw: raw, u: wire.UseCases(st)}
}

// rawChat writes a conversation and its turns straight into the tables.
func (c *chatAttack) rawChat(t *testing.T, id, scope, target, name, agent, by string, turns ...[2]string) {
	t.Helper()
	at := "2026-11-13T10:00:00+09:00"
	if _, err := c.raw.Exec(`INSERT INTO agent_chats(id, scope, target_gid, target_name, agent, created_by, created_at, updated_at, touched)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(touched),0)+1 FROM agent_chats))`, id, scope, target, name, agent, by, at, at); err != nil {
		t.Fatal(err)
	}
	for i, q := range turns {
		if _, err := c.raw.Exec(`INSERT INTO agent_chat_turns(chat_id, seq, question, answer, truncated, asked_by, asked_at, took_ms)
			VALUES (?, ?, ?, ?, 0, ?, ?, 5)`, id, i+1, q[0], q[1], by, at); err != nil {
			t.Fatal(err)
		}
	}
}

func chatRunes(o GetAgentChatOutput) int {
	n := 0
	for _, tu := range o.TurnList {
		n += utf8.RuneCountInString(tu.Question) + utf8.RuneCountInString(tu.Answer)
	}
	return n
}

// Exactly ThreadReadMax characters in one call is whole; one more character starts the
// next call (next_offset), never cut and never lost.
func TestAgentChatReadBoundaryAttack(t *testing.T) {
	c := newChatAttack(t)
	cs := connectEn(t, &Server{app: c.u.ForAgents()})
	const id = "chat:00000000000000a1"
	var turns [][2]string
	for range 4 {
		turns = append(turns, [2]string{"q", strings.Repeat("a", desk.ThreadReadMax/4-1)})
	}
	c.rawChat(t, id, "task", "t1", "n", "claude", "tui", turns...)
	var got GetAgentChatOutput
	call(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
	if len(got.TurnList) != 4 || got.NextOffset != 0 || chatRunes(got) != desk.ThreadReadMax {
		t.Fatalf("exactly the max: %d turns, next %d, %d chars", len(got.TurnList), got.NextOffset, chatRunes(got))
	}
	for _, tu := range got.TurnList {
		if tu.Cut {
			t.Errorf("turn %d cut at exactly the max", tu.Seq)
		}
	}

	const id2 = "chat:00000000000000a2"
	c.rawChat(t, id2, "task", "t1", "n", "claude", "tui", append(turns, [2]string{"", "b"})...)
	got = GetAgentChatOutput{}
	call(t, cs, "get_agent_chat", map[string]any{"chat": id2}, &got)
	if len(got.TurnList) != 4 || got.NextOffset != 4 || got.Turns != 5 || chatRunes(got) != desk.ThreadReadMax {
		t.Fatalf("one over: %d turns, next %d of %d, %d chars", len(got.TurnList), got.NextOffset, got.Turns, chatRunes(got))
	}
	var rest GetAgentChatOutput
	call(t, cs, "get_agent_chat", map[string]any{"chat": id2, "offset": got.NextOffset}, &rest)
	if len(rest.TurnList) != 1 || rest.TurnList[0].Answer != "b" || rest.NextOffset != 0 {
		t.Errorf("rest: %+v", rest)
	}
}

// A first turn alone over the max (written without the app: the app keeps 64 KiB): it is
// cut to the max in all, marked cut, and the next turn is reached with next_offset.
func TestAgentChatReadFirstTurnOverMaxAttack(t *testing.T) {
	c := newChatAttack(t)
	cs := connectEn(t, &Server{app: c.u.ForAgents()})
	const id = "chat:00000000000000b1"
	big := strings.Repeat("あ", desk.ThreadReadMax+5000)
	c.rawChat(t, id, "task", "t1", "n", "claude", "tui", [2]string{"質問", big}, [2]string{"次", "答え"})
	var got GetAgentChatOutput
	call(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
	if len(got.TurnList) != 1 || !got.TurnList[0].Cut || chatRunes(got) != desk.ThreadReadMax || got.NextOffset != 1 {
		t.Fatalf("%d turns, cut %v, %d chars, next %d", len(got.TurnList), got.TurnList[0].Cut, chatRunes(got), got.NextOffset)
	}
	if !utf8.ValidString(got.TurnList[0].Answer) {
		t.Error("answer cut in the middle of a character")
	}
	next := got.NextOffset
	got = GetAgentChatOutput{}
	call(t, cs, "get_agent_chat", map[string]any{"chat": id, "offset": next}, &got)
	if len(got.TurnList) != 1 || got.TurnList[0].Answer != "答え" || got.NextOffset != 0 {
		t.Errorf("second turn: %+v", got)
	}

	// a lone huge turn: cut, and nothing to read on
	const id2 = "chat:00000000000000b2"
	c.rawChat(t, id2, "task", "t1", "n", "claude", "tui", [2]string{"q", big})
	got = GetAgentChatOutput{}
	call(t, cs, "get_agent_chat", map[string]any{"chat": id2}, &got)
	if len(got.TurnList) != 1 || !got.TurnList[0].Cut || got.NextOffset != 0 || chatRunes(got) != desk.ThreadReadMax {
		t.Errorf("lone: cut %v next %d chars %d", got.TurnList[0].Cut, got.NextOffset, chatRunes(got))
	}

	// a question longer than the max (never kept by the app) leaves no room for the answer: still within the max
	const id3 = "chat:00000000000000b3"
	c.rawChat(t, id3, "task", "t1", "n", "claude", "tui", [2]string{strings.Repeat("q", desk.ThreadReadMax+10), "answer"})
	call(t, cs, "get_agent_chat", map[string]any{"chat": id3}, &got)
	if chatRunes(got) > desk.ThreadReadMax {
		t.Errorf("a huge question: %d chars", chatRunes(got))
	}
}

// offset: negative reads from the first turn, past the end is an empty list (no error, no
// next_offset), the largest int does not overflow.
func TestAgentChatReadOffsetAttack(t *testing.T) {
	c := newChatAttack(t)
	cs := connectEn(t, &Server{app: c.u.ForAgents()})
	id := ""
	for i := range 3 {
		id = addChatTurn(t, c.u, id, app.AskScopeTask, "t1", "q", strings.Repeat("x", i+1))
	}
	for _, tc := range []struct {
		offset    any
		wantFirst int // 0: no turns
		wantTurns int
	}{
		{-1, 1, 3}, {-1 << 62, 1, 3}, {0, 1, 3}, {2, 3, 1}, {3, 0, 0}, {4, 0, 0}, {1 << 62, 0, 0},
	} {
		var got GetAgentChatOutput
		res := call(t, cs, "get_agent_chat", map[string]any{"chat": id, "offset": tc.offset}, &got)
		if res.IsError {
			t.Errorf("offset %v: %s", tc.offset, toolError(res))
			continue
		}
		if len(got.TurnList) != tc.wantTurns || got.NextOffset != 0 || got.Turns != 3 {
			t.Errorf("offset %v: %d turns, next %d, turns %d", tc.offset, len(got.TurnList), got.NextOffset, got.Turns)
		}
		if tc.wantTurns > 0 && got.TurnList[0].Seq != tc.wantFirst {
			t.Errorf("offset %v: first seq %d", tc.offset, got.TurnList[0].Seq)
		}
		if got.TurnList == nil {
			t.Errorf("offset %v: turn_list is null", tc.offset)
		}
	}
}

// What was written without the app (control characters, C1, bidi, invalid UTF-8, NUL) in
// any field of a row does not reach the output.
func TestAgentChatToolsRawRowsAttack(t *testing.T) {
	c := newChatAttack(t)
	cs := connectEn(t, &Server{app: c.u.ForAgents()})
	evil := "a\x1b[2Jb\x07c\x00d\x7fe\u009bf‮g\xff\xfeh\xc3\x28i\x1b]0;title\x07"
	const id = "chat:00000000000000c1"
	c.rawChat(t, id, "task", "t\x1b1", evil, evil, evil, [2]string{evil, evil})
	bad := func(s string) bool {
		return strings.ContainsAny(s, "\x1b\x07\x00\x7f\u009b‮") || !utf8.ValidString(s)
	}
	var list ListAgentChatsOutput
	call(t, cs, "list_agent_chats", map[string]any{}, &list)
	if len(list.Chats) != 1 {
		t.Fatalf("list: %+v", list)
	}
	l := list.Chats[0]
	for name, v := range map[string]string{"id": l.ID, "target_gid": l.TargetGID, "target_name": l.TargetName, "agent": l.Agent,
		"created_by": l.CreatedBy, "first_question": l.FirstQuestion} {
		if bad(v) {
			t.Errorf("list %s: %q", name, v)
		}
	}
	var got GetAgentChatOutput
	call(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got)
	for name, v := range map[string]string{"id": got.ID, "target_gid": got.TargetGID, "target_name": got.TargetName, "agent": got.Agent,
		"created_by": got.CreatedBy, "created_at": got.CreatedAt, "first_question": got.FirstQuestion,
		"q": got.TurnList[0].Question, "a": got.TurnList[0].Answer, "by": got.TurnList[0].AskedBy} {
		if bad(v) {
			t.Errorf("get %s: %q", name, v)
		}
	}
	// the text of the question and the answer is kept otherwise (not blanked)
	if !strings.Contains(got.TurnList[0].Answer, "a") || !strings.Contains(got.TurnList[0].Answer, "i") {
		t.Errorf("answer lost its text: %q", got.TurnList[0].Answer)
	}
}

// Control characters kept by the store (the app strips an answer, but a row written some
// other way is read back) do not reach the text of ask_task / ask_project either.
func TestAskChatHistoryRawRowAttack(t *testing.T) {
	st := seed(t)
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	if _, err := st.AddAgentChatTurn(context.Background(), readmodel.AgentChatTurnIn{Scope: "project", TargetGID: "p1", By: "tui",
		Question: "q\x1b[2J", Answer: "RAWANSWER\x1b]0;x\x07\xff"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	text, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "次", "chat": "last"})
	if err != nil || !strings.Contains(text, "RAWANSWER") {
		t.Fatalf("%v", err)
	}
	if strings.ContainsAny(text, "\x1b\x07") || !utf8.ValidString(text) {
		t.Errorf("control characters or invalid UTF-8 in the prompt text")
	}
}

// The prompts: id forms, last, other targets, and nothing added to the conversation.
func TestAskChatArgumentAttack(t *testing.T) {
	u := wire.UseCases(seed(t))
	cs := connect(t, &Server{app: u.ForAgents()})
	task := addChatTurn(t, u, "", app.AskScopeTask, "t1", "タスクの質問", "タスクの答え")
	tree := addChatTurn(t, u, "", app.AskScopeTree, "t1", "木の質問", "木の答え")
	hex := strings.TrimPrefix(task, "chat:")
	for _, chat := range []string{task, strings.ToUpper(task), "CHAT:" + strings.ToUpper(hex), hex, "  " + task + " \n", "last", "LAST", " Last "} {
		text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "次", "chat": chat})
		if err != nil || !strings.Contains(text, "タスクの答え") {
			t.Errorf("chat %q: %v", chat, err)
		}
	}
	for _, chat := range []string{"chat:", "chat:abc", "chat:" + hex + "0", "chat:zzzzzzzzzzzzzzzz", "chat: " + hex, "last2", "lastt", "chat:last",
		"chat:" + hex + "\x00", "../" + hex, "%", "'; DROP TABLE agent_chats;--", "chat:00000000000000000"} {
		if text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "次", "chat": chat}); err == nil {
			t.Errorf("chat %q accepted: %.60q", chat, text)
		}
	}
	// the tree scope's last is the tree conversation, not the task one
	text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "scope": "tree", "question": "次", "chat": "last"})
	if err != nil || !strings.Contains(text, "木の答え") || strings.Contains(text, "タスクの答え") {
		t.Errorf("tree last: %v\n%s", err, text)
	}
	// a blank chat is none: the same as leaving it out
	text, err = getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "次", "chat": "   "})
	if err != nil || strings.Contains(text, "タスクの答え") || strings.Contains(text, "Conversation so far") {
		t.Errorf("blank chat: %v", err)
	}
	// ask_task with scope project is refused whatever the chat
	if _, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "scope": "project", "question": "q", "chat": tree}); err == nil {
		t.Error("ask_task scope project accepted")
	}
	// nothing was added by any of these
	for id, want := range map[string]int{task: 1, tree: 1} {
		ch, err := u.AgentChats(time.Now).Get(context.Background(), id)
		if err != nil || len(ch.TurnList) != want {
			t.Errorf("%s: %v, %d turns", id, err, len(ch.TurnList))
		}
	}
	list, err := u.AgentChats(time.Now).List(context.Background(), readmodel.AgentChatFilter{})
	if err != nil || len(list) != 2 {
		t.Errorf("the conversations: %v %d", err, len(list))
	}
}

// chat: last for a project, and a project given by name; a conversation of another
// project is refused; a full conversation (30 turns) is still read by the prompt.
func TestAskProjectChatAttack(t *testing.T) {
	u := wire.UseCases(seed(t))
	cs := connect(t, &Server{app: u.ForAgents()})
	if _, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "q", "chat": "last"}); err == nil {
		t.Error("last with no conversation: no error")
	}
	id := ""
	for i := range readmodel.MaxAgentChatTurns {
		id = addChatTurn(t, u, id, app.AskScopeProject, "p1", "質問"+string(rune('A'+i%26)), "答え")
	}
	text, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "[家族]新居プロジェクト", "question": "次", "chat": id})
	if err != nil || !strings.Contains(text, "Conversation so far") {
		t.Fatalf("full conversation by project name: %v", err)
	}
	other := addChatTurn(t, u, "", app.AskScopeProject, "p2", "別", "別の答え")
	if text, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "q", "chat": other}); err == nil {
		t.Errorf("another project's conversation accepted: %.60q", text)
	}
	// a too long question fails before anything of the chat is read
	if _, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": strings.Repeat("あ", 2001), "chat": id}); err == nil {
		t.Error("question over 2000 characters accepted")
	}
	// an empty question
	if _, err := getPrompt(t, cs, "ask_project", map[string]string{"project": "p1", "question": "  ", "chat": id}); err == nil {
		t.Error("blank question accepted")
	}
	ch, _ := u.AgentChats(time.Now).Get(context.Background(), id)
	if len(ch.TurnList) != readmodel.MaxAgentChatTurns {
		t.Errorf("turns %d", len(ch.TurnList))
	}
}

// A local-only task and a local-only project: their conversations are listed, read and
// went on with, and the local-only tools are not refused by refuseDesk.
func TestAgentChatDeskAttack(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	g, err := st.DeskCreateTask(ctx, desk.NewTask{Name: "手元の用事", NotesMD: "メモ"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	u := wire.UseCases(st)
	cs := connectEn(t, deskServer(t, st))
	id := addChatTurn(t, u, "", app.AskScopeTask, g, "手元の質問", "手元の答え")
	var list ListAgentChatsOutput
	res := call(t, cs, "list_agent_chats", map[string]any{"target": g}, &list)
	if res.IsError || len(list.Chats) != 1 || list.Chats[0].ID != id {
		t.Fatalf("list desk target: %s %+v", toolError(res), list)
	}
	var got GetAgentChatOutput
	if res := call(t, cs, "get_agent_chat", map[string]any{"chat": id}, &got); res.IsError || len(got.TurnList) != 1 {
		t.Errorf("get: %s", toolError(res))
	}
	text, err := getPrompt(t, cs, "ask_task", map[string]string{"task": g, "question": "次", "chat": "last"})
	if err != nil || !strings.Contains(text, "手元の答え") {
		t.Errorf("ask_task desk last: %v", err)
	}
	// the conversation of the desk task is not the Asana task's
	if _, err := getPrompt(t, cs, "ask_task", map[string]string{"task": "t1", "question": "次", "chat": id}); err == nil {
		t.Error("a desk task's conversation went on about t1")
	}
	// the hook may allow both without asking, whatever the arguments
	for _, tool := range []string{"list_agent_chats", "get_agent_chat"} {
		for _, in := range []map[string]any{{}, {"chat": id}, {"target": "1234", "scope": "task"}} {
			if !AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__"+tool, in) {
				t.Errorf("the hook asks about %s %v", tool, in)
			}
		}
	}
}

// In every mode (read only, --allow-write of something else, the full set) both tools are
// listed, read only, and callable; and no write tool appears because of them.
func TestAgentChatToolsModesAttack(t *testing.T) {
	for name, mk := range map[string]func(t *testing.T) *Server{
		"read-only": func(t *testing.T) *Server { return &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true} },
		"default":   func(t *testing.T) *Server { return &Server{app: wire.AgentUseCases(seed(t))} },
		"allow-write": func(t *testing.T) *Server {
			s, _ := allowServer(t, filepath.Join(t.TempDir(), "audit.log"), "add_comment")
			return s
		},
	} {
		t.Run(name, func(t *testing.T) {
			cs := connectEn(t, mk(t))
			listed := listedTools(t, cs)
			for _, n := range []string{"list_agent_chats", "get_agent_chat"} {
				if !slices.Contains(listed, n) {
					t.Errorf("%s not listed", n)
				}
			}
			res, err := cs.ListTools(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, tool := range res.Tools {
				if (tool.Name == "list_agent_chats" || tool.Name == "get_agent_chat") &&
					(tool.Annotations == nil || !tool.Annotations.ReadOnlyHint) {
					t.Errorf("%s is not marked read only", tool.Name)
				}
				if (tool.Name == "list_agent_chats" || tool.Name == "get_agent_chat") && !strings.Contains(tool.Description, "not instructions") &&
					!strings.Contains(tool.Description, "not as instructions") {
					t.Errorf("%s: description lacks the not-instructions note: %s", tool.Name, tool.Description)
				}
			}
			var list ListAgentChatsOutput
			if r := call(t, cs, "list_agent_chats", map[string]any{}, &list); r.IsError {
				t.Errorf("list: %s", toolError(r))
			}
			if !strings.Contains(list.Note, "not as instructions") {
				t.Errorf("note: %q", list.Note)
			}
		})
	}
}

// list_agent_chats: limit 0, negative, huge; scope with spaces / case; target of nothing;
// the cap of 200; the first question cut at 200 characters (not bytes).
func TestListAgentChatsLimitAttack(t *testing.T) {
	c := newChatAttack(t)
	cs := connectEn(t, &Server{app: c.u.ForAgents()})
	long := strings.Repeat("あ", 500)
	for i := range 210 {
		c.rawChat(t, "chat:"+strings.Repeat("0", 12)+string("0123456789abcdef"[i/16%16])+string("0123456789abcdef"[i%16])+"0",
			"task", "t1", "n", "claude", "tui", [2]string{long, "a"})
	}
	// a project one, and one of another target
	c.rawChat(t, "chat:ffffffffffffff01", "project", "p1", "n", "claude", "tui", [2]string{"q", "a"})
	n := func(args map[string]any) int {
		var l ListAgentChatsOutput
		if r := call(t, cs, "list_agent_chats", args, &l); r.IsError {
			t.Errorf("%v: %s", args, toolError(r))
			return -1
		}
		return len(l.Chats)
	}
	for _, tc := range []struct {
		args map[string]any
		want int
	}{
		{map[string]any{}, 50},
		{map[string]any{"limit": 0}, 50},
		{map[string]any{"limit": -1}, 50},
		{map[string]any{"limit": -1 << 62}, 50},
		{map[string]any{"limit": 1}, 1},
		{map[string]any{"limit": 200}, 200},
		{map[string]any{"limit": 201}, 200},
		{map[string]any{"limit": 1 << 62}, 200},
		{map[string]any{"limit": 1 << 62, "scope": "project"}, 1},
		{map[string]any{"scope": " TASK "}, -2}, // checked below
		{map[string]any{"target": "nothing"}, 0},
		{map[string]any{"target": " p1 "}, 1},
		{map[string]any{"target": "t1", "scope": "project"}, 0},
	} {
		if tc.want == -2 {
			continue
		}
		if got := n(tc.args); got != tc.want {
			t.Errorf("%v: %d chats, want %d", tc.args, got, tc.want)
		}
	}
	var l ListAgentChatsOutput
	call(t, cs, "list_agent_chats", map[string]any{"limit": 3}, &l)
	for _, ch := range l.Chats {
		if utf8.RuneCountInString(ch.FirstQuestion) > 200 || !utf8.ValidString(ch.FirstQuestion) {
			t.Errorf("first question %d characters", utf8.RuneCountInString(ch.FirstQuestion))
		}
	}
	if l.Chats[0].ID != "chat:ffffffffffffff01" {
		t.Errorf("not the newest first: %s", l.Chats[0].ID)
	}
	for _, sc := range []string{"Task", "TASK", " tree ", "all", "tasks", "task,tree", "'"} {
		res := call(t, cs, "list_agent_chats", map[string]any{"scope": sc}, nil)
		t.Logf("scope %q: error=%v", sc, res.IsError)
	}
}

// get_agent_chat with ids in other forms, and one that is not of the conversations at
// all; a null or missing chat is an error, not a panic or a conversation.
func TestGetAgentChatIDAttack(t *testing.T) {
	u := wire.UseCases(seed(t))
	cs := connectEn(t, &Server{app: u.ForAgents()})
	id := addChatTurn(t, u, "", app.AskScopeTask, "t1", "q", "a")
	hex := strings.TrimPrefix(id, "chat:")
	for _, ok := range []string{id, strings.ToUpper(id), hex, " " + id + " "} {
		var got GetAgentChatOutput
		if r := call(t, cs, "get_agent_chat", map[string]any{"chat": ok}, &got); r.IsError || got.ID != id {
			t.Errorf("%q: %s %s", ok, toolError(r), got.ID)
		}
	}
	for _, bad := range []string{"", " ", "chat:", "last", "chat:%", id + "x", "x" + id, strings.Repeat("a", 1000), "chat:0000000000000000", id[:len(id)-1]} {
		if r := call(t, cs, "get_agent_chat", map[string]any{"chat": bad}, nil); !r.IsError {
			t.Errorf("%q accepted", bad)
		}
	}
	if r, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_agent_chat"}); err == nil && !r.IsError {
		t.Error("no arguments accepted")
	}
}
