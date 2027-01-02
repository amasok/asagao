package app_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/testsupport/fakehttp"
)

// Sending local-only tasks and projects to Asana, and copying Asana tasks to the desk
// (Issue #99, tasks.md 3 章), against a fake Asana (httptest) on a real store.

// fakeAsana is a small Asana: it makes tasks, subtasks, comments, projects and sections,
// lists them, and can refuse or lose what it is told to.
type fakeAsana struct {
	t  *testing.T
	mu gosync.Mutex

	next  int
	tasks []map[string]any
	projs []map[string]any
	secs  map[string][]map[string]any // project → sections

	// refuse[name]: the status a create of a task named name gets (made nothing), with
	// refuseMsg[name] as Asana's message when set.
	refuse    map[string]int
	refuseMsg map[string]string
	// lose[name]: the create of a task named name is made, then answered 502.
	lose map[string]bool
	// refuseComments: every comment is answered 400; commentStatus: answered that status
	// (a 5xx), whether Asana added it is not told.
	refuseComments bool
	commentStatus  int
	// loseComments: a comment is made, then answered 502; stories: the comments made, by
	// task (listed by GET /tasks/<gid>/stories).
	loseComments bool
	stories      map[string][]map[string]any
	// storiesStatus: listing a task's stories is answered that status; otherMe: the user
	// logged in is another one.
	storiesStatus int
	otherMe       string
	// project creation: made then the connection dropped (loseProject), answered 502
	// without making it (failProject), or held until release is closed.
	loseProject, failProject bool
	release                  chan struct{}
	projectPosts             int
	// gone[g]: project or parent task g is deleted in Asana: listing its tasks is 404.
	gone map[string]bool
}

func newFakeAsana(t *testing.T) *fakeAsana {
	return &fakeAsana{t: t, next: 9000, refuse: map[string]int{}, refuseMsg: map[string]string{}, lose: map[string]bool{}, gone: map[string]bool{},
		secs: map[string][]map[string]any{"p1": {{"gid": "s1", "name": "家具"}, {"gid": "s2", "name": "手続き"}}}}
}

func (f *fakeAsana) gid() string {
	f.next++
	return fmt.Sprint(f.next)
}

func ref(g string) map[string]any { return map[string]any{"gid": g} }

func reply(w http.ResponseWriter, status int, data any) {
	if status >= 400 {
		fakeasana.WriteError(w, status, "refused")
		return
	}
	fakeasana.WriteValue(w, status, data)
}

func (f *fakeAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct{ Data map[string]any }
	in.Data = fakeasana.Body(r)
	path := strings.TrimPrefix(r.URL.Path, "/api/1.0")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	now := time.Now().UTC().Format(time.RFC3339)
	switch {
	case r.Method == http.MethodGet && path == "/users/me":
		me := "me"
		if f.otherMe != "" {
			me = f.otherMe
		}
		reply(w, 200, map[string]any{"gid": me, "name": "Me"})
	case r.Method == http.MethodPost && (path == "/tasks" || (len(parts) == 3 && parts[0] == "tasks" && parts[2] == "subtasks")):
		name, _ := in.Data["name"].(string)
		if st := f.refuse[name]; st != 0 {
			if msg := f.refuseMsg[name]; msg != "" {
				fakeasana.WriteError(w, st, msg)
				return
			}
			reply(w, st, nil)
			return
		}
		f.mu.Lock()
		t := map[string]any{"gid": f.gid(), "name": name, "created_at": now, "modified_at": now, "created_by": ref("me"),
			"workspace": ref("w1"), "completed": in.Data["completed"] == true, "notes": in.Data["notes"],
			"html_notes": in.Data["html_notes"], "resource_subtype": "default_task"}
		if len(parts) == 3 {
			t["parent"] = ref(parts[1])
		}
		if ps, ok := in.Data["projects"].([]any); ok && len(ps) > 0 {
			t["memberships"] = []any{map[string]any{"project": ref(ps[0].(string)), "section": ref("s1")}}
			t["_project"] = ps[0]
		}
		if a, ok := in.Data["assignee"].(string); ok {
			t["assignee"] = ref(a)
		}
		f.tasks = append(f.tasks, t)
		f.mu.Unlock()
		if f.lose[name] {
			reply(w, 502, nil)
			return
		}
		reply(w, 201, t)
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "tasks" && parts[2] == "stories":
		if f.refuseComments {
			reply(w, 400, nil)
			return
		}
		if f.commentStatus != 0 {
			reply(w, f.commentStatus, nil)
			return
		}
		f.mu.Lock()
		s := map[string]any{"gid": f.gid(), "type": "comment", "resource_subtype": "comment_added", "text": in.Data["text"],
			"html_text": in.Data["html_text"], "created_at": now, "created_by": map[string]any{"gid": "me", "name": "Me"}}
		if f.stories == nil {
			f.stories = map[string][]map[string]any{}
		}
		f.stories[parts[1]] = append(f.stories[parts[1]], s)
		lose := f.loseComments
		f.mu.Unlock()
		if lose {
			reply(w, 502, nil)
			return
		}
		reply(w, 201, s)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "tasks" && parts[2] == "stories":
		f.mu.Lock()
		out := append([]map[string]any{}, f.stories[parts[1]]...)
		gone, status := f.gone[parts[1]], f.storiesStatus
		f.mu.Unlock()
		if gone {
			reply(w, 404, nil)
			return
		}
		if status != 0 {
			reply(w, status, nil)
			return
		}
		reply(w, 200, out)
	case r.Method == http.MethodGet && path == "/tasks":
		q := r.URL.Query()
		if f.gone[q.Get("project")] || f.gone[q.Get("workspace")] {
			reply(w, 404, nil)
			return
		}
		var out []map[string]any
		f.mu.Lock()
		for _, t := range f.tasks {
			if p := q.Get("project"); p != "" && t["_project"] != p {
				continue
			}
			if a := q.Get("assignee"); a != "" && fmt.Sprint(t["assignee"]) != fmt.Sprint(ref(a)) {
				continue
			}
			out = append(out, t)
		}
		f.mu.Unlock()
		reply(w, 200, out)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "tasks" && parts[2] == "subtasks":
		if f.gone[parts[1]] {
			reply(w, 404, nil)
			return
		}
		var out []map[string]any
		f.mu.Lock()
		for _, t := range f.tasks {
			if p, ok := t["parent"].(map[string]any); ok && p["gid"] == parts[1] {
				out = append(out, t)
			}
		}
		f.mu.Unlock()
		reply(w, 200, out)
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "tasks" && parts[2] == "duplicate":
		f.mu.Lock()
		defer f.mu.Unlock()
		reply(w, 201, map[string]any{"new_task": map[string]any{"gid": f.gid(), "name": in.Data["name"]}})
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "tasks":
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, t := range f.tasks {
			if t["gid"] == parts[1] {
				reply(w, 200, t)
				return
			}
		}
		reply(w, 404, nil)
	case r.Method == http.MethodPost && path == "/projects":
		f.mu.Lock()
		f.projectPosts++
		release := f.release
		f.mu.Unlock()
		if release != nil {
			<-release
		}
		if f.failProject {
			reply(w, 502, nil)
			return
		}
		f.mu.Lock()
		p := map[string]any{"gid": f.gid(), "name": in.Data["name"], "created_at": now, "workspace": ref("w1"), "owner": ref("me")}
		f.projs = append(f.projs, p)
		f.secs[p["gid"].(string)] = []map[string]any{{"gid": f.gid(), "name": "Untitled section"}}
		f.mu.Unlock()
		if f.loseProject {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		reply(w, 201, p)
	case r.Method == http.MethodGet && path == "/projects":
		f.mu.Lock()
		out := append([]map[string]any{}, f.projs...)
		f.mu.Unlock()
		reply(w, 200, out)
	case r.Method == http.MethodGet && len(parts) == 3 && parts[0] == "projects" && parts[2] == "sections":
		f.mu.Lock()
		out := append([]map[string]any{}, f.secs[parts[1]]...)
		f.mu.Unlock()
		reply(w, 200, out)
	case r.Method == http.MethodPut && len(parts) == 2 && parts[0] == "sections":
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, secs := range f.secs {
			for _, sec := range secs {
				if sec["gid"] == parts[1] {
					sec["name"] = in.Data["name"]
					reply(w, 200, sec)
					return
				}
			}
		}
		reply(w, 404, nil)
	case r.Method == http.MethodPost && len(parts) == 3 && parts[0] == "projects" && parts[2] == "sections":
		f.mu.Lock()
		s := map[string]any{"gid": f.gid(), "name": in.Data["name"]}
		f.secs[parts[1]] = append(f.secs[parts[1]], s)
		f.mu.Unlock()
		reply(w, 201, s)
	case r.Method == http.MethodGet:
		reply(w, 200, []any{})
	default:
		reply(w, 200, map[string]any{})
	}
}

// named returns the tasks Asana has with that name.
func (f *fakeAsana) named(name string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, t := range f.tasks {
		if t["name"] == name {
			out = append(out, t)
		}
	}
	return out
}

// checkNoDesk fails when a request named a desk gid, in its URL or its body.
func checkNoDesk(t *testing.T, reqs []fakehttp.Request) {
	t.Helper()
	if len(reqs) == 0 {
		return // nothing was sent (a test of an offline push)
	}
	for _, r := range reqs {
		s := r.Method + " " + r.URL + " " + string(r.Body)
		if l := strings.ToLower(s); strings.Contains(l, "desk:") || strings.Contains(l, "desk%3a") {
			t.Errorf("a request named a desk gid: %s", s)
		}
	}
}

// sendEnv is a deskEnv with a fake Asana and a syncer for it.
type sendEnv struct {
	*deskEnv
	fake   *fakeAsana
	srv    *fakeasana.Server // fake, served: every request is recorded
	syncer *sync.Syncer
}

func newSendEnv(t *testing.T) *sendEnv {
	e := newDeskEnv(t)
	// by the same clock as the fake Asana's created_at, which a send's checks compare with
	e.now = time.Now().UTC().Truncate(time.Second)
	store.SetDeskMarkdown(richtext.ToEditableMarkdown)
	fake := newFakeAsana(t)
	srv := fakeasana.New(t)
	srv.Handle("/", fake.ServeHTTP)
	c := asana.NewClient(srv.Client())
	c.BaseURL = srv.URL
	c.MaxRetries = 0
	s := &sendEnv{deskEnv: e, fake: fake, srv: srv, syncer: &sync.Syncer{API: c, Store: e.st, RichText: richtext.Converter{}}}
	t.Cleanup(func() { checkNoDesk(t, srv.Requests()) })
	return s
}

// push pushes as the entry points do after a write (online, or offline).
func (e *sendEnv) push(online bool) app.PushReport {
	e.t.Helper()
	return e.uc.PushNow(nil).Run(e.ctx, func(context.Context) (app.Pusher, error) {
		if !online {
			return nil, errors.New("offline")
		}
		return e.syncer, nil
	}, app.PushTarget{})
}

func (e *sendEnv) send(in app.DeskSendInput) app.DeskSendOutput {
	e.t.Helper()
	out, err := e.desk().Send(e.ctx, in, e.syncer)
	e.must(err)
	return out
}

func (e *sendEnv) opsOf(kind string) int {
	e.t.Helper()
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	n := 0
	for _, op := range ops {
		if string(op.Kind) == kind {
			n++
		}
	}
	return n
}

func (e *sendEnv) activity(action desk.Action) []readmodel.DeskActivity {
	e.t.Helper()
	as, err := e.st.DeskActivity(e.ctx, 0, 0)
	e.must(err)
	var out []readmodel.DeskActivity
	for _, a := range as {
		if a.Action == string(action) {
			out = append(out, a)
		}
	}
	return out
}

// --- 3.1: sending ---

func TestDeskSendTwiceQueuesOnce(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順", NotesMD: "# 見出し"})
	sub := e.task(desk.NewTask{ParentGID: a, Name: "サブ", Completed: true})
	in := app.DeskSendInput{GID: a, Project: "新居", Section: "手続き", IncludeSubtasks: true}
	first, err := e.desk().Send(e.ctx, in, nil)
	e.must(err)
	if !gid.IsLocal(first.TaskGID) || len(first.Moved) != 2 || first.Moved[1].From != sub || first.Already {
		t.Fatalf("first send %+v", first)
	}
	second, err := e.desk().Send(e.ctx, in, nil)
	e.must(err)
	if !second.Already || second.TaskGID != first.TaskGID || len(second.Moved) != 2 || second.Moved[1] != first.Moved[1] {
		t.Fatalf("second send %+v, first %+v", second, first)
	}
	if n := e.opsOf("create_task"); n != 2 {
		t.Fatalf("%d creates queued, want 2 (the task and its subtask, once)", n)
	}
	// the subtask is created completed, under the parent's local task, in no project
	ops, _ := e.st.ListOps(e.ctx)
	for _, op := range ops {
		if op.TaskGID == first.Moved[1].To && (op.Payload["parent"] != first.TaskGID || op.Payload["completed"] != true) {
			t.Errorf("subtask create %+v", op.Payload)
		}
		if op.TaskGID == first.TaskGID && (op.Payload["project"] != "p1" || op.Payload["section"] != "s2" ||
			!strings.Contains(fmt.Sprint(op.Payload["html_notes"]), "<h1>見出し</h1>")) {
			t.Errorf("task create %+v", op.Payload)
		}
	}
	// it is being sent: written to is refused, it is not deletable
	if _, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{Name: ptr("x")}); !errors.Is(err, readmodel.ErrDeskSent) {
		t.Fatalf("update while being sent: %v", err)
	}
	// online now: sent, the desk task is a mark
	rep := e.push(true)
	if !rep.Sent {
		t.Fatalf("push %+v %v", rep.Outcome, rep.Err)
	}
	r := e.record(a)
	if r.SentTo == "" || gid.IsLocal(r.SentTo) || r.NotesMD != "" {
		t.Fatalf("mark %+v", r)
	}
	if len(e.fake.named("手順")) != 1 || len(e.fake.named("サブ")) != 1 {
		t.Fatal("made more than once in Asana")
	}
	third, err := e.desk().Send(e.ctx, in, nil)
	e.must(err)
	if !third.Already || third.TaskGID != r.SentTo {
		t.Fatalf("after the push %+v (sent as %s)", third, r.SentTo)
	}
}

func TestDeskSendNeedsOneTarget(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順"})
	for _, in := range []app.DeskSendInput{{GID: a}, {GID: a, Project: "新居", MyTasks: true}, {GID: a, Section: "家具"}} {
		if _, err := e.desk().Send(e.ctx, in, nil); err == nil {
			t.Errorf("%+v: sent", in)
		}
	}
	e.noOutbox()
	if r := e.record(a); r.SentTo != "" {
		t.Fatalf("%+v", r)
	}
	// my_tasks: the default workspace, assigned to me
	out := e.send(app.DeskSendInput{GID: a, MyTasks: true})
	ops, _ := e.st.ListOps(e.ctx)
	if len(ops) != 1 || ops[0].Payload["workspace"] != "w1" || ops[0].Payload["assignee"] != "me" || out.TaskGID != ops[0].TaskGID {
		t.Fatalf("%+v", ops)
	}
}

func TestDeskSendDryRun(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順"})
	e.task(desk.NewTask{ParentGID: a, Name: "サブ"})
	long := strings.Repeat("あ", 80)
	_, err := e.desk().AddComment(e.ctx, a, long)
	e.must(err)
	_, err = e.desk().AddComment(e.ctx, a, "短い\nコメント")
	e.must(err)
	out := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true, DryRun: true})
	p := out.DryRun
	if p == nil || len(p.Tasks) != 2 || p.Tasks[1].Name != "サブ" || len(p.Comments) != 2 || p.CommentsSent {
		t.Fatalf("%+v", p)
	}
	if h := p.Comments[0].Head; len([]rune(h)) != desk.CommentHeadRunes+1 || p.Comments[1].Head != "短い コメント" {
		t.Fatalf("heads %q %q", h, p.Comments[1].Head)
	}
	out = e.send(app.DeskSendInput{GID: a, Project: "新居", DryRun: true})
	if len(out.DryRun.Tasks) != 1 || len(out.DryRun.KeptSubtasks) != 1 {
		t.Fatalf("%+v", out.DryRun)
	}
	e.noOutbox()
}

// Without include_subtasks the subtasks stay on the desk, top-level.
func TestDeskSendWithoutSubtasks(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "手順"})
	sub := e.task(desk.NewTask{ParentGID: a, Name: "サブ"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居"})
	if len(out.Moved) != 1 || len(out.KeptLocal) != 1 || out.KeptLocal[0] != sub {
		t.Fatalf("%+v", out)
	}
	if r := e.record(sub); r.ParentGID != "" || r.SectionGID == "" || r.SentTo != "" {
		t.Fatalf("subtask %+v", r)
	}
}

// --- 3.3: coming back ---

// Sent offline and discarded: the task comes back as it was (its Markdown kept); what
// was changed in the cache meanwhile is written back.
func TestDeskSendOfflineThenDiscard(t *testing.T) {
	e := newSendEnv(t)
	notes := "# 見出し\n\n- [リンク](https://example.com)\n- **太字**"
	a := e.task(desk.NewTask{Name: "手順", NotesMD: notes, DueOn: "2026-12-24"})
	sub := e.task(desk.NewTask{ParentGID: a, Name: "サブ"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	e.push(false)
	// renamed in the cache while it waits
	e.must(e.tasks().UpdateHere(e.ctx, out.TaskGID, app.TaskUpdate{Name: ptr("手順 (改)")}))
	ops, _ := e.st.ListOps(e.ctx)
	var create int64
	for _, op := range ops {
		if op.Kind == "create_task" && op.TaskGID == out.TaskGID {
			create = op.ID
		}
	}
	e.must(e.st.DiscardOp(e.ctx, create))
	r := e.record(a)
	if r.SentTo != "" || r.ReturnedAt == "" || r.MaybeInAsanaSince != "" || r.NotesMD != notes || r.Name != "手順 (改)" ||
		r.DueOn != "2026-12-24" || r.SendTarget == "" {
		t.Fatalf("back %+v", r)
	}
	if s := e.record(sub); s.SentTo != "" || s.ParentGID != a {
		t.Fatalf("subtask %+v", s)
	}
	e.noOutbox()
	if len(e.activity(desk.ActionReturn)) != 2 {
		t.Fatalf("activity %+v", e.activity(desk.ActionReturn))
	}
	// and it can be sent again
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	e.push(true)
	if len(e.fake.named("手順 (改)")) != 1 {
		t.Fatal("not sent again")
	}
}

// Asana refused the create (400): the task comes back, recorded as rejected; a create
// that is not the desk's stays failed as before.
func TestDeskSendRejected(t *testing.T) {
	e := newSendEnv(t)
	e.fake.refuse["断られる"] = 400
	e.fake.refuse["ふつう"] = 400
	a := e.task(desk.NewTask{Name: "断られる"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "ふつう", Project: "新居"})
	e.must(err)
	rep := e.push(true)
	r := e.record(a)
	if r.SentTo != "" || r.MaybeInAsanaSince != "" || r.ReturnedAt == "" {
		t.Fatalf("back %+v", r)
	}
	found := false
	for _, d := range rep.Result.Discarded {
		if d.Reason == readmodel.DiscardReasonRejected && d.ReturnedToDesk() {
			found = true
		}
	}
	if !found {
		t.Fatalf("discards %+v", rep.Result.Discarded)
	}
	ops, _ := e.st.ListOps(e.ctx)
	if len(ops) != 1 || ops[0].State != "failed" {
		t.Fatalf("the other create %+v", ops)
	}
	if len(e.activity(desk.ActionReturnRejected)) != 1 {
		t.Fatal("not in the activity")
	}
}

// What was made under a task Asana refuses comes back with it, whatever was moved since:
// the rest of the same push sends none of it, nor drops it as deleted in Asana (404), and
// another push makes nothing twice (Issue #472).
func TestDeskSendRejectedKeepsWhatWasMadeUnderIt(t *testing.T) {
	e := newSendEnv(t)
	e.fake.refuse["断られる"] = 400
	p := e.task(desk.NewTask{Name: "断られる"})
	e.send(app.DeskSendInput{GID: p, Project: "新居"})
	local := e.record(p).SentTo
	under := func(name string) string {
		r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: name, Parent: local})
		e.must(err)
		return r.GID()
	}
	under("残る子")
	out := under("外へ移した子")
	e.must(e.taskOps().SetParent(e.ctx, out, "a1", model.Position{}))
	e.must(e.taskOps().SetParent(e.ctx, "t1", local, model.Position{}))
	e.must(e.st.DuplicateTaskLocal(e.ctx, "t1", "写し", e.now))

	rep := e.push(true)
	e.push(true)
	for _, d := range rep.Result.Discarded {
		if d.DeletedInAsana() {
			t.Errorf("dropped as deleted: %+v", d)
		}
	}
	rows, err := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{ParentGID: p})
	e.must(err)
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	if !slices.Equal(names, []string{"残る子", "外へ移した子"}) {
		t.Errorf("back on the desk: %q", names)
	}
	for _, name := range []string{"断られる", "残る子", "外へ移した子"} {
		if n := len(e.fake.named(name)); n != 0 {
			t.Errorf("Asana has %d tasks named %q", n, name)
		}
	}
	dups := 0
	for _, r := range e.srv.Requests() {
		if strings.HasSuffix(r.Path, "/tasks/t1/duplicate") {
			dups++
		}
	}
	if dups != 1 {
		t.Errorf("duplicated %d times", dups)
	}
}

// Sent alone (the chosen changes only), each create says it went back to the desk, not what
// the desk could not hold of it, which is still to be announced (Issue #472).
func TestSendOnlyRejectedSaysWhatCameBack(t *testing.T) {
	e := newSendEnv(t)
	e.fake.refuse["断られる"] = 400
	p := e.task(desk.NewTask{Name: "断られる"})
	e.send(app.DeskSendInput{GID: p, Project: "新居"})
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "子", Parent: e.record(p).SentTo})
	e.must(err)
	e.must(e.st.UpdateTaskLocal(e.ctx, r.GID(), map[string]any{"liked": true}, e.now))
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	var ids []int64
	for _, op := range ops {
		ids = append(ids, op.ID)
	}
	rep, err := e.uc.Outbox().SendOnly(e.ctx, ids, nil, e.uc.PushNow(nil), func(context.Context, gid.Place) (app.Pusher, error) { return e.syncer, nil })
	e.must(err)
	if len(rep.Changes) < 2 {
		t.Fatalf("changes %+v", rep.Changes)
	}
	back := "Asana が受け付けなかったため、ローカルに戻しました"
	for _, c := range rep.Changes {
		if why := rep.Why(i18n.Ja, c); string(c.Op.Kind) == "create_task" && why != back {
			t.Errorf("%s: %q, want %q", c.Op.TaskGID, why, back)
		}
	}
	e.must(e.uc.Outbox().MarkDiscardsNotified(e.ctx, rep.Told()))
	left, err := e.st.PendingDiscards(e.ctx)
	e.must(err)
	if len(left) != 1 || !left[0].NotKept() {
		t.Errorf("still to be announced: %+v, want the like", left)
	}
}

// Asana made it but the answer was lost (502): the create is checked in Asana and found,
// not made twice.
func TestDeskSend502Reconciles(t *testing.T) {
	e := newSendEnv(t)
	e.fake.lose["失われる"] = true
	a := e.task(desk.NewTask{Name: "失われる"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	e.push(true)
	delete(e.fake.lose, "失われる")
	e.push(true)
	r := e.record(a)
	if r.SentTo == "" || gid.IsLocal(r.SentTo) {
		t.Fatalf("not re-pointed: %+v (outbox %d)", r, e.unsent())
	}
	if n := len(e.fake.named("失われる")); n != 1 {
		t.Fatalf("made %d times", n)
	}
}

// Sent (the answer lost), then the user reset: the task comes back maybe in Asana, and the
// next push finds it there and makes it a mark, not a second task.
func TestDeskSendThenReset(t *testing.T) {
	e := newSendEnv(t)
	e.fake.lose["送った"] = true
	a := e.task(desk.NewTask{Name: "送った"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"})
	e.st.SetDescribeChange(func(op store.Op) string { return string(op.Kind) })
	// sent once (lost), not checked yet
	ops, _ := e.st.ListOps(e.ctx)
	e.must(e.st.CountAttempt(e.ctx, ops[0].ID, time.Now()))
	_, err := e.st.BeginSend(e.ctx, ops[0].ID, time.Now())
	e.must(err)
	e.must(e.st.MarkOpVerify(e.ctx, ops[0].ID, ""))
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "8888", "name": "送った", "_project": "p1",
		"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": ref("me"), "workspace": ref("w1")})
	_, err = e.st.ResetUpTo(e.ctx, store.AnyUnsent, time.Now())
	e.must(err)
	r := e.record(a)
	if r.SentTo != "" || r.MaybeInAsanaSince == "" {
		t.Fatalf("after the reset %+v", r)
	}
	ds, _ := e.st.PendingDiscards(e.ctx)
	if len(ds) != 1 || ds[0].Reason != readmodel.DiscardReasonResetReturned || !ds[0].IsReset() {
		t.Fatalf("discards %+v", ds)
	}
	// it may be in Asana: not sent again until that is settled
	if _, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居"}, nil); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Fatalf("send while maybe in Asana: %v", err)
	}
	e.push(true)
	r = e.record(a)
	if r.SentTo != "8888" || r.MaybeInAsanaSince != "" {
		t.Fatalf("after the next push %+v", r)
	}
	if n := len(e.fake.named("送った")); n != 1 {
		t.Fatalf("made %d times", n)
	}
}

// The parent is made, its subtask refused: the subtask comes back, top-level (its parent
// is in Asana).
func TestDeskSendChildRejected(t *testing.T) {
	e := newSendEnv(t)
	e.fake.refuse["子"] = 403
	p := e.project("手元")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "親"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "子"})
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	e.push(true)
	if r := e.record(a); r.SentTo == "" || gid.IsLocal(r.SentTo) {
		t.Fatalf("parent %+v", r)
	}
	r := e.record(c)
	if r.SentTo != "" || r.ParentGID != "" || r.ProjectGID != p || r.SectionGID == "" {
		t.Fatalf("child %+v", r)
	}
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{ProjectGID: p})
	if len(ts) != 1 || ts[0].GID != c {
		t.Fatalf("the desk shows %+v", ts)
	}
	found := false
	for _, a := range e.activity(desk.ActionReturnRejected) {
		found = found || strings.Contains(a.Name, "親は Asana: 親")
	}
	if !found {
		t.Fatalf("activity %+v", e.activity(desk.ActionReturnRejected))
	}
}

// Comments: sent with the task, a refused one stays on the desk (in the memo task); not
// sent, they move to the memo task when the task is made.
func TestDeskSendComments(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		e := newSendEnv(t)
		e.fake.refuseComments = true
		a := e.task(desk.NewTask{Name: "コメント付き"})
		cg, err := e.desk().AddComment(e.ctx, a, "調べたこと")
		e.must(err)
		e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeComments: true})
		e.push(true)
		r := e.record(a)
		if r.SentTo == "" || gid.IsLocal(r.SentTo) {
			t.Fatalf("task %+v", r)
		}
		rows, err := e.st.DeskExport(e.ctx)
		e.must(err)
		var kept *readmodel.DeskCommentRow
		for i, c := range rows.Comments {
			if c.GID == cg {
				kept = &rows.Comments[i]
			}
		}
		if kept == nil || kept.SentTo != "" || kept.TaskGID == a {
			t.Fatalf("comment %+v", kept)
		}
		if m := e.record(kept.TaskGID); m.MemoFor != a || m.Name != desk.MemoName(i18n.Ja, "コメント付き") {
			t.Fatalf("memo %+v", m)
		}
	})
	t.Run("sent", func(t *testing.T) {
		e := newSendEnv(t)
		a := e.task(desk.NewTask{Name: "コメント付き"})
		cg, err := e.desk().AddComment(e.ctx, a, "**調べた**こと")
		e.must(err)
		e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeComments: true})
		e.push(true)
		rows, _ := e.st.DeskExport(e.ctx)
		for _, c := range rows.Comments {
			if c.GID == cg {
				t.Fatalf("a comment sent is still on the desk: %+v", c)
			}
		}
	})
	t.Run("not sent", func(t *testing.T) {
		e := newSendEnv(t)
		p := e.project("手元")
		a := e.task(desk.NewTask{ProjectGID: p, Name: "コメント付き"})
		for _, s := range []string{"1つめ", "2つめ"} {
			_, err := e.desk().AddComment(e.ctx, a, s)
			e.must(err)
		}
		out := e.send(app.DeskSendInput{GID: a, Project: "新居"})
		if len(out.KeptLocal) != 2 {
			t.Fatalf("%+v", out)
		}
		e.push(true)
		r := e.record(a)
		ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{ProjectGID: p})
		if len(ts) != 1 || ts[0].Name != desk.MemoName(i18n.Ja, "コメント付き") {
			t.Fatalf("the desk shows %+v", ts)
		}
		d, err := e.st.DeskTask(e.ctx, ts[0].GID)
		e.must(err)
		if len(d.Stories) != 2 || d.Notes != desk.MemoNotes(i18n.Ja, r.SentTo) || e.record(ts[0].GID).MemoFor != a {
			t.Fatalf("memo %+v", d)
		}
		rows, _ := e.st.DeskExport(e.ctx)
		if len(rows.Comments) != 2 {
			t.Fatalf("export %+v", rows.Comments)
		}
		// sent again: the first send, with the comments kept
		again := e.send(app.DeskSendInput{GID: a, Project: "新居"})
		if !again.Already || again.TaskGID != r.SentTo || len(again.KeptLocal) != 2 {
			t.Fatalf("again %+v", again)
		}
	})
}

// A checker that answers what it is told, counting the questions.
type fakeChecker struct {
	real    string
	several bool
	err     error
	asked   []readmodel.SentTaskQuery
}

func (c *fakeChecker) FindSentTask(_ context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	c.asked = append(c.asked, q)
	return readmodel.SentTask{GID: c.real, Several: c.several}, c.err
}

// Maybe in Asana: not found clears the mark; not known keeps it; a subtask waits for its
// parent.
func TestDeskSettleMaybe(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "親"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "子"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(a, sentLink{state: "maybe", since: since, target: `{"project":"p1","section":"s1"}`, values: `{"name":"親"}`})
	e.setSent(c, sentLink{state: "maybe", since: since, target: `{"parent_desk":"` + a + `"}`})

	unknown := &fakeChecker{err: errors.New("offline")}
	_, err := e.desk().Settle(e.ctx, unknown)
	e.must(err)
	if len(unknown.asked) != 1 || unknown.asked[0].Project != "p1" || unknown.asked[0].Name != "親" {
		t.Fatalf("asked %+v", unknown.asked)
	}
	if e.record(a).MaybeInAsanaSince == "" || e.record(c).MaybeInAsanaSince == "" {
		t.Fatal("cleared without knowing")
	}
	none := &fakeChecker{}
	_, err = e.desk().Settle(e.ctx, none)
	e.must(err)
	if e.record(a).MaybeInAsanaSince != "" || e.record(c).MaybeInAsanaSince != "" {
		t.Fatalf("not cleared: %+v %+v", e.record(a), e.record(c))
	}
	if len(none.asked) != 1 { // the subtask: its parent is not in Asana, nothing to ask
		t.Fatalf("asked %+v", none.asked)
	}
	// found: the parent becomes a mark; what was written after it came back goes to its memo
	e.sql(`UPDATE item_links SET state = 'maybe', since = ?, returned_at = '2000-01-01T00:00:00Z' WHERE kind = 'sent' AND src_id IN (?, ?)`, since, a, c)
	_, err = e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{NotesMD: ptr("戻ってから書いた")})
	e.must(err)
	found := &fakeChecker{real: "777"}
	_, err = e.desk().Settle(e.ctx, found)
	e.must(err)
	if r := e.record(a); r.SentTo != "777" || r.NotesMD != "" {
		t.Fatalf("parent %+v", r)
	}
	if len(found.asked) != 2 || found.asked[1].Parent != "777" {
		t.Fatalf("asked %+v", found.asked)
	}
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	var memo string
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, "親") {
			memo = x.GID
		}
	}
	if memo == "" {
		t.Fatalf("no memo: %+v", ts)
	}
	if d, _ := e.st.DeskTask(e.ctx, memo); !strings.Contains(d.Notes, "戻ってから書いた") {
		t.Fatalf("memo %+v", d)
	}
}

// Two desk tasks of one name that may be in Asana are checked in one settle, and Asana
// has one task of that name: it is the first one's only, not both's (Issue #118). The
// second is looked for with it taken, and the store refuses to settle a task as an Asana
// task another desk task is already sent as.
func TestDeskSettleMaybeSameNameTwice(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "同名"})
	b := e.task(desk.NewTask{Name: "同名"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(a, sentLink{state: "maybe", since: since, target: `{"project":"p1"}`})
	e.setSent(b, sentLink{state: "maybe", since: since, target: `{"project":"p1"}`})
	chk := &takenChecker{asana: []string{"777"}}
	_, err := e.desk().Settle(e.ctx, chk)
	e.must(err)
	ra, rb := e.record(a), e.record(b)
	if ra.SentTo != "777" || rb.SentTo == "777" {
		t.Fatalf("one Asana task taken as both: %+v %+v", ra, rb)
	}
	if rb.SentTo != "" || rb.MaybeInAsanaSince != "" {
		t.Fatalf("the second is not local again: %+v", rb)
	}

	// the store refuses too (another process settled one as it meanwhile)
	c := e.task(desk.NewTask{Name: "同名"})
	e.setSent(c, sentLink{state: "maybe", since: since, target: `{"project":"p1"}`})
	err = e.st.DeskSettleMaybe(e.ctx, c, readmodel.SentTask{GID: "777"}, desk.BySystem, time.Now())
	if !errors.Is(err, readmodel.ErrDeskSentTaken) {
		t.Fatalf("settled as another's Asana task: %v", err)
	}
	if r := e.record(c); r.SentTo != "" || r.MaybeInAsanaSince == "" {
		t.Fatalf("the mark is gone: %+v", r)
	}
	// and Settle leaves it for the next sync instead of failing
	_, err = e.desk().Settle(e.ctx, &fakeChecker{real: "777"})
	e.must(err)
	if r := e.record(c); r.SentTo != "" || r.MaybeInAsanaSince == "" {
		t.Fatalf("after settle: %+v", r)
	}
}

// A checker over Asana tasks of one name, as FindSentTask looks: the first not taken.
type takenChecker struct{ asana []string }

func (c *takenChecker) FindSentTask(_ context.Context, q readmodel.SentTaskQuery) (readmodel.SentTask, error) {
	for _, g := range c.asana {
		if !slices.Contains(q.Taken, g) {
			return readmodel.SentTask{GID: g}, nil
		}
	}
	return readmodel.SentTask{}, nil
}

// Maybe in Asana, but where it was to go is gone from Asana (a project, a parent task, a
// workspace deleted: listing it is 404): what was made there went with it, so the mark is
// cleared and the task can be sent again, instead of being refused for ever.
func TestDeskSettleMaybeWhereGone(t *testing.T) {
	e := newSendEnv(t)
	inProject := e.task(desk.NewTask{Name: "プロジェクトへ"})
	underParent := e.task(desk.NewTask{Name: "親の下へ"})
	mine := e.task(desk.NewTask{Name: "マイタスクへ"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for g, target := range map[string]string{
		inProject:   `{"project":"p9"}`,
		underParent: `{"parent":"555"}`,
		mine:        `{"my_tasks":true,"assignee":"me","workspace":"w9"}`,
	} {
		e.setSent(g, sentLink{state: "maybe", since: since, target: target})
	}
	e.fake.gone["p9"], e.fake.gone["555"], e.fake.gone["w9"] = true, true, true
	_, err := e.desk().Settle(e.ctx, e.syncer)
	e.must(err)
	for _, g := range []string{underParent, mine} {
		if r := e.record(g); r.MaybeInAsanaSince != "" || r.SentTo != "" {
			t.Fatalf("%s still waits: %+v", g, r)
		}
	}
	// Send looks for it first, finds where it was to go gone, and sends it
	out, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: inProject, MyTasks: true}, e.syncer)
	if err != nil || out.TaskGID == "" {
		t.Fatalf("send %+v %v", out, err)
	}
	if n := len(e.activity(desk.ActionMaybeCleared)); n != 3 {
		t.Fatalf("%d cleared", n)
	}
}

// Several tasks of its name made by the user since the send: the earliest is taken as
// what the send made (the check does not wait for ever), and the activity says so.
func TestDeskSettleMaybeSeveral(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "二度"})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(a, sentLink{state: "maybe", since: since, target: `{"project":"p1"}`})
	_, err := e.desk().Settle(e.ctx, &fakeChecker{real: "777", several: true})
	e.must(err)
	if r := e.record(a); r.SentTo != "777" || r.MaybeInAsanaSince != "" {
		t.Fatalf("%+v", r)
	}
	if n := len(e.activity(desk.ActionSentEarliest)); n != 1 {
		t.Fatalf("%d activity rows saying the earliest was taken", n)
	}
	if n := len(e.activity(desk.ActionSent)); n != 0 {
		t.Fatalf("%d plain sent rows besides", n)
	}
}

// --- 3.4: projects ---

func TestDeskSendProject(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("引っ越し")
	sec, err := e.desk().CreateSection(e.ctx, p, "手続き", model.Position{})
	e.must(err)
	e.task(desk.NewTask{ProjectGID: p, Name: "住所変更", SectionGID: sec})
	e.task(desk.NewTask{ProjectGID: p, Name: "荷造り"})
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	if out.ProjectGID == "" || len(out.Moved) != 2 || out.Progress != "2/2" {
		t.Fatalf("%+v", out)
	}
	e.push(true)
	ps, _ := e.st.DeskProjects(e.ctx)
	for _, x := range ps {
		if x.GID == p {
			t.Fatalf("the sent project is still listed: %+v", x)
		}
	}
	if len(e.fake.named("住所変更")) != 1 || e.fake.projectPosts != 1 {
		t.Fatalf("Asana has %d, %d posts", len(e.fake.named("住所変更")), e.fake.projectPosts)
	}
	// again: the sections are found by name, nothing is made again
	again, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	if again.ProjectGID != out.ProjectGID || len(again.Moved) != 0 || e.fake.projectPosts != 1 {
		t.Fatalf("again %+v", again)
	}
	if n := len(e.fake.secs[out.ProjectGID]); n != 2 { // Untitled section renamed 無題のセクション, 手続き
		t.Fatalf("sections %+v", e.fake.secs[out.ProjectGID])
	}
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, nil); err == nil {
		t.Fatal("sent offline")
	}
}

// A memo task in a local project (what stayed of a task sent from it before) is never
// sent: when the project is sent, it moves to 作業メモ, so that the sent project leaves
// the sidebar instead of staying there with a task nothing can be added beside.
func TestDeskSendProjectMovesMemos(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("引っ越し")
	a := e.task(desk.NewTask{ProjectGID: p, Name: "住所変更"})
	_, err := e.desk().AddComment(e.ctx, a, "手元に残すコメント")
	e.must(err)
	e.task(desk.NewTask{ProjectGID: p, Name: "荷造り"})
	e.send(app.DeskSendInput{GID: a, Project: "新居"}) // its comment stays, in its memo task
	e.push(true)
	var memo readmodel.DeskTaskRow
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, "住所変更") {
			memo = e.record(x.GID)
		}
	}
	if memo.ProjectGID != p {
		t.Fatalf("memo %+v", memo)
	}
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	if out.Progress != "2/2" { // 住所変更 sent before, 荷造り now
		t.Fatalf("%+v", out)
	}
	e.push(true)
	ps, _ := e.st.DeskProjects(e.ctx)
	for _, x := range ps {
		if x.GID == p {
			t.Fatalf("the sent project is still listed: %+v", x)
		}
	}
	def, err := e.st.DeskDefaultProject(e.ctx, desk.BySystem, time.Now())
	e.must(err)
	if r := e.record(memo.GID); r.ProjectGID != def || r.MemoFor != a || r.SentTo != "" {
		t.Fatalf("memo after the send %+v (作業メモ %s)", r, def)
	}
	if d, _ := e.st.DeskTask(e.ctx, memo.GID); len(d.Stories) == 0 {
		t.Fatalf("the memo's comment is lost: %+v", d)
	}
	// a task can be added to 作業メモ beside it
	e.task(desk.NewTask{Name: "次の作業"})
}

func TestDeskSendProjectAtOnce(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("同時")
	e.task(desk.NewTask{ProjectGID: p, Name: "1つ"})
	e.fake.release = make(chan struct{})
	errs := make(chan error, 2)
	d := e.uc.Desk(time.Now) // a clock both may read at once
	for range 2 {
		go func() {
			_, err := d.SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
			errs <- err
		}()
	}
	// one of them is waiting for Asana, the other is told it is in progress
	if err := <-errs; !errors.Is(err, app.ErrDeskProjectSending) {
		t.Fatalf("the second: %v", err)
	}
	close(e.fake.release)
	e.must(<-errs)
	if e.fake.projectPosts != 1 || e.opsOf("create_task") != 1 {
		t.Fatalf("%d projects made, %d creates", e.fake.projectPosts, e.opsOf("create_task"))
	}
}

func TestDeskSendProjectConnectionLost(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("切れる")
	e.task(desk.NewTask{ProjectGID: p, Name: "1つ"})
	e.fake.loseProject = true
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	if out.ProjectGID == "" || e.fake.projectPosts != 1 || out.Progress != "1/1" {
		t.Fatalf("%+v (%d posts)", out, e.fake.projectPosts)
	}

	// not made at all (502): looked for, not found, not made again until it was looked for
	// twice and ten minutes passed
	e2 := newSendEnv(t)
	q := e2.project("作れない")
	e2.fake.failProject = true
	if _, err := e2.desk().SendProject(e2.ctx, app.DeskSendProjectInput{GID: q}, e2.syncer); !errors.Is(err, app.ErrDeskProjectPending) {
		t.Fatalf("first: %v", err)
	}
	if _, err := e2.desk().SendProject(e2.ctx, app.DeskSendProjectInput{GID: q}, e2.syncer); !errors.Is(err, app.ErrDeskProjectPending) {
		t.Fatalf("second: %v", err)
	}
	if e2.fake.projectPosts != 1 {
		t.Fatalf("made again: %d", e2.fake.projectPosts)
	}
	e2.now = e2.now.Add(11 * time.Minute)
	e2.fake.failProject = false
	out, err = e2.desk().SendProject(e2.ctx, app.DeskSendProjectInput{GID: q}, e2.syncer)
	e2.must(err)
	if e2.fake.projectPosts != 2 || out.ProjectGID == "" {
		t.Fatalf("%+v (%d posts)", out, e2.fake.projectPosts)
	}
}

// --- 3.5: copying and moving ---

func TestDeskCopy(t *testing.T) {
	e := newSendEnv(t)
	e.sql(`UPDATE tasks SET html_notes = '<body><strong>大事</strong>なこと</body>', notes = '大事なこと' WHERE gid = 't1'`)
	e.sql(`INSERT INTO tasks(gid, workspace_gid, name, parent_gid, assignee_gid) VALUES('t1s', 'w1', '子', 't1', 'me')`)
	e.sql(`INSERT INTO task_tags(task_gid, tag_gid) VALUES('t1', 'tag1')`)
	e.sql(`INSERT INTO attachments(gid, parent_gid, name) VALUES('at1', 't1', 'a.png'), ('at2', 't1s', 'b.png')`)
	e.sql(`INSERT INTO stories(gid, task_gid, type, resource_subtype, text, html_text, created_by_name, created_at)
		VALUES('st1', 't1', 'comment', 'comment_added', '見た', '<body>見た</body>', '花子', '2026-11-30T01:02:03Z')`)
	out, err := e.desk().Copy(e.ctx, app.DeskCopyInput{GID: "t1", IncludeSubtasks: true, IncludeComments: true})
	e.must(err)
	want := "attachments: 2,assignee,tags"
	if strings.Join(out.Dropped, ",") != want || len(out.Tasks) != 2 || out.Comments != 1 || out.Removed {
		t.Fatalf("%+v", out)
	}
	d, err := e.st.DeskTask(e.ctx, out.TaskGID)
	e.must(err)
	if !strings.Contains(d.Notes, "**大事**なこと") || len(d.Subtasks) != 1 || len(d.Stories) != 1 ||
		!strings.HasPrefix(d.Stories[0].Text, "花子 (") || !strings.HasSuffix(d.Stories[0].Text, "見た") {
		t.Fatalf("%+v", d)
	}
	if mustProject(t, e.deskEnv, d.Memberships[0].ProjectGID).Name != desk.DefaultProjectName(i18n.Ja) {
		t.Fatalf("not in 作業メモ: %+v", d.Memberships)
	}
	e.noOutbox()
	if _, err := e.desk().Copy(e.ctx, app.DeskCopyInput{GID: out.TaskGID}); err == nil {
		t.Fatal("copied a local-only task")
	}
}

type failingFetch struct{ err error }

func (f failingFetch) FetchDetails(context.Context, string) error { return f.err }

func TestDeskMoveFromAsana(t *testing.T) {
	e := newSendEnv(t)
	whole := app.DeskCopyInput{GID: "t1", IncludeSubtasks: true, IncludeComments: true}
	if _, err := e.desk().MoveFromAsana(e.ctx, whole, nil); err == nil {
		t.Fatal("moved offline")
	}
	if _, err := e.desk().MoveFromAsana(e.ctx, whole, failingFetch{errors.New("502")}); err == nil {
		t.Fatal("moved without its details")
	}
	// the delete takes the subtasks and the comments from Asana: moving without them is refused,
	// in the application and in the store
	for _, in := range []app.DeskCopyInput{{GID: "t1", IncludeSubtasks: true}, {GID: "t1", IncludeComments: true}} {
		if _, err := e.desk().MoveFromAsana(e.ctx, in, e.syncer); !errors.Is(err, readmodel.ErrDeskMoveWhole) {
			t.Fatalf("moved %+v: %v", in, err)
		}
		if _, err := e.st.DeskCopyTask(e.ctx, readmodel.DeskCopy{TaskGID: "t1", IncludeSubtasks: in.IncludeSubtasks,
			IncludeComments: in.IncludeComments, RemoveFromAsana: true}, deskBy, e.now); !errors.Is(err, readmodel.ErrDeskMoveWhole) {
			t.Fatalf("the store moved %+v: %v", in, err)
		}
	}
	if ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{}); len(ts) != 0 {
		t.Fatalf("copied anyway: %+v", ts)
	}
	e.noOutbox()
	// online: fetched fresh (Asana has it), copied, its delete queued
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "t1", "name": "ソファを買う", "workspace": ref("w1"),
		"memberships": []any{map[string]any{"project": ref("p1"), "section": ref("s1")}}})
	out, err := e.desk().MoveFromAsana(e.ctx, whole, e.syncer)
	e.must(err)
	if !out.Removed || e.opsOf("delete_task") != 1 {
		t.Fatalf("%+v, %d deletes", out, e.opsOf("delete_task"))
	}
	if r := e.record(out.TaskGID); r.Name != "ソファを買う" {
		t.Fatalf("%+v", r)
	}
	// discarding the delete keeps the copy
	ops, _ := e.st.ListOps(e.ctx)
	e.must(e.st.DiscardOp(e.ctx, ops[0].ID))
	if r := e.record(out.TaskGID); r.Name != "ソファを買う" {
		t.Fatalf("%+v", r)
	}
}

// A task being sent from the desk (local:, not created in Asana yet) is still on the desk
// as the task it is sent from: copying or moving it would make a second one there (a
// move's delete also brings the first one back). Both are refused, naming that task; also
// when it is a subtask of what is copied.
func TestDeskCopyRefusesWhatIsBeingSent(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "上げ中"})
	e.task(desk.NewTask{ParentGID: a, Name: "上げ中の子"})
	sent := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true}) // offline: not pushed
	b := e.task(desk.NewTask{Name: "t1 の下へ"})
	under := e.send(app.DeskSendInput{GID: b, Parent: "t1"})
	refused := func(err error, desk string) {
		t.Helper()
		var se *readmodel.DeskCopySendingError
		if !errors.As(err, &se) || !errors.Is(err, readmodel.ErrDeskCopySending) || se.Desk != desk || !strings.Contains(err.Error(), desk) {
			t.Fatalf("not refused naming %s: %v", desk, err)
		}
	}
	whole := func(g string) app.DeskCopyInput {
		return app.DeskCopyInput{GID: g, IncludeSubtasks: true, IncludeComments: true}
	}
	_, err := e.desk().Copy(e.ctx, whole(sent.TaskGID))
	refused(err, a)
	_, err = e.desk().Copy(e.ctx, whole(sent.Moved[1].To))
	refused(err, sent.Moved[1].From)
	_, err = e.desk().MoveFromAsana(e.ctx, whole(sent.TaskGID), cacheOnlyFetch{})
	refused(err, a)
	_, err = e.desk().Copy(e.ctx, whole("t1")) // its subtask is b, being sent
	refused(err, b)
	if under.TaskGID == "" {
		t.Fatal("not sent")
	}
	// without its subtasks, t1 itself is copied
	_, err = e.desk().Copy(e.ctx, app.DeskCopyInput{GID: "t1"})
	e.must(err)
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	names := map[string]int{}
	for _, x := range ts {
		names[x.Name]++
	}
	if len(ts) != 4 || names["ソファを買う"] != 1 || names["上げ中"] != 1 || names["上げ中の子"] != 1 {
		t.Fatalf("on the desk: %v", names)
	}
	if e.opsOf("delete_task") != 0 {
		t.Fatal("a delete queued")
	}
}

// cacheOnlyFetch fetches nothing: what the cache has is moved.
type cacheOnlyFetch struct{}

func (cacheOnlyFetch) FetchDetails(context.Context, string) error { return nil }

// --- 2 章: a name on both sides ---

func TestDeskNameOnBothSides(t *testing.T) {
	e := newSendEnv(t)
	e.project("作業メモ") // Asana has 作業メモ 2024
	_, err := e.sections().Create(e.ctx, "作業メモ", "新しい", app.SectionPlace{})
	if !errors.Is(err, readmodel.ErrAmbiguous) || !strings.Contains(err.Error(), "(local only)") || !strings.Contains(err.Error(), "作業メモ 2024") {
		t.Fatalf("both: %v", err)
	}
	if _, _, err := e.projects().Update(e.ctx, "作業メモ", app.UpdateProjectInput{Notes: ptr("x")}); !errors.Is(err, readmodel.ErrAmbiguous) {
		t.Fatalf("update: %v", err)
	}
	e.noOutbox()
	// one side only: that one
	e.project("ブログ")
	g, err := gidOf(e.sections().Create(e.ctx, "ブログ", "下書き", app.SectionPlace{}))
	if err != nil || !gid.IsDesk(g) {
		t.Fatalf("local only: %s %v", g, err)
	}
	g, err = gidOf(e.sections().Create(e.ctx, "新居", "倉庫", app.SectionPlace{}))
	if err != nil || gid.IsDesk(g) {
		t.Fatalf("Asana only: %s %v", g, err)
	}
}

// Sent, the answer lost (502); the description and the due date are changed in the cache
// while it waits; the create is discarded (written back to the desk, maybe in Asana); the
// next sync finds it in Asana. Asana has what was sent, so what was written back stays on
// the desk, in its memo task.
func TestDeskSettleKeepsWhatWasWrittenBack(t *testing.T) {
	e := newSendEnv(t)
	e.fake.lose["書き戻す"] = true
	a := e.task(desk.NewTask{Name: "書き戻す", NotesMD: "上げた説明 A", DueOn: "2026-12-20"})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居"})
	e.push(true)
	e.must(e.tasks().UpdateHere(e.ctx, out.TaskGID, app.TaskUpdate{Notes: ptr("キャッシュで書いた説明 B"), Due: ptr("2026-12-24")}))
	ops, _ := e.st.ListOps(e.ctx)
	var create int64
	for _, op := range ops {
		if op.Kind == "create_task" && op.TaskGID == out.TaskGID {
			create = op.ID
		}
	}
	if create == 0 {
		t.Fatalf("no create: %+v", ops)
	}
	e.must(e.st.DiscardOp(e.ctx, create))
	if r := e.record(a); r.MaybeInAsanaSince == "" || !strings.Contains(r.NotesMD, "キャッシュで書いた説明 B") || r.DueOn != "2026-12-24" {
		t.Fatalf("back %+v", r)
	}
	delete(e.fake.lose, "書き戻す")
	e.push(true)
	r := e.record(a)
	if r.SentTo == "" || gid.IsLocal(r.SentTo) || r.MaybeInAsanaSince != "" {
		t.Fatalf("not found in Asana: %+v", r)
	}
	if n := len(e.fake.named("書き戻す")); n != 1 {
		t.Fatalf("made %d times", n)
	}
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	var memo string
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, "書き戻す") {
			memo = x.GID
		}
	}
	if memo == "" {
		t.Fatalf("no memo: %+v", ts)
	}
	d, _ := e.st.DeskTask(e.ctx, memo)
	for _, want := range []string{"キャッシュで書いた説明 B", "期日: 2026-12-24（Asana: 2026-12-20）"} {
		if !strings.Contains(d.Notes, want) {
			t.Fatalf("memo %q, want %q in it", d.Notes, want)
		}
	}

	// sent, came back unchanged, found: nothing to keep, no memo
	e.fake.lose["そのまま"] = true
	b := e.task(desk.NewTask{Name: "そのまま", NotesMD: "変えない"})
	out = e.send(app.DeskSendInput{GID: b, Project: "新居"})
	e.push(true)
	ops, _ = e.st.ListOps(e.ctx)
	for _, op := range ops {
		if op.Kind == "create_task" && op.TaskGID == out.TaskGID {
			e.must(e.st.DiscardOp(e.ctx, op.ID))
		}
	}
	delete(e.fake.lose, "そのまま")
	e.push(true)
	if r := e.record(b); r.SentTo == "" || gid.IsLocal(r.SentTo) {
		t.Fatalf("not found in Asana: %+v", r)
	}
	ts, _ = e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, "そのまま") {
			t.Fatalf("a memo with nothing to keep: %+v", x)
		}
	}
}

// Sent under an Asana task whose own create was still queued ("local:"): where it went is
// kept by the parent's Asana gid once that is known, so that the check for it still knows
// where to look after the mapping is gone; a parent never made in Asana settles it at once.
func TestDeskSendUnderAQueuedParent(t *testing.T) {
	e := newSendEnv(t)
	parent, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "Asana の親", Project: "新居"}))
	e.must(err)
	if !gid.IsLocal(parent) {
		t.Fatalf("setup: %s", parent)
	}
	e.fake.refuse["子に"] = 503
	a := e.task(desk.NewTask{Name: "子に"})
	out := e.send(app.DeskSendInput{GID: a, Parent: parent})
	e.push(true) // the parent is made; the child answered 503
	made := e.fake.named("Asana の親")
	if len(made) != 1 {
		t.Fatal("the parent was not made")
	}
	real := made[0]["gid"].(string)
	ops, _ := e.st.ListOps(e.ctx)
	for _, op := range ops {
		if op.Kind == "create_task" && op.TaskGID == out.TaskGID {
			e.must(e.st.DiscardOp(e.ctx, op.ID))
		}
	}
	r := e.record(a)
	if r.MaybeInAsanaSince == "" || strings.Contains(r.SendTarget, "local:") || !strings.Contains(r.SendTarget, real) {
		t.Fatalf("back %+v", r)
	}
	// Asana made it after all; the mappings go (pruned, or a reset): it is still looked
	// for under the parent, and found
	delete(e.fake.refuse, "子に")
	e.fake.tasks = append(e.fake.tasks, map[string]any{"gid": "8888", "name": "子に", "parent": ref(real),
		"created_at": time.Now().UTC().Format(time.RFC3339), "created_by": ref("me"), "workspace": ref("w1")})
	e.sql("DELETE FROM sync_state WHERE key LIKE 'gid:%'")
	e.push(true)
	if r := e.record(a); r.SentTo != "8888" || r.MaybeInAsanaSince != "" {
		t.Fatalf("not found under its parent: %+v", r)
	}

	// sent under a parent already made: recorded by its Asana gid from the start
	p2, err := gidOf(e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "もう一つの親", Project: "新居"}))
	e.must(err)
	b := e.task(desk.NewTask{Name: "後から"})
	e.push(true)
	e.send(app.DeskSendInput{GID: b, Parent: p2})
	if r := e.record(b); strings.Contains(r.SendTarget, "local:") {
		t.Fatalf("recorded under the local gid: %+v", r)
	}

	// maybe in Asana under a "local:" parent with no create queued and no mapping: that
	// parent was never made, so neither was it; it is not left waiting
	c := e.task(desk.NewTask{Name: "親が無い"})
	e.setSent(c, sentLink{state: "maybe", since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), target: `{"parent":"local:gone"}`})
	chk := &fakeChecker{err: errors.New("must not be asked")}
	_, err = e.desk().Settle(e.ctx, chk)
	e.must(err)
	if r := e.record(c); r.MaybeInAsanaSince != "" || len(chk.asked) != 0 {
		t.Fatalf("left waiting: %+v (asked %+v)", r, chk.asked)
	}
}

// A project a send may have made is looked for among the user's: a colleague's project of
// the same name made meanwhile is not taken for it, even when a reset forgot who the user
// is (Asana is asked).
func TestDeskSendProjectIgnoresOthersProjects(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("同じ名前")
	e.task(desk.NewTask{ProjectGID: p, Name: "中身"})
	e.fake.failProject = true
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer); !errors.Is(err, app.ErrDeskProjectPending) {
		t.Fatalf("first: %v", err)
	}
	e.fake.failProject = false
	e.fake.projs = append(e.fake.projs, map[string]any{"gid": "7777", "name": "同じ名前", "workspace": ref("w1"),
		"created_at": time.Now().UTC().Format(time.RFC3339), "owner": ref("a-colleague")})
	e.sql("DELETE FROM sync_state WHERE key = 'me_gid'")
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	if !errors.Is(err, app.ErrDeskProjectPending) || out.ProjectGID == "7777" {
		t.Fatalf("second: %+v %v (the colleague's project taken for ours?)", out, err)
	}
	if e.opsOf("create_task") != 0 {
		t.Fatal("tasks queued into the colleague's project")
	}
}

// The JSON columns of a desk task are decoded through termsafe: a control character kept
// as a \u escape in sent_values does not reach the memo task (nor a terminal).
func TestDeskSentValuesPassTermsafe(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "制御", DueOn: "2026-12-24"})
	e.setSent(a, sentLink{state: "maybe", since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), target: `{"project":"p1"}`,
		values: `{"name":"制御\u001b[31m","due_on":"2026-12-01\u0007"}`})
	_, err := e.desk().Settle(e.ctx, &fakeChecker{real: "555"})
	e.must(err)
	ts, _ := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	var memo string
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, "制御") {
			memo = x.GID
		}
	}
	if memo == "" {
		t.Fatalf("no memo: %+v", ts)
	}
	// as stored (the store's reads pass termsafe too, so look at the file itself)
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	var notes string
	e.must(db.QueryRowContext(e.ctx, "SELECT notes_md FROM desk_tasks WHERE gid = ?", memo).Scan(&notes))
	if strings.ContainsAny(notes, "\x1b\x07") || !strings.Contains(notes, "Asana: 2026-12-01") {
		t.Fatalf("memo %q", notes)
	}
}

// The sections of a local project sent to Asana are made by one call at a time: while
// another holds the right (another process sending it too), nothing is made; once it lets
// go, or its hold is old (its process gone), they are made, the section Asana made with the
// project named as the first local one.
func TestDeskSendProjectSectionsOnce(t *testing.T) {
	e := newSendEnv(t)
	p := e.project("区切り")
	sec, err := e.desk().CreateSection(e.ctx, p, "手続き", model.Position{})
	e.must(err)
	e.task(desk.NewTask{ProjectGID: p, Name: "届け出", SectionGID: sec})
	// created in Asana (by this call or another), its sections not made yet
	e.fake.projs = append(e.fake.projs, map[string]any{"gid": "p9", "name": "区切り", "workspace": ref("w1")})
	e.fake.secs["p9"] = []map[string]any{{"gid": "s9", "name": "Untitled section"}}
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p9", Name: "区切り", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	_, err = e.st.DeskClaimProjectSend(e.ctx, p, deskBy, e.now)
	e.must(err)
	e.must(e.st.DeskProjectSent(e.ctx, p, "p9", deskBy, e.now))

	token, ok, err := e.st.DeskClaimProjectSections(e.ctx, p, "mcp:other", time.Now())
	e.must(err)
	if !ok {
		t.Fatal("the other process could not take the right")
	}
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer); !errors.Is(err, app.ErrDeskProjectSending) {
		t.Fatalf("while the other makes them: %v", err)
	}
	if len(e.fake.secs["p9"]) != 1 || e.opsOf("create_task") != 0 {
		t.Fatalf("made anyway: %+v", e.fake.secs["p9"])
	}
	e.must(e.st.DeskProjectSectionsDone(e.ctx, p, token, "mcp:other", time.Now()))
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer)
	e.must(err)
	var names []string
	for _, s := range e.fake.secs["p9"] {
		names = append(names, s["name"].(string))
	}
	if strings.Join(names, ",") != desk.FirstSectionName(i18n.Ja)+",手続き" || out.Progress != "1/1" {
		t.Fatalf("sections %v, %+v", names, out)
	}
	// a hold left by a process that is gone is taken over after a while
	_, ok, err = e.st.DeskClaimProjectSections(e.ctx, p, "mcp:other", time.Now())
	e.must(err)
	if !ok {
		t.Fatal("not let go")
	}
	e.sql("UPDATE item_links SET since = ? WHERE kind = 'sent' AND src_id = ?", time.Now().Add(-desk.ProjectSectionsHold-time.Minute).UTC().Format(time.RFC3339Nano), p)
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, e.syncer); err != nil {
		t.Fatalf("an old hold: %v", err)
	}
	if len(e.fake.secs["p9"]) != 2 {
		t.Fatalf("made again: %+v", e.fake.secs["p9"])
	}
}

// Only a subtask may be in Asana (its parent is not): sending the parent settles it first
// and then sends both, rather than refusing until some later sync.
func TestDeskSendSettlesASubtaskFirst(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "親だけ"})
	c := e.task(desk.NewTask{ParentGID: a, Name: "印のある子"})
	e.setSent(c, sentLink{state: "maybe", since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), target: `{"parent_desk":"` + a + `"}`})
	out := e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeSubtasks: true})
	if len(out.Moved) != 2 {
		t.Fatalf("%+v", out)
	}
	if r := e.record(c); r.MaybeInAsanaSince != "" || !gid.IsLocal(r.SentTo) {
		t.Fatalf("subtask %+v", r)
	}
	// offline (no check): refused as before
	b := e.task(desk.NewTask{Name: "親2"})
	d := e.task(desk.NewTask{ParentGID: b, Name: "子2"})
	e.setSent(d, sentLink{state: "maybe", since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), target: `{"parent_desk":"` + b + `"}`})
	if _, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: b, Project: "新居", IncludeSubtasks: true}, nil); !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
		t.Fatalf("offline: %v", err)
	}
}

// A comment sent (answered 502, so Asana may have added it) and then discarded comes back
// to the desk marked: sending its task again (here its memo task) keeps it on the desk
// rather than adding it a second time.
func TestDeskCommentMaybeInAsanaIsNotSentAgain(t *testing.T) {
	e := newSendEnv(t)
	e.fake.commentStatus = 502
	a := e.task(desk.NewTask{Name: "コメントが消える"})
	cg, err := e.desk().AddComment(e.ctx, a, "送ったかもしれない")
	e.must(err)
	e.send(app.DeskSendInput{GID: a, Project: "新居", IncludeComments: true})
	e.push(true)
	if r := e.record(a); r.SentTo == "" || gid.IsLocal(r.SentTo) {
		t.Fatalf("task %+v", r)
	}
	ops, _ := e.st.ListOps(e.ctx)
	var add int64
	for _, op := range ops {
		if op.Kind == "add_comment" {
			add = op.ID
		}
	}
	if add == 0 {
		t.Fatalf("no add_comment left: %+v", ops)
	}
	e.must(e.st.DiscardOp(e.ctx, add))
	rows, err := e.st.DeskExport(e.ctx)
	e.must(err)
	var kept *readmodel.DeskCommentRow
	for i, c := range rows.Comments {
		if c.GID == cg {
			kept = &rows.Comments[i]
		}
	}
	if kept == nil || kept.SentTo != "" || kept.MaybeInAsanaSince == "" {
		t.Fatalf("comment %+v", kept)
	}
	e.fake.commentStatus = 0
	out := e.send(app.DeskSendInput{GID: kept.TaskGID, Project: "新居", IncludeComments: true})
	if !slices.Contains(out.KeptLocal, cg) || e.opsOf("add_comment") != 0 {
		t.Fatalf("sent again: %+v (%d add_comment)", out, e.opsOf("add_comment"))
	}
	// a comment refused for sure (400 at its first try) is not marked: it can be sent again
	e2 := newSendEnv(t)
	e2.fake.refuseComments = true
	b := e2.task(desk.NewTask{Name: "断られた"})
	cg2, err := e2.desk().AddComment(e2.ctx, b, "断られた")
	e2.must(err)
	e2.send(app.DeskSendInput{GID: b, Project: "新居", IncludeComments: true})
	e2.push(true)
	rows, _ = e2.st.DeskExport(e2.ctx)
	for _, c := range rows.Comments {
		if c.GID == cg2 && c.MaybeInAsanaSince != "" {
			t.Fatalf("a refused comment marked: %+v", c)
		}
	}
}
