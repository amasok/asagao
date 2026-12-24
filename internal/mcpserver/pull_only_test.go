package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/ghsync"
	"github.com/amasok/asagao/internal/github"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakegithub"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #272 段 2: `asagao mcp --pull-only` sends nothing to Asana or GitHub.

// pullOnlyRig is a --pull-only server over a cache with Asana's tasks and a GitHub
// Project's items, online to a fake Asana and a fake GitHub that record what they get.
type pullOnlyRig struct {
	s     *Server
	st    *store.Store
	asana *deskAsana
	gh    *fakegithub.Server
}

func newPullOnlyRig(t *testing.T) *pullOnlyRig {
	t.Helper()
	ctx := context.Background()
	st := projectsSeed(t)
	a := newDeskAsana(t)
	f := fakegithub.New(t)
	items := f.ServeItems()
	items.Put("PVT_1", "PVTI_1")
	// a pull request link_pull_request reads (a read: answered)
	f.Answer("PullByNumber", `{"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4000,"resetAt":"2026-12-02T10:00:00Z","cost":1},`+
		`"repository":{"pullRequest":{"id":"PR_5","number":5,"title":"直す","state":"OPEN","updatedAt":"2026-11-13T00:00:00Z",`+
		`"authorAssociation":"OWNER","author":{"login":"me"},"repository":{"nameWithOwner":"amasok/asagao"}}}}`)
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "1001", Name: "数字のプロジェクト", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceTeams(ctx, "w1", []asana.Team{{GID: "team1", Name: "開発"}}); err != nil {
		t.Fatal(err)
	}
	gen, err := st.GitHubGeneration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c, err := github.New("github_pat_TESTTEST123", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	prov := ghsync.New(c, st, ghsync.Config{Generation: gen})
	connectAsana := a.syncer(st)
	remote := app.NewRemote(app.RemoteConfig{LoginHelp: auth.LoginHelp,
		Connect: func(ctx context.Context) (app.AsanaPort, error) {
			y, err := connectAsana(ctx)
			if err != nil {
				return nil, err
			}
			return y, nil
		},
		GitHub: func(context.Context) (app.Provider, error) { return prov, nil }})
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	s := &Server{app: uc.ForAgents(), Remote: remote, PullOnly: true, BackupDir: filepath.Join(t.TempDir(), "backups"),
		Views: config.ViewFile{Path: filepath.Join(t.TempDir(), "views.toml")}}
	return &pullOnlyRig{s: s, st: st, asana: a, gh: f}
}

// writes are the requests that would change Asana or GitHub: not a GET to Asana, a
// mutation to GitHub.
func (r *pullOnlyRig) writes() []string {
	var out []string
	for _, q := range r.asana.requests() {
		if !strings.HasPrefix(q, "GET ") {
			out = append(out, q)
		}
	}
	for _, q := range r.gh.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") || strings.Contains(q.Query, "mutation ") {
			out = append(out, "github "+q.Operation)
		}
	}
	return out
}

// outbox is the outbox as it is (every row, its state and payload), to tell whether a call
// queued or changed something.
func (r *pullOnlyRig) outbox(t *testing.T) string {
	t.Helper()
	ops, err := r.st.ListOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, o := range ops { // (not the task's name: a read from Asana may refresh it)
		fmt.Fprintf(&b, "%d %s %s %v %s\n", o.ID, o.Kind, o.TaskGID, o.Payload, o.State)
	}
	return b.String()
}

// how a write tool of a --pull-only server ends (design.md 3.2)
const (
	queues  = iota // succeeds, changing the outbox (nothing sent)
	local          // succeeds on this computer only (nothing to send)
	refused        // refused as the server sends nothing (readmodel.ErrPullOnly)
)

// Every write tool a --pull-only server lists, called with arguments it takes: each queues
// in the outbox, writes on this computer only, or is refused as the server sends nothing,
// and neither the fake Asana nor the fake GitHub gets a single write. A call failing for
// any other reason (a wrong argument) fails the test, and a write tool listed but not
// called here too: a tool added later is checked once it is added here.
func TestPullOnlyEveryWriteToolSendsNothing(t *testing.T) {
	r := newPullOnlyRig(t)
	ctx := context.Background()
	dir := t.TempDir()
	file := filepath.Join(dir, "memo.txt")
	if err := os.WriteFile(file, []byte("memo"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.s.Upload = NewUploadPolicy(dir, t.TempDir(), nil, nil)
	r.s.CacheDir = t.TempDir()
	if err := r.st.ReplaceWorkspaceCustomFields(ctx, "w1", []asana.CustomField{{GID: "cf1", Name: "メモ", ResourceSubtype: "text"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.UpsertAttachment(ctx, "t2", asana.Attachment{GID: "a1", Name: "x.txt", ResourceSubtype: "asana"}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ReplaceNotifications(ctx, "w1", []asana.Notification{{GID: "5550001", CreatedAt: testNow.Add(-time.Minute),
		WorkObjects: []asana.WorkRef{{GID: "t1", ResourceType: "task", Name: "x"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetInboxState(ctx, store.InboxState{Status: store.InboxOK}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.UpsertTasks(ctx, []asana.Task{{GID: "1002", Name: "住民票を移す", Workspace: &asana.Ref{GID: "w1"},
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}}}); err != nil {
		t.Fatal(err)
	}
	chat := addChatTurn(t, wire.UseCases(r.st), "", app.AskScopeTask, "1002", "どうする？", applyAnswer)
	// A store with a record refuses, in a test, a write that names no writer, as every store
	// does in asagao itself (approval.ErrNoWriter, Issue #385): every tool that writes, called
	// below, says who calls.
	r.st.SetAudit(audit.New("mcp", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: filepath.Join(dir, "audit.log")}, nil
	}))
	cs := connectAsEn(t, r.s, "claude-code")

	called := map[string]bool{}
	do := func(want int, tool string, args map[string]any, out any) {
		t.Helper()
		called[tool] = true
		before := r.outbox(t)
		res := call(t, cs, tool, args, out)
		switch {
		case want == refused:
			if msg := toolError(res); !res.IsError || !strings.Contains(msg, "sends nothing") {
				t.Errorf("%s %v: want refused as the server sends nothing, got %q (error %v)", tool, args, msg, res.IsError)
			}
		case res.IsError:
			t.Errorf("%s %v: %s", tool, args, toolError(res))
		case want == queues && r.outbox(t) == before:
			t.Errorf("%s %v: the outbox did not change", tool, args)
		case want == local && r.outbox(t) != before:
			t.Errorf("%s %v: the outbox changed\n%s\n%s", tool, args, before, r.outbox(t))
		}
		if w := r.writes(); len(w) != 0 {
			t.Fatalf("%s %v reached Asana or GitHub: %v", tool, args, w)
		}
	}
	confirmOf := func(tool string, args map[string]any) string {
		t.Helper()
		var dry struct {
			Confirm string `json:"confirm"`
		}
		args["dry_run"] = true
		mustCall(t, cs, tool, args, &dry)
		delete(args, "dry_run")
		if dry.Confirm == "" {
			t.Fatalf("%s: no confirm", tool)
		}
		return dry.Confirm
	}

	// Asana's tasks and comments
	var w WriteOutput
	do(queues, "create_task", map[string]any{"name": "新しい", "project": "p1"}, &w)
	if w.Sent || !strings.Contains(w.Note, "this server does not send") {
		t.Errorf("create_task: %+v", w)
	}
	do(queues, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}, nil)
	do(queues, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, nil)
	do(queues, "move_task", map[string]any{"gid": "t1", "section": "s2"}, nil)
	do(queues, "set_parent", map[string]any{"gid": "t2", "parent": "t1"}, nil)
	var wb WriteBatchOutput // Issue #294: queues only, like the writes it makes
	do(queues, "write_batch", map[string]any{"writes": []any{
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t1", "due_on": "2026-12-25"}},
		map[string]any{"op": "update_task", "args": map[string]any{"gid": "t2", "name": "まとめて"}}}}, &wb)
	if wb.Sent || len(wb.Writes) != 2 || !strings.Contains(wb.Note, "this server does not send") {
		t.Errorf("write_batch: %+v", wb)
	}
	do(queues, "duplicate_task", map[string]any{"gid": "t1"}, nil)
	do(queues, "delete_task", map[string]any{"gid": "t3"}, nil)
	do(queues, "add_comment", map[string]any{"gid": "t1", "text": "確認しました"}, nil)
	comment := ""
	if d, err := r.st.GetTask(ctx, "t1"); err == nil {
		for _, s := range d.Stories {
			if s.Type == "comment" && s.Text == "確認しました" {
				comment = s.GID
			}
		}
	}
	do(queues, "update_comment", map[string]any{"gid": comment, "text": "直した"}, nil)
	do(queues, "delete_comment", map[string]any{"gid": comment}, nil)
	do(queues, "upload_attachment", map[string]any{"task_gid": "t1", "path": file}, nil)
	do(queues, "delete_attachment", map[string]any{"gid": "a1"}, nil)
	var te WriteOutput
	do(queues, "add_time_entry", map[string]any{"task": "t1", "duration": "1h"}, &te)
	do(queues, "update_time_entry", map[string]any{"gid": te.TimeEntryGID, "duration": "2h"}, nil)
	do(queues, "delete_time_entry", map[string]any{"gid": te.TimeEntryGID}, nil)
	do(queues, "mark_notifications", map[string]any{"gids": []string{"5550001"}}, nil)

	// sections, tags, projects
	var sec WriteOutput
	do(queues, "create_section", map[string]any{"project": "p1", "name": "保留"}, &sec)
	do(queues, "rename_section", map[string]any{"project": "p1", "section": "家具", "name": "大型家具"}, nil)
	do(queues, "move_section", map[string]any{"project": "p1", "section": "s2", "before": "s1"}, nil)
	do(queues, "delete_section", map[string]any{"project": "p1", "section": "保留"}, nil)
	do(queues, "update_tag", map[string]any{"tag": "日用品", "color": "red"}, nil)
	do(queues, "delete_tag", map[string]any{"tag": "日用品"}, nil)
	do(queues, "create_status_update", map[string]any{"project": "p1", "status": "on_track", "text": "順調"}, nil)
	do(queues, "update_project", map[string]any{"project": "p1", "notes": "説明"}, nil)
	do(refused, "update_project", map[string]any{"project": "p1", "archived": true}, nil)
	do(refused, "update_project", map[string]any{"project": "p1", "add_members": []string{"me"}}, nil)
	do(refused, "create_project", map[string]any{"name": "新しい", "team": "team1"}, nil)
	do(queues, "update_project_brief", map[string]any{"project": "p1", "markdown": "概要"}, nil)
	do(queues, "update_project_custom_fields", map[string]any{"project": "p1", "add": []string{"メモ"}}, nil)

	// the local-only data, and what sends it (queued only)
	var lp ProjectWriteOutput
	do(local, "create_project", map[string]any{"name": "手元", "local_only": true}, &lp)
	do(refused, "send_to_asana", map[string]any{"gid": lp.ProjectGID, "team": "team1"}, nil)
	do(local, "delete_local_project", map[string]any{"project": lp.ProjectGID}, nil)
	var desk WriteOutput
	do(local, "create_task", map[string]any{"name": "送る", "local_only": true}, &desk)
	do(local, "copy_to_local", map[string]any{"gid": "t2"}, nil)
	args := map[string]any{"gid": desk.TaskGID, "project": "p1"}
	var sent SendToAsanaOutput
	do(queues, "send_to_asana", args, &sent)
	if sent.Sent || !strings.Contains(sent.Note, "this server does not send") {
		t.Errorf("send_to_asana: %+v", sent)
	}
	var gh WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "GitHub へ", "local_only": true}, &gh)
	args = map[string]any{"gid": gh.TaskGID, "project": "amasok/1"}
	args["confirm"] = confirmOf("send_to_github", maps.Clone(args))
	var ghSent SendToGitHubOutput
	do(queues, "send_to_github", args, &ghSent)
	if ghSent.Sent || !strings.Contains(ghSent.Note, "this server does not send") {
		t.Errorf("send_to_github: %+v", ghSent)
	}
	var lc WriteOutput
	do(local, "add_local_comment", map[string]any{"gid": "t1", "text": "送ってよい"}, &lc)
	args = map[string]any{"gid": lc.CommentGID}
	args["confirm"] = confirmOf("send_comment_to_asana", maps.Clone(args))
	do(queues, "send_comment_to_asana", args, nil)
	do(local, "apply_agent_chat_proposals", map[string]any{"chat": chat, "turn": 1, "pick": []int{1, 2}}, nil)
	req := askServer(t, r.s, r.st, cs, app.NewAgentRequest{Task: "t1", Scope: app.AskScopeTask, Question: "q"})
	do(local, "take_agent_request", map[string]any{"id": req}, nil)
	do(local, "answer_agent_request", map[string]any{"id": req, "answer": "a"}, nil)
	r.s.StopWatching()
	do(local, "link_pull_request", map[string]any{"task": "t1", "pull_request": "amasok/asagao#5"}, nil)
	do(local, "unlink_pull_request", map[string]any{"task": "t1", "pull_request": "amasok/asagao#5"}, nil)
	do(local, "save_view", map[string]any{"project": "1001", "name": "v", "status": "all"}, nil)
	do(local, "rename_view", map[string]any{"project": "1001", "name": "v", "new_name": "w"}, nil)
	do(local, "delete_view", map[string]any{"project": "1001", "name": "w"}, nil)

	// resolve_outbox puts a failed change back in the queue: not sent either
	ops, err := r.st.ListOps(ctx)
	if err != nil || len(ops) == 0 {
		t.Fatalf("ops %v %v", ops, err)
	}
	if err := r.st.MarkOpFailed(ctx, ops[0].ID, errors.New("refused")); err != nil {
		t.Fatal(err)
	}
	do(queues, "resolve_outbox", map[string]any{"id": ops[0].ID, "action": "retry"}, nil)

	for _, n := range listedTools(t, cs) {
		if writeTools[n] && !called[n] {
			t.Errorf("%s is listed but not called here: add it", n)
		}
	}
}

// The tools that write Asana at once are not listed on a --pull-only server; called by
// name they are refused having written nothing, recorded as refused with pull_only (not
// not_allowed). send_to_asana of a local-only project is refused the same way.
func TestPullOnlyHidesDirectWrites(t *testing.T) {
	r := newPullOnlyRig(t)
	path := filepath.Join(t.TempDir(), "audit.log")
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	r.st.SetAudit(log)
	r.s.Audit = log
	cs := connectAsEn(t, r.s, "claude-code")
	listed := listedTools(t, cs)
	for n := range pullOnlyHidden {
		if slices.Contains(listed, n) {
			t.Errorf("%s is listed", n)
		}
		if !writeTools[n] {
			t.Errorf("%s of pullOnlyHidden is not a write tool", n)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"duplicate_project", map[string]any{"project": "p1", "name": "複製"}},
		{"create_task_from_template", map[string]any{"project": "p1", "template": "1", "name": "x"}},
		{"create_project_from_template", map[string]any{"template": "1", "name": "x", "team": "team1"}},
	} {
		_ = os.Remove(path)
		msg := wantError(t, cs, c.tool, c.args, c.tool+" cannot be used on this server (--pull-only)", "Nothing was written")
		if strings.Contains(msg, "not allowed") {
			t.Errorf("%s: %q", c.tool, msg)
		}
		ls := auditLines(t, path)
		if len(ls) != 1 {
			t.Fatalf("%s: lines %v", c.tool, ls)
		}
		if rs, _ := ls[0]["reason"].(map[string]any); ls[0]["event"] != "refused" || ls[0]["tool"] != c.tool || rs["code"] != "pull_only" {
			t.Errorf("%s: line %v", c.tool, ls[0])
		}
	}

	_ = os.Remove(path)
	var lp ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "手元", "local_only": true}, &lp)
	wantError(t, cs, "send_to_asana", map[string]any{"gid": lp.ProjectGID, "team": "team1"}, "sends nothing")
	if ls := auditLines(t, path); len(ls) != 1 || ls[0]["event"] != "refused" || ls[0]["reason"].(map[string]any)["code"] != "pull_only" {
		t.Errorf("send_to_asana of a project: lines %v", ls)
	}
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("reached Asana or GitHub: %v", w)
	}
	if ops, _ := r.st.ListOps(context.Background()); len(ops) != 0 {
		t.Fatalf("outbox %+v", ops)
	}
}

// A server without --pull-only lists them (the list is not hidden by mistake elsewhere).
func TestPullOnlyHiddenListedWithout(t *testing.T) {
	r := newPullOnlyRig(t)
	r.s.PullOnly = false
	listed := listedTools(t, connectEn(t, r.s))
	for n := range pullOnlyHidden {
		if !slices.Contains(listed, n) {
			t.Errorf("%s is not listed without --pull-only", n)
		}
	}
}

// sync on a --pull-only server only pulls, without pull_only too: Asana's and GitHub's
// queued changes stay (the fake GitHub gets no mutation), the note says how many.
func TestPullOnlySyncSendsNothing(t *testing.T) {
	r := newPullOnlyRig(t)
	cs := connectEn(t, r.s)
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "due_on": "2026-12-24"}, nil)
	mustCall(t, cs, "update_task", map[string]any{"gid": "gh:PVTI_1", "custom_fields": map[string]any{"Status": "Done"}}, nil)
	var out SyncOutput
	mustCall(t, cs, "sync", map[string]any{}, &out)
	if w := r.writes(); len(w) != 0 {
		t.Fatalf("sync reached Asana or GitHub: %v", w)
	}
	if !strings.Contains(out.Note, "pull only: 2 queued change(s) were not sent") {
		t.Errorf("note %q (result %+v)", out.Note, out.Result)
	}
	if ops, _ := r.st.ListOps(context.Background()); len(ops) != 2 {
		t.Fatalf("outbox %+v", ops)
	}
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		// the descriptions that say a write is sent at once say it is not here
		if _, remote := remoteWriteTools[tl.Name]; remote && !strings.HasSuffix(tl.Description, pullOnlyToolNote.In(i18n.En)) {
			t.Errorf("%s: %q", tl.Name, tl.Description)
		}
		if tl.Name == "sync" && (!strings.Contains(tl.Description, "This server does not send") || strings.Contains(tl.Description, "Send queued")) {
			t.Errorf("sync: %q", tl.Description)
		}
	}
}

// With --allow-write add_local_comment, the comment is written and sync still only pulls.
func TestPullOnlyWithAllowWrite(t *testing.T) {
	r := newPullOnlyRig(t)
	a, err := ParseAllowWrite([]string{"add_local_comment"})
	if err != nil {
		t.Fatal(err)
	}
	r.s.AllowWrite = a
	cs := connectAsEn(t, r.s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "add_local_comment", map[string]any{"gid": "t1", "text": "メモ"}, &w)
	if w.CommentGID == "" {
		t.Fatalf("add_local_comment %+v", w)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "name": "x"}, "not allowed")
	wantError(t, cs, "duplicate_project", map[string]any{"project": "p1", "name": "x"}, "--pull-only")
	if err := r.st.UpdateTaskLocal(context.Background(), "t1", map[string]any{"completed": true}, testNow); err != nil {
		t.Fatal(err)
	}
	var out SyncOutput
	mustCall(t, cs, "sync", map[string]any{}, &out)
	if w := r.writes(); len(w) != 0 || out.Result.Push.Remaining != 1 {
		t.Fatalf("sync: writes %v, push %+v", w, out.Result.Push)
	}
}

// --allow-write naming a tool --pull-only hides is an error when the server starts.
func TestCheckPullOnlyAllow(t *testing.T) {
	for _, v := range []string{"duplicate_project", " create_task_from_template ", "create_project_from_template"} {
		err := CheckPullOnlyAllow([]string{"add_comment", v})
		if err == nil || !strings.Contains(i18n.Message(i18n.En, err), "cannot be used with --pull-only") {
			t.Errorf("%q: %v", v, err)
		}
	}
	if err := CheckPullOnlyAllow([]string{"add_comment", "update_task:completed", "send_to_asana"}); err != nil {
		t.Errorf("allowed: %v", err)
	}
	// --allow-write sync points to --pull-only first (the user reads it when starting)
	_, err := ParseAllowWrite([]string{"sync"})
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		msg := i18n.Message(l, err)
		if p, a := strings.Index(msg, "--pull-only"), strings.Index(msg, "pull_only"); p < 0 || a < 0 || p > a {
			t.Errorf("%v: %q", l, msg)
		}
	}
}

// The instructions of a --pull-only server say it never sends, in place of the parts
// that say writes are sent; the others' are as before.
func TestPullOnlyInstructions(t *testing.T) {
	for _, part := range []string{writesSent, localGIDSent} {
		if strings.Count(instructions, part) != 1 {
			t.Fatalf("the instructions lack %q", part)
		}
	}
	r := newPullOnlyRig(t)
	ins := connect(t, r.s).InitializeResult().Instructions
	if ins != pullOnlyInstructions(instructions) {
		t.Fatalf("instructions %q", ins)
	}
	for _, want := range []string{"this server never sends them", "when the user syncs", "`sync` only pulls"} {
		if !strings.Contains(ins, want) {
			t.Errorf("lacks %q", want)
		}
	}
	for _, not := range []string{"sent to Asana right away", "on the next sync."} {
		if strings.Contains(ins, not) {
			t.Errorf("still says %q", not)
		}
	}
	r.s.PullOnly, r.s.ReadOnly = false, false
	if ins := connect(t, r.s).InitializeResult().Instructions; ins != instructions {
		t.Errorf("without --pull-only: %q", ins)
	}
}
