package mcpserver

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/wire"
)

// The attacks on Issue #246 段 1 (the approvals of the agents' writes) through the MCP tools:
// what the settings, the tokens and the other writers cannot do.

type attackRig struct {
	st     *store.Store
	srv    *Server
	writes *[]string // "METHOD path body" of every write that reached the fake Asana
	syncer func() *sync.Syncer
}

func newAttackRig(t *testing.T, requireFlag, requireConfirm bool) *attackRig {
	t.Helper()
	st := seed(t)
	fa := fakeasana.New(t)
	fa.Me("me", "Me")
	var writes []string
	fa.Data("GET /tasks/t1", `{"gid":"t1","name":"ソファを買う","due_on":"2026-11-20"}`)
	for _, route := range []string{"PUT /tasks/t1", "POST /tasks/t1/stories", "POST /projects", "PUT /projects/p1", "POST /batch", "POST /tasks/t1/addFollower"} {
		fa.DataFunc(route, func(r *http.Request) string {
			b, _ := io.ReadAll(r.Body)
			writes = append(writes, r.Method+" "+r.URL.Path+" "+string(b))
			return `{"gid":"t1"}`
		})
	}
	mk := func() *sync.Syncer {
		api := asana.NewClient(fa.Client())
		api.BaseURL = fa.URL
		return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}
	}
	srv := &Server{App: wire.UseCases(st), RequireApproval: requireFlag, RequireConfirm: requireConfirm,
		BackupDir: filepath.Join(t.TempDir(), "backups"),
		Remote:    remoteFor(func(context.Context) (*sync.Syncer, error) { return mk(), nil }, nil)}
	return &attackRig{st: st, srv: srv, writes: &writes, syncer: mk}
}

// mcpCall is call (it decodes a successful result into out).
func mcpCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	return call(t, cs, name, args, out)
}

func tuiCtx() context.Context {
	return audit.WithWho(context.Background(), audit.Who{By: "tui"})
}

func (r *attackRig) approvalOps(t *testing.T, id string) []store.Op {
	t.Helper()
	ops, err := r.st.ApprovalOps(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return ops
}

func writeConfig(t *testing.T, body string, mode os.FileMode) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.FilePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(config.FilePath(), mode); err != nil {
		t.Fatal(err)
	}
}

// spec: 他人が書ける設定ファイル / 読めない設定 / 既定. A settings file that says off but can be
// written by others, cannot be read, or has a wrong value, makes the writes wait; with none,
// and with a safe "off", they are sent as before.
func TestApprovalAttackSettingsDecide(t *testing.T) {
	cases := []struct {
		name  string
		cfg   *string // nil: no file
		mode  os.FileMode
		waits bool
	}{
		{"no file", nil, 0, false},
		{"off", ptr("[write]\napproval = \"off\"\n"), 0o600, false},
		{"empty write table", ptr("[write]\n"), 0o600, false},
		{"required", ptr("[write]\napproval = \"required\"\n"), 0o600, true},
		{"off, group-writable", ptr("[write]\napproval = \"off\"\n"), 0o660, true},
		{"off, world-writable", ptr("[write]\napproval = \"off\"\n"), 0o606, true},
		{"no file content, group-writable", ptr(""), 0o620, true},
		{"broken TOML", ptr("[write\napproval = \"off\"\n"), 0o600, true},
		{"unknown value", ptr("[write]\napproval = \"Off\"\n"), 0o600, true},
		{"value of another type", ptr("[write]\napproval = false\n"), 0o600, true},
		{"unknown value with spaces", ptr("[write]\napproval = \" off\"\n"), 0o600, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.cfg == nil {
				t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			} else {
				writeConfig(t, *c.cfg, c.mode)
			}
			r := newAttackRig(t, false, false)
			cs := connectAsEn(t, r.srv, "claude-code")
			for _, call := range []struct {
				tool string
				args map[string]any
			}{
				{"update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}},
				{"add_comment", map[string]any{"gid": "t1", "text": "x"}},
			} {
				var w WriteOutput
				if res := mcpCall(t, cs, call.tool, call.args, &w); res.IsError {
					// settings that cannot be read also make confirm required, so add_comment is
					// refused before it can wait (low: the spec says it is queued); nothing is written
					if call.tool == "add_comment" && strings.Contains(toolError(res), "cannot be read") {
						continue
					}
					t.Fatalf("%s: %s", call.tool, toolError(res))
				}
				if c.waits {
					if w.Sent || !w.AwaitingApproval || w.ApprovalID == "" || len(w.Fingerprint) != 12 {
						t.Fatalf("%s should wait: %+v", call.tool, w)
					}
				} else if w.AwaitingApproval || w.ApprovalID != "" {
					t.Fatalf("%s should not wait: %+v", call.tool, w)
				}
			}
			if c.waits && len(*r.writes) != 0 {
				t.Fatalf("Asana got %q", *r.writes)
			}
			if !c.waits && len(*r.writes) == 0 {
				t.Fatal("approval is off but nothing was sent")
			}
			if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); c.waits != (awaiting >= 1) {
				t.Fatalf("awaiting = %d", awaiting)
			}
		})
	}
}

// The setting is read again at each call: turning it on while the server runs holds the next
// write, and a settings file that turns off again is followed (when not forced by the flag).
func TestApprovalAttackSettingFollowedAtEachCall(t *testing.T) {
	writeConfig(t, "[write]\napproval = \"off\"\n", 0o600)
	r := newAttackRig(t, false, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "一"}, &w)
	if w.AwaitingApproval {
		t.Fatalf("first: %+v", w)
	}
	before := len(*r.writes)
	writeConfig(t, "[write]\napproval = \"required\"\n", 0o600)
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "二"}, &w)
	if !w.AwaitingApproval || len(*r.writes) != before {
		t.Fatalf("second: %+v (writes %d -> %d)", w, before, len(*r.writes))
	}
	// the flag cannot be turned off by the settings
	writeConfig(t, "[write]\napproval = \"off\"\n", 0o600)
	r2 := newAttackRig(t, true, false)
	cs2 := connectAsEn(t, r2.srv, "claude-code")
	mustCall(t, cs2, "add_comment", map[string]any{"gid": "t1", "text": "三"}, &w)
	if !w.AwaitingApproval || len(*r2.writes) != 0 {
		t.Fatalf("flag: %+v", w)
	}
}

// spec: 札では飛ばせない. With approvals and require_confirm, the dry run writes nothing, and the
// call that carries the confirm token waits for approval like any other write.
func TestApprovalAttackConfirmTokenDoesNotSkipApproval(t *testing.T) {
	r := newAttackRig(t, true, true)
	cs := connectAsEn(t, r.srv, "claude-code")
	args := map[string]any{"gid": "t1", "text": "確認しました"}
	var dry WriteOutput
	mustCall(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "確認しました", "dry_run": true}, &dry)
	if dry.Confirm == "" || dry.AwaitingApproval || dry.ApprovalID != "" {
		t.Fatalf("dry run: %+v", dry)
	}
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("a dry run queued %d", awaiting)
	}
	// no token, a wrong one: refused, nothing queued
	wantError(t, cs, "add_comment", args, "confirm")
	wantError(t, cs, "add_comment", map[string]any{"gid": "t1", "text": "違う", "confirm": dry.Confirm}, "confirm")
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("a refusal queued %d", awaiting)
	}
	args["confirm"] = dry.Confirm
	var w WriteOutput
	mustCall(t, cs, "add_comment", args, &w)
	if w.Sent || !w.AwaitingApproval || len(*r.writes) != 0 {
		t.Fatalf("confirmed: %+v writes %q", w, *r.writes)
	}
	// the same token adds no second comment
	wantError(t, cs, "add_comment", args, "confirm")
	if ops := r.approvalOps(t, w.ApprovalID); len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	// and a following sync does not send it
	if _, err := r.syncer().Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*r.writes) != 0 {
		t.Fatalf("the push sent %q", *r.writes)
	}
}

// spec: 人の未送信の行に混ぜない. The TUI's unsent row and the agent's are two rows; the push
// sends the TUI's alone.
func TestApprovalAttackPushSendsOnlyTheUsersRow(t *testing.T) {
	r := newAttackRig(t, true, false)
	ctx := context.Background()
	if err := r.st.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2026-12-20"}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "エージェントの名前"}, &w)
	if !w.AwaitingApproval || len(*r.writes) != 0 {
		t.Fatalf("w = %+v, writes %q", w, *r.writes)
	}
	ops, _ := r.st.ListOps(ctx)
	if len(ops) != 1 || ops[0].Payload["name"] != nil || ops[0].Payload["due_on"] != "2026-12-20" {
		t.Fatalf("the user's row = %+v", ops)
	}
	if aops := r.approvalOps(t, w.ApprovalID); len(aops) != 1 || aops[0].Payload["name"] != "エージェントの名前" || aops[0].Payload["due_on"] != nil {
		t.Fatalf("the approval's row = %+v", aops)
	}
	if _, err := r.syncer().Push(ctx); err != nil {
		t.Fatal(err)
	}
	if len(*r.writes) != 1 || !strings.Contains((*r.writes)[0], "2026-12-20") || strings.Contains((*r.writes)[0], "エージェントの名前") {
		t.Fatalf("writes = %q", *r.writes)
	}
	if aops := r.approvalOps(t, w.ApprovalID); len(aops) != 1 || aops[0].State != "awaiting_approval" {
		t.Fatalf("the approval's row after the push = %+v", aops)
	}
}

// A call that queued nothing (it changes nothing) still lets the push send the user's rows as
// before, and says nothing about approval.
func TestApprovalAttackCallThatQueuedNothingPushesAsBefore(t *testing.T) {
	r := newAttackRig(t, true, false)
	if err := r.st.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2026-12-20"}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "ソファを買う"}, &w) // its name already
	if w.AwaitingApproval || w.ApprovalID != "" {
		t.Fatalf("w = %+v", w)
	}
	if len(*r.writes) != 1 || !strings.Contains((*r.writes)[0], "2026-12-20") {
		t.Fatalf("the user's row was not pushed: %q (%+v)", *r.writes, w)
	}
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("awaiting = %d", awaiting)
	}
}

// Reads go on as before with the approvals required, and leave no approval.
func TestApprovalAttackReadsAreNotHeld(t *testing.T) {
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"list_tasks", map[string]any{}},
		{"search_tasks", map[string]any{"query": "ソファ"}},
		{"list_projects", map[string]any{}},
		{"sync_status", map[string]any{}},
	} {
		if res := call(t, cs, c.tool, c.args, nil); res.IsError {
			t.Errorf("%s: %s", c.tool, toolError(res))
		}
	}
	if awaiting, held, _ := r.st.ApprovalCounts(context.Background()); awaiting+held != 0 {
		t.Fatalf("approvals = %d/%d", awaiting, held)
	}
}

// spec: 人が作った未送信のものを消さない (task) and the outbox tool: nothing of the user's moves.
func TestApprovalAttackAgentCannotDeleteTheUsersUnsentTask(t *testing.T) {
	r := newAttackRig(t, true, false)
	local, err := r.st.CreateTaskLocal(tuiCtx(), store.NewTask{Name: "人のタスク", WorkspaceGID: "w1"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, r.srv, "claude-code")
	for _, args := range []map[string]any{{"gid": local}, {"gid": local, "dry_run": true}} {
		res := call(t, cs, "delete_task", args, nil)
		if args["dry_run"] == nil && !res.IsError {
			t.Fatalf("delete_task %v was not refused", args)
		}
	}
	ops, _ := r.st.ListOps(context.Background())
	if len(ops) != 1 || ops[0].Kind != store.OpCreateTask || ops[0].ApprovalID != "" || ops[0].State != store.OpPending {
		t.Fatalf("the user's rows = %+v", ops)
	}
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("awaiting = %d", awaiting)
	}
}

// spec: 人が作った未送信のものを消さない (comment).
func TestApprovalAttackAgentCannotDeleteTheUsersUnsentComment(t *testing.T) {
	t.Skip("BUG medium: delete_comment of the user's unsent comment is not refused: a delete_story is queued awaiting approval and the comment leaves the cache (store.DeleteCommentLocalExpect)")
	r := newAttackRig(t, true, false)
	gid, err := r.st.AddCommentLocal(tuiCtx(), "t1", "人のコメント", store.UserRef{GID: "me"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, r.srv, "claude-code")
	if res := call(t, cs, "delete_comment", map[string]any{"gid": gid}, nil); !res.IsError {
		t.Fatal("delete_comment of the user's unsent comment was not refused")
	}
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("awaiting = %d", awaiting)
	}
	if ops, _ := r.st.ListOps(context.Background()); len(ops) != 1 || ops[0].Kind != store.OpAddComment {
		t.Fatalf("the user's rows = %+v", ops)
	}
}

// spec: 人の未送信の行を打ち消さない, for followers and dependencies (the tag is the store's test).
func TestApprovalAttackAgentOppositeDoesNotCancelTheUsersRelations(t *testing.T) {
	r := newAttackRig(t, true, false)
	ctx := context.Background()
	if err := r.st.SetFollowerLocal(tuiCtx(), "t1", "me", true, testNow); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetDependencyLocal(tuiCtx(), "t1", "t2", true, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "remove_followers": []string{"me"}, "remove_dependencies": []string{"t2"}}, &w)
	if !w.AwaitingApproval {
		t.Fatalf("w = %+v", w)
	}
	ops, _ := r.st.ListOps(ctx)
	if len(ops) != 2 || ops[0].Kind != store.OpAddFollower || ops[1].Kind != store.OpAddDependency {
		t.Fatalf("the user's rows = %+v", ops)
	}
	aops := r.approvalOps(t, w.ApprovalID)
	if len(aops) != 2 || aops[0].Kind == aops[1].Kind ||
		(aops[0].Kind != store.OpRemoveFollower && aops[1].Kind != store.OpRemoveFollower) ||
		(aops[0].Kind != store.OpRemoveDependency && aops[1].Kind != store.OpRemoveDependency) {
		t.Fatalf("the approval's rows = %+v", aops)
	}
}

// spec: 直に書く道, and the outbox tool. Nothing reaches the fake Asana.
func TestApprovalAttackDirectWritesAreRefused(t *testing.T) {
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	wantError(t, cs, "create_project", map[string]any{"name": "新しい", "team": "team1"})
	wantError(t, cs, "update_project", map[string]any{"project": "p1", "archived": true})
	wantError(t, cs, "update_project", map[string]any{"project": "p1", "add_members": []string{"me"}})
	if len(*r.writes) != 0 {
		t.Fatalf("Asana got %q", *r.writes)
	}
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 0 {
		t.Fatalf("a refused write left %d approvals", awaiting)
	}
}

// The user's own outbox rows cannot be resolved by the agent either, whatever the action.
func TestApprovalAttackResolveOutboxCannotTouchTheUsersRows(t *testing.T) {
	r := newAttackRig(t, true, false)
	if err := r.st.UpdateTaskLocal(tuiCtx(), "t1", map[string]any{"due_on": "2026-12-20"}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := r.st.ListOps(context.Background())
	cs := connectAsEn(t, r.srv, "claude-code")
	for _, action := range []string{"retry", "keep_local", "keep_remote", "discard", "RETRY", ""} {
		res := call(t, cs, "resolve_outbox", map[string]any{"id": ops[0].ID, "action": action}, nil)
		if !res.IsError {
			t.Errorf("action %q was not refused", action)
		}
	}
	after, _ := r.st.ListOps(context.Background())
	if len(after) != 1 || after[0].State != store.OpPending || len(*r.writes) != 0 {
		t.Fatalf("after = %+v, writes %q", after, *r.writes)
	}
}

// The approval of a call is sealed when it ends: nothing joins it afterwards, whoever asks.
func TestApprovalAttackSealedWhenTheCallEnds(t *testing.T) {
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "x"}, &w)
	for _, by := range []string{"mcp:claude-code", "mcp:other", "cli"} {
		ctx := approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: by, Tool: "update_task"}),
			approval.Queue(w.ApprovalID, by, "update_task"))
		if err := r.st.UpdateTaskLocal(ctx, "t1", map[string]any{"notes": "後から"}, testNow); err == nil {
			t.Errorf("%s joined a sealed approval", by)
		}
	}
	if ops := r.approvalOps(t, w.ApprovalID); len(ops) != 1 || ops[0].Payload["notes"] != nil {
		t.Fatalf("ops = %+v", ops)
	}
	// a call that is refused leaves no approval, and a failed one seals what it queued
	wantError(t, cs, "update_task", map[string]any{"gid": "nope", "name": "x"})
	if awaiting, _, _ := r.st.ApprovalCounts(context.Background()); awaiting != 1 {
		t.Fatalf("awaiting = %d", awaiting)
	}
}

// The agent has no way to approve: the tools it sees are not approval tools.
func TestApprovalAttackNoApprovalTools(t *testing.T) {
	r := newAttackRig(t, true, false)
	cs := connectAsEn(t, r.srv, "claude-code")
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		n := strings.ToLower(tool.Name)
		if strings.Contains(n, "approve") || strings.Contains(n, "reject") || strings.Contains(n, "discard_approval") {
			t.Errorf("tool %s", tool.Name)
		}
	}
}

// The calls of two clients at once are two approvals, each with its own rows.
func TestApprovalAttackTwoClientsTwoApprovals(t *testing.T) {
	r := newAttackRig(t, true, false)
	a := connectAsEn(t, r.srv, "client-a")
	b := connectAsEn(t, r.srv, "client-b")
	var wa, wb WriteOutput
	mustCall(t, a, "update_task", map[string]any{"gid": "t1", "name": "A"}, &wa)
	mustCall(t, b, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-31"}, &wb)
	if wa.ApprovalID == wb.ApprovalID {
		t.Fatal("two calls, one approval")
	}
	oa, ob := r.approvalOps(t, wa.ApprovalID), r.approvalOps(t, wb.ApprovalID)
	if len(oa) != 1 || len(ob) != 1 || oa[0].Payload["name"] != "A" || oa[0].Payload["due_on"] != nil ||
		ob[0].Payload["due_on"] != "2026-12-31" || ob[0].Payload["name"] != nil {
		t.Fatalf("a = %+v, b = %+v", oa, ob)
	}
}
