package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/wire"
)

// The local-only (desk:) data through the MCP tools (Issue #99, design.md 3 章).

// connectAs is connect for a client that names itself name in initialize (clientInfo).
func connectAs(t *testing.T, s *Server, name string) *mcp.ClientSession {
	t.Helper()
	s.Now = func() time.Time { return testNow }
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	go func() { _ = s.New(ctx).Run(ctx, st) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: name, Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// mustCall is call that fails the test on a tool error. out is zeroed first, so that a
// field the output leaves out is not left from an earlier call.
func mustCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) {
	t.Helper()
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero()
	}
	if res := call(t, cs, name, args, out); res.IsError {
		t.Fatalf("%s %v: %s", name, args, toolError(res))
	}
}

// wantError calls the tool and fails the test unless it is an error containing every part.
func wantError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, parts ...string) string {
	t.Helper()
	res := call(t, cs, name, args, nil)
	msg := toolError(res)
	if !res.IsError {
		t.Fatalf("%s %v: no error", name, args)
	}
	for _, p := range parts {
		if !strings.Contains(msg, p) {
			t.Errorf("%s %v: error %q lacks %q", name, args, msg, p)
		}
	}
	return msg
}

// deskAsana is a made-up Asana that creates tasks and subtasks and records every request
// (method, URL and body), to check that nothing local-only reaches it.
type deskAsana struct {
	srv  *httptest.Server
	mu   stdsync.Mutex
	reqs []string
	next atomic.Int64
}

func newDeskAsana(t *testing.T) *deskAsana {
	t.Helper()
	a := &deskAsana{}
	a.next.Store(5000)
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		a.mu.Lock()
		a.reqs = append(a.reqs, r.Method+" "+r.URL.String()+" "+string(b))
		a.mu.Unlock()
		var body struct {
			Data map[string]any `json:"data"`
		}
		_ = json.Unmarshal(b, &body)
		switch {
		case r.URL.Path == "/users/me":
			fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
		case r.Method == http.MethodPost && (r.URL.Path == "/tasks" || strings.HasSuffix(r.URL.Path, "/subtasks")):
			g := a.next.Add(1)
			fmt.Fprintf(w, `{"data":{"gid":"%d","name":%q}}`, g, body.Data["name"])
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stories"):
			fmt.Fprintf(w, `{"data":{"gid":"%d","type":"comment","text":"x"}}`, a.next.Add(1))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/") && strings.Count(r.URL.Path, "/") == 2:
			fmt.Fprintf(w, `{"data":{"gid":%q,"name":"task"}}`, strings.TrimPrefix(r.URL.Path, "/tasks/"))
		case r.Method == http.MethodGet:
			fmt.Fprint(w, `{"data":[]}`)
		default:
			fmt.Fprint(w, `{"data":{}}`)
		}
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *deskAsana) requests() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.reqs)
}

// noDesk fails the test when a request to Asana named something local-only.
func (a *deskAsana) noDesk(t *testing.T) {
	t.Helper()
	for _, r := range a.requests() {
		if strings.Contains(r, gid.DeskPrefix) {
			t.Errorf("a request to Asana names local-only data: %s", r)
		}
	}
}

func (a *deskAsana) syncer(st *store.Store) func(context.Context) (*sync.Syncer, error) {
	return func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(a.srv.Client())
		api.BaseURL = a.srv.URL
		return &sync.Syncer{API: api, Store: st, Cfg: sync.Config{CompletedDays: 14}}, nil
	}
}

// deskServer is an offline server over st that keeps its desk backups in a temporary folder.
func deskServer(t *testing.T, st *store.Store) *Server {
	return &Server{app: wire.AgentUseCases(st), BackupDir: filepath.Join(t.TempDir(), "backups")}
}

func taskNames(ts []readmodel.TaskSummary) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

// The agent's working notes, as design.md 3 章 "呼び出しの例" has them: made, ticked off,
// found again and deleted, all on this computer, with who wrote them.
func TestDeskWorkingNotes(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	cs := connectAsEn(t, s, "claude-code")

	var top WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "#123 を直す手順", "local_only": true}, &top)
	if !gid.IsDesk(top.TaskGID) || top.Sent || !top.LocalOnly || top.Note != "local-only: kept on this computer, nothing to send to Asana"+`; placed in local-only project "作業メモ"` {
		t.Fatalf("create_task local_only = %+v, want a desk: task, not sent, with the local-only note", top)
	}
	var subs []string
	for _, name := range []string{"再現テストを書く", "直す", "PR を出す"} {
		var w WriteOutput
		mustCall(t, cs, "create_task", map[string]any{"name": name, "parent": top.TaskGID}, &w) // no local_only: the parent is local
		if !gid.IsDesk(w.TaskGID) || !w.LocalOnly || w.Sent {
			t.Fatalf("subtask %s = %+v, want local-only", name, w)
		}
		subs = append(subs, w.TaskGID)
	}
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": subs[0], "completed": true}, &w)
	if !w.LocalOnly || w.Sent || w.TaskGID != subs[0] {
		t.Fatalf("update_task = %+v", w)
	}

	// Found again after a compact: where local lists them with who changed them.
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "local", "completion": "open"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"#123 を直す手順", "直す", "PR を出す"}) {
		t.Fatalf("list_tasks where local = %v", got)
	}
	for _, tk := range list.Tasks {
		if !tk.Place.IsDesk() || tk.ChangedBy != "mcp:claude-code" || tk.ChangedAt == "" {
			t.Errorf("listed %s: local_only %v, changed_by %q, changed_at %q", tk.Name, tk.Place.IsDesk(), tk.ChangedBy, tk.ChangedAt)
		}
	}
	// The default list is Asana's, as before.
	var asanaList TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{}, &asanaList)
	for _, tk := range asanaList.Tasks {
		if tk.Place.IsDesk() {
			t.Errorf("list_tasks without where lists local-only %s", tk.Name)
		}
	}
	// A search finds them by default; where asana does not.
	var found SearchOutput
	mustCall(t, cs, "search_tasks", map[string]any{"query": "再現"}, &found)
	if got := taskNames(found.Tasks); !slices.Equal(got, []string{"再現テストを書く"}) {
		t.Errorf("search_tasks = %v, want the local-only task", got)
	}
	var none SearchOutput
	mustCall(t, cs, "search_tasks", map[string]any{"query": "再現", "where": "asana"}, &none)
	if len(none.Tasks) != 0 {
		t.Errorf("search_tasks where asana = %v", taskNames(none.Tasks))
	}
	wantError(t, cs, "list_tasks", map[string]any{"where": "desk"}, "where")

	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": subs[0]}, &got)
	if got.Task == nil || !got.Task.Place.IsDesk() || !got.Task.Completed || got.Task.CreatedBy != "mcp:claude-code" {
		t.Fatalf("get_task = %+v", got.Task)
	}

	// Done: one delete takes the subtasks too, kept in the backups.
	var del DeleteTaskOutput
	mustCall(t, cs, "delete_task", map[string]any{"gid": top.TaskGID}, &del)
	if !del.LocalOnly || del.Sent || del.Plan.Subtasks != 3 {
		t.Fatalf("delete_task = %+v", del)
	}
	for _, g := range append([]string{top.TaskGID}, subs...) {
		wantError(t, cs, "get_task", map[string]any{"gid": g}, "見つかりません")
	}
	if b, err := os.ReadFile(filepath.Join(s.BackupDir, app.DeskDeletedFile)); err != nil || !strings.Contains(string(b), "PR を出す") {
		t.Errorf("backup %q: %v", b, err)
	}
	// 作業メモ is listed after the Asana projects.
	var ps ProjectsOutput
	mustCall(t, cs, "list_projects", map[string]any{}, &ps)
	if n := len(ps.Projects); n < 2 || ps.Projects[n-1].Name != "作業メモ" || !ps.Projects[n-1].Place.IsDesk() || ps.Projects[0].Place.IsDesk() {
		t.Errorf("list_projects = %+v", ps.Projects)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("the outbox holds %v", ops)
	}
}

// Where create_task makes a task (design.md 3 章, create_task の作り先).
func TestDeskCreateTarget(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")

	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "調査メモ", "local_only": true}, &p)
	if !gid.IsDesk(p.ProjectGID) || !p.LocalOnly || p.Sent == nil || *p.Sent {
		t.Fatalf("create_project local_only = %+v", p)
	}
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "読む", "local_only": true, "project": "調査"}, &w)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": w.TaskGID}, &got)
	if len(got.Task.Memberships) != 1 || got.Task.Memberships[0].ProjectGID != p.ProjectGID {
		t.Errorf("local_only + project went to %+v, want %s", got.Task.Memberships, p.ProjectGID)
	}
	mustCall(t, cs, "create_task", map[string]any{"name": "gid で", "project": p.ProjectGID}, &w)
	if !w.LocalOnly {
		t.Errorf("a desk project's gid makes a local-only task: %+v", w)
	}

	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "project": "新居"},
		"no local-only project matches", "Asana project")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "project": "調査メモ"}, "is local-only", "local_only: true")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "parent": "local:waiting"}, "Asana task")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "local_only": true, "assignee": "u2"}, "assignee", "local-only")
	wantError(t, cs, "create_project", map[string]any{"name": "x", "local_only": true, "team": "t"}, "team")

	// Neither: Asana, as before; offline, the note says it will reach Asana.
	w = WriteOutput{}
	mustCall(t, cs, "create_task", map[string]any{"name": "Asana へ", "project": "p1"}, &w)
	if w.LocalOnly || !gid.IsLocal(w.TaskGID) || w.Sent || !strings.Contains(w.Note, "will be sent to Asana on the next sync") {
		t.Errorf("create_task in Asana offline = %+v", w)
	}
}

// update_task on a local-only task: the fields it has, its own assignee (me, agent, none),
// the rest refused at once.
func TestDeskUpdateTask(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "メモ", "local_only": true}, &w)
	g := w.TaskGID

	// A local task's own assignee (Issue #296): me is set, and the note says it is the user.
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "assignee": "me"}, &w)
	if !w.LocalOnly || !strings.Contains(w.Note, "the assignee is now me (the user)") {
		t.Errorf("assignee me = %+v", w)
	}
	if r, err := st.DeskTaskRecord(context.Background(), g); err != nil || r.Assignee != "me" || r.AssigneeBy != "mcp:test" {
		t.Errorf("assignee me stored as %+v (%v)", r, err)
	}
	mustCall(t, cs, "update_task", map[string]any{"gid": g, "name": "メモ2", "notes": "**太字**", "due_on": "2026-11-20", "assignee": "me"}, &w)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": g}, &got)
	if got.Task.Name != "メモ2" || got.DescriptionMarkdown != "**太字**" || got.Task.DueOn != "2026-11-20" {
		t.Errorf("after update: %+v %q", got.Task, got.DescriptionMarkdown)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": g, "assignee": "u2", "add_tags": []string{"x"}, "name": "変えない"},
		"tags cannot be set on a local-only task", "send_to_asana")
	wantError(t, cs, "update_task", map[string]any{"gid": g, "assignee": "u2"}, "me, agent or none only", "send it to Asana first")
	wantError(t, cs, "update_task", map[string]any{"gid": g, "custom_fields": map[string]any{"x": 1}}, "custom_fields")
	wantError(t, cs, "update_task", map[string]any{"gid": g}, "nothing to update")
	mustCall(t, cs, "get_task", map[string]any{"gid": g}, &got)
	if got.Task.Name != "メモ2" {
		t.Errorf("a refused update changed the name to %q", got.Task.Name)
	}
	// An Asana project takes it (Issue #151 段 2) by its whole name or gid only.
	wantError(t, cs, "move_task", map[string]any{"gid": g, "project": "新居"}, "whole name or gid")
	wantError(t, cs, "move_task", map[string]any{"gid": g, "section": "家具", "my_tasks": true}, "Asana only")
}

// Sections, projects and comments of the desk through the tools that have them.
func TestDeskSectionsProjectsComments(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "ブログ", "local_only": true}, &p)
	var w WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": "ブログ", "name": "下書き"}, &w)
	if !gid.IsDesk(w.SectionGID) || !w.LocalOnly {
		t.Fatalf("create_section = %+v", w)
	}
	mustCall(t, cs, "rename_section", map[string]any{"project": p.ProjectGID, "section": "下書き", "name": "書きかけ"}, &w)
	if !w.LocalOnly {
		t.Errorf("rename_section = %+v", w)
	}
	var task WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "記事", "project": p.ProjectGID}, &task)
	mustCall(t, cs, "move_task", map[string]any{"gid": task.TaskGID, "project": p.ProjectGID, "section": "書きかけ"}, &w)
	if !w.LocalOnly {
		t.Errorf("move_task = %+v", w)
	}
	mustCall(t, cs, "add_comment", map[string]any{"gid": task.TaskGID, "text": "メモ"}, &w)
	if !w.LocalOnly || w.Sent {
		t.Errorf("add_comment = %+v", w)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": task.TaskGID}, &got)
	if got.Task.Memberships[0].SectionName != "書きかけ" || len(got.Comments) != 1 || got.Comments[0].Author != "mcp:test" || !got.Comments[0].Mine {
		t.Fatalf("get_task = %+v %+v", got.Task.Memberships, got.Comments)
	}
	mustCall(t, cs, "update_comment", map[string]any{"gid": got.Comments[0].GID, "text": "直したメモ"}, &w)
	mustCall(t, cs, "delete_comment", map[string]any{"gid": got.Comments[0].GID}, &w)
	if !w.LocalOnly {
		t.Errorf("delete_comment = %+v", w)
	}

	var po ProjectOutput
	mustCall(t, cs, "get_project", map[string]any{"project": "ブログ"}, &po)
	if !po.Project.Place.IsDesk() || len(po.Project.Sections) != 2 || po.Counts == nil || po.Counts.Tasks != 1 {
		t.Errorf("get_project = %+v %+v", po.Project, po.Counts)
	}
	if po.Brief != nil || !strings.Contains(po.Note, "no brief") && !strings.Contains(po.Note, "ブリーフ") {
		t.Errorf("get_project does not say why it has no brief: %+v %q", po.Brief, po.Note)
	}
	var pw ProjectWriteOutput
	mustCall(t, cs, "update_project", map[string]any{"project": p.ProjectGID, "name": "ブログ記事", "notes": "# 方針"}, &pw)
	if !pw.LocalOnly || pw.Sent == nil || *pw.Sent {
		t.Errorf("update_project = %+v", pw)
	}
	wantError(t, cs, "update_project", map[string]any{"project": p.ProjectGID, "owner": "me"}, "owner", "local-only project")
	wantError(t, cs, "update_project", map[string]any{"project": "p1", "name": "改名"}, "name")
	var ps ProjectsOutput
	mustCall(t, cs, "list_projects", map[string]any{}, &ps)
	if ps.Projects[len(ps.Projects)-1].Name != "ブログ記事" {
		t.Errorf("list_projects = %+v", ps.Projects)
	}
	mustCall(t, cs, "move_task", map[string]any{"gid": task.TaskGID, "project": p.ProjectGID}, &w) // to its first section
	mustCall(t, cs, "delete_section", map[string]any{"project": p.ProjectGID, "section": "書きかけ"}, &w)
	if !w.LocalOnly {
		t.Errorf("delete_section = %+v", w)
	}
}

// A tool that works on Asana only refuses local-only data with the common error, and asks
// Asana nothing: every registered tool that deskTools does not list, with a desk: gid in
// every string (or list of strings) argument of its input schema. A tool added later is
// checked as soon as it is registered.
func TestDeskAsanaOnlyToolsRefused(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "メモ", "local_only": true}, &w)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, tool := range res.Tools {
		if deskTools[tool.Name] {
			continue
		}
		args := deskArgsFor(t, tool, w.TaskGID)
		if len(args) == 0 {
			continue // nothing to name a gid with
		}
		before := len(fake.requests())
		if !slices.ContainsFunc(slices.Collect(maps.Keys(args)), func(k string) bool { return !deskTextArgs[k] }) {
			call(t, cs, tool.Name, args, nil) // text only (a saved search's name): words, not a gid
			continue                          // (noDesk below: never sent to Asana)
		}
		checked++
		wantError(t, cs, tool.Name, args, tool.Name+" works on Asana only;", w.TaskGID, "is local-only (send_to_asana it first)")
		if got := fake.requests(); len(got) != before {
			t.Errorf("%s with desk: asked Asana: %v", tool.Name, got[before:])
		}
	}
	if checked < 10 {
		t.Errorf("only %d tools were checked", checked)
	}
	// A local-only project's name (no Asana project has it) is refused the same way.
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "調査メモ", "local_only": true}, &p)
	before := len(fake.requests())
	wantError(t, cs, "create_status_update", map[string]any{"project": "調査メモ", "status": "on_track", "text": "x"},
		"create_status_update works on Asana only;", p.ProjectGID)
	if got := fake.requests(); len(got) != before {
		t.Errorf("asked Asana: %v", got[before:])
	}
	fake.noDesk(t)
}

// deskArgsFor is g in every string argument of tool's input schema, and [g] in every list
// of strings.
func deskArgsFor(t *testing.T, tool *mcp.Tool, g string) map[string]any {
	t.Helper()
	b, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]struct {
			Type  any `json:"type"`
			Items *struct {
				Type any `json:"type"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatalf("%s: schema %s: %v", tool.Name, b, err)
	}
	is := func(typ any, want string) bool {
		switch v := typ.(type) {
		case string:
			return v == want
		case []any:
			return slices.Contains(v, any(want))
		}
		return false
	}
	args := map[string]any{}
	for name, p := range schema.Properties {
		switch {
		case is(p.Type, "string"):
			args[name] = g
		case is(p.Type, "array") && p.Items != nil && is(p.Items.Type, "string"):
			args[name] = []string{g}
		}
	}
	return args
}

// send_to_asana: a dry run first, the send (subtasks along, the comment left), the second
// call, and the old gid afterwards.
func TestSendToAsana(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "test")
	var top, sub, w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "家具を選ぶ", "local_only": true, "notes": "- ソファ"}, &top)
	mustCall(t, cs, "create_task", map[string]any{"name": "寸法を測る", "parent": top.TaskGID}, &sub)
	mustCall(t, cs, "add_comment", map[string]any{"gid": top.TaskGID, "text": "/Users/me/memo.txt を見た"}, &w)

	wantError(t, cs, "send_to_asana", map[string]any{"gid": top.TaskGID}, "needs project, parent or my_tasks")
	wantError(t, cs, "send_to_asana", map[string]any{"gid": "t1", "project": "p1"}, "local-only")

	before := len(fake.requests())
	var dry SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": top.TaskGID, "project": "新居", "dry_run": true}, &dry)
	if dry.DryRun == nil || len(dry.DryRun.Tasks) != 2 || len(dry.DryRun.Comments) != 1 || dry.DryRun.CommentsSent ||
		!strings.Contains(dry.DryRun.Comments[0].Head, "memo.txt") || dry.Sent || len(dry.Moved) != 0 {
		t.Fatalf("dry run = %+v", dry)
	}
	if got := fake.requests(); len(got) != before {
		t.Errorf("the dry run asked Asana: %v", got[before:])
	}

	var out SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": top.TaskGID, "project": "新居"}, &out)
	if !out.Sent || !gid.IsServer(out.TaskGID) || len(out.Moved) != 2 || len(out.Kept) != 1 {
		t.Fatalf("send = %+v", out)
	}
	for _, m := range out.Moved {
		if !gid.IsServer(m.To) {
			t.Errorf("moved %s to %s, want an Asana gid", m.From, m.To)
		}
	}
	var again SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": top.TaskGID, "project": "新居"}, &again)
	if !strings.HasPrefix(again.Note, "already sent") || again.TaskGID != out.TaskGID {
		t.Errorf("second send = %+v, want the first one's task with \"already sent\"", again)
	}

	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": top.TaskGID, "offline": true}, &got)
	if got.MovedTo != out.TaskGID || !strings.Contains(got.Note, "was sent to Asana as "+out.TaskGID) {
		t.Errorf("get_task of the old gid = moved_to %q, note %q", got.MovedTo, got.Note)
	}
	if !gid.IsDesk(got.MemoTask) { // the comment not sent is on a local memo task
		t.Errorf("get_task of the old gid: memo_task %q", got.MemoTask)
	}
	wantError(t, cs, "update_task", map[string]any{"gid": top.TaskGID, "name": "x"}, "was sent to Asana as "+out.TaskGID)
	fake.noDesk(t)
}

// Offline, a task is queued for the next sync (local: gid); a local project cannot be sent.
func TestSendToAsanaOffline(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "オフラインで上げる", "local_only": true}, &w)
	var out SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "project": "p1", "section": "手続き"}, &out)
	if out.Sent || !gid.IsLocal(out.TaskGID) || !strings.Contains(out.Note, "next sync") {
		t.Fatalf("offline send = %+v", out)
	}
	var status SyncStatusOutput
	mustCall(t, cs, "sync_status", map[string]any{}, &status)
	if status.LocalOnly.Sending != 1 || status.LocalOnly.Tasks != 0 || len(status.Outbox) != 1 {
		t.Fatalf("sync_status = %+v, want 1 sending", status)
	}
	// Discarding the send brings the task back, and sync_status says why.
	mustCall(t, cs, "resolve_outbox", map[string]any{"id": status.Outbox[0].ID, "action": "discard"}, nil)
	mustCall(t, cs, "sync_status", map[string]any{}, &status)
	if got := status.LocalOnly; got.Sending != 0 || got.Tasks != 1 || len(got.Returned) != 1 ||
		got.Returned[0].GID != w.TaskGID || !strings.Contains(got.Returned[0].Reason, "discarded") { // English whatever the server's language (#184, design.md 5)
		t.Errorf("after the discard, local_only = %+v", got)
	}
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "ローカル", "local_only": true}, &p)
	wantError(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID}, "needs Asana")
	wantError(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID, "project": "p1"}, "for sending a task")
	wantError(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "team": "x", "project": "p1"}, "team")
}

// copy_to_local copies an Asana task to 作業メモ and leaves Asana (and the outbox) as it is.
func TestCopyToLocal(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var out CopyToLocalOutput
	mustCall(t, cs, "copy_to_local", map[string]any{"gid": "t1"}, &out)
	if !gid.IsDesk(out.TaskGID) || !out.LocalOnly || out.Sent || out.Tasks != 1 || !slices.Contains(out.Dropped, "assignee") {
		t.Fatalf("copy_to_local = %+v", out)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": out.TaskGID}, &got)
	if got.Task.Name != "ソファを買う" || got.Task.Memberships[0].ProjectName != "作業メモ" {
		t.Errorf("copy = %+v", got.Task)
	}
	mustCall(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, &got)
	if got.Task.Name != "ソファを買う" {
		t.Errorf("the Asana task = %+v", got.Task)
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("copy_to_local queued %v", ops)
	}
	wantError(t, cs, "copy_to_local", map[string]any{"gid": out.TaskGID}, "local-only already")
}

// copy_to_local of a task being sent from the desk (local:) is refused, naming the desk
// task it is sent from: a copy would make it twice on the desk.
func TestCopyToLocalBeingSent(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "上げ中", "local_only": true}, &w)
	var out SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "project": "p1"}, &out)
	if !gid.IsLocal(out.TaskGID) {
		t.Fatalf("send = %+v", out)
	}
	wantError(t, cs, "copy_to_local", map[string]any{"gid": out.TaskGID}, "being sent to Asana from local-only task "+w.TaskGID)
}

// delete_local_project looks at the local projects only, tells first with dry_run, keeps
// what it deletes, and refuses a project with a task being sent.
func TestDeleteLocalProject(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	cs := connectAsEn(t, s, "test")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "片付け", "local_only": true}, &p)
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "箱を捨てる", "project": p.ProjectGID}, &w)
	mustCall(t, cs, "add_comment", map[string]any{"gid": w.TaskGID, "text": "燃えないごみ"}, nil)

	wantError(t, cs, "delete_local_project", map[string]any{"project": "新居"}, "見つかりません")
	var out DeleteLocalProjectOutput
	mustCall(t, cs, "delete_local_project", map[string]any{"project": "片付け", "dry_run": true}, &out)
	if !out.DryRun || out.Tasks != 1 || out.Comments != 1 || out.Name != "片付け" {
		t.Fatalf("dry run = %+v", out)
	}
	mustCall(t, cs, "get_project", map[string]any{"project": p.ProjectGID}, nil)

	// A task being sent holds the project.
	var sent WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "上げる", "project": p.ProjectGID}, &sent)
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": sent.TaskGID, "project": "p1"}, nil)
	wantError(t, cs, "delete_local_project", map[string]any{"project": p.ProjectGID}, "being sent")

	// Without it, the project goes.
	var p2 ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "消す", "local_only": true}, &p2)
	out = DeleteLocalProjectOutput{}
	mustCall(t, cs, "delete_local_project", map[string]any{"project": "消す"}, &out)
	if out.DryRun || out.ProjectGID != p2.ProjectGID || !out.LocalOnly || !strings.Contains(out.Note, "kept in") {
		t.Fatalf("delete = %+v", out)
	}
	wantError(t, cs, "get_project", map[string]any{"project": p2.ProjectGID}, "見つかりません")
	if _, err := os.Stat(filepath.Join(s.BackupDir, app.DeskDeletedFile)); err != nil {
		t.Errorf("no backup: %v", err)
	}
}

// sync_status counts what is on the desk.
func TestSyncStatusLocalOnly(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var status SyncStatusOutput
	mustCall(t, cs, "sync_status", map[string]any{}, &status)
	if status.LocalOnly.Projects != 0 || status.LocalOnly.Tasks != 0 || status.LocalOnly.Returned == nil {
		t.Errorf("empty desk: %+v", status.LocalOnly)
	}
	var a, b WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "a", "local_only": true}, &a)
	mustCall(t, cs, "create_task", map[string]any{"name": "b", "local_only": true}, &b)
	mustCall(t, cs, "update_task", map[string]any{"gid": b.TaskGID, "completed": true}, nil)
	mustCall(t, cs, "sync_status", map[string]any{}, &status)
	if got := status.LocalOnly; got.Projects != 1 || got.Tasks != 2 || got.OpenTasks != 1 || got.Sending != 0 {
		t.Errorf("sync_status local_only = %+v", got)
	}
}

// The instructions tell local-only (desk:) from waiting to be sent (local:), and
// delete_task's description lets the agent delete its own notes.
func TestInstructionsTellLocalOnly(t *testing.T) {
	cs := connectAsEn(t, deskServer(t, seed(t)), "test")
	ins := cs.InitializeResult().Instructions
	for _, want := range []string{`"desk:"`, `"local:…"`, "WILL reach Asana", "local_only: true", "send_to_asana",
		"dry_run", "Writes to Asana tasks", "copy_to_local", "do not retry or call `sync`"} {
		if !strings.Contains(ins, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tool := range res.Tools {
		desc[tool.Name] = tool.Description
	}
	for tool, want := range map[string]string{
		"delete_task":          "without asking",
		"send_to_asana":        "only when the user asks",
		"delete_local_project": "only when the user asks",
	} {
		if !strings.Contains(desc[tool], want) {
			t.Errorf("%s's description lacks %q: %s", tool, want, desc[tool])
		}
	}
	if !strings.Contains(desc["send_to_asana"], "dry_run first") {
		t.Errorf("send_to_asana's description does not ask for a dry run first")
	}
}

// A read-only server has none of the new writes.
func TestDeskToolsNotReadOnly(t *testing.T) {
	cs := connectAsEn(t, &Server{app: wire.AgentUseCases(seed(t)), ReadOnly: true}, "test")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "send_to_asana" || tool.Name == "copy_to_local" || tool.Name == "delete_local_project" {
			t.Errorf("read-only server has %s", tool.Name)
		}
	}
}

// Without a name in initialize, the writer is "mcp".
func TestDeskWriterWithoutClientName(t *testing.T) {
	cs := connectAsEn(t, deskServer(t, seed(t)), "")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "名無し", "local_only": true}, &w)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": w.TaskGID}, &got)
	if got.Task.CreatedBy != "mcp" {
		t.Errorf("created_by = %q, want mcp", got.Task.CreatedBy)
	}
}

// The hook never allows a tool of this server it does not list, whatever local-only
// arguments it is given: a tool added later is asked about until it is listed.
func TestHookAllowsOnlyListedTools(t *testing.T) {
	cs := connectAsEn(t, deskServer(t, seed(t)), "test")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := LocalOnlyHookTools()
	registered := map[string]bool{}
	desk := "desk:0123456789abcdef"
	for _, tool := range res.Tools {
		registered[tool.Name] = true
		if slices.Contains(listed, tool.Name) {
			continue
		}
		in := map[string]any{"gid": desk, "project": desk, "parent": desk, "section": desk, "task_gid": desk, "local_only": true}
		if AllowLocalOnlyCall("asana", ToolPrefix{}, "mcp__asana__"+tool.Name, in) {
			t.Errorf("the hook allows %s, which it does not list", tool.Name)
		}
	}
	for _, name := range listed {
		if !registered[name] {
			t.Errorf("the hook lists %s, which the server does not register", name)
		}
	}
}

// A desk: section alone makes the task in that section's local-only project, online too:
// Asana is asked nothing and local_only comes back. With an Asana project or parent the
// call is refused.
func TestDeskCreateInDeskSection(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "test")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "ブログ", "local_only": true}, &p)
	var sec WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": p.ProjectGID, "name": "下書き"}, &sec)
	before := len(fake.requests())

	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "x", "section": sec.SectionGID}, &w)
	if !w.LocalOnly || !gid.IsDesk(w.TaskGID) || w.Sent {
		t.Fatalf("create_task with a desk section = %+v", w)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": w.TaskGID}, &got)
	if m := got.Task.Memberships; len(m) != 1 || m[0].ProjectGID != p.ProjectGID || m[0].SectionName != "下書き" {
		t.Errorf("made in %+v, want ブログ / 下書き", m)
	}
	wantError(t, cs, "create_task", map[string]any{"name": "x", "section": sec.SectionGID, "project": "p1"}, "local-only", "Asana")
	wantError(t, cs, "create_task", map[string]any{"name": "x", "section": sec.SectionGID, "parent": "t1"}, "local-only", "Asana task")
	if got := fake.requests(); len(got) != before {
		t.Errorf("asked Asana: %v", got[before:])
	}
	fake.noDesk(t)
}

// pushSent with a moved task whose gid is empty (or whatever leaves the push's gids
// shorter than what was given) keeps the gids it has instead of reading past the report.
func TestPushSentEmptyGID(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	out := SendToAsanaOutput{TaskGID: "local:1", Moved: []readmodel.DeskMove{{From: "desk:a", To: ""}, {From: "desk:b", To: "local:2"}}}
	s.pushSent(context.Background(), &out, "desk:a", false)
	if out.TaskGID != "local:1" || out.Moved[0].To != "" || out.Moved[1].To != "local:2" {
		t.Errorf("out = %+v", out)
	}
}
