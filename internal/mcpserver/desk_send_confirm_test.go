package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// send_to_asana with the confirm of its dry run sends only what the dry run told (Issue
// #442): a task changed in between is refused, nothing sent, until it is shown again.

const sendChanged = "it changed after it was checked"

func TestSendToAsanaConfirmChangedTask(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAsEn(t, s, "test")
	var top, sub WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "家具を選ぶ", "local_only": true, "notes": "下書き"}, &top)
	mustCall(t, cs, "create_task", map[string]any{"name": "寸法を測る", "parent": top.TaskGID}, &sub)
	args := func(more ...any) map[string]any {
		m := map[string]any{"gid": top.TaskGID, "project": "新居"}
		for i := 0; i+1 < len(more); i += 2 {
			m[more[i].(string)] = more[i+1]
		}
		return m
	}
	dryRun := func(a map[string]any) string {
		t.Helper()
		var dry SendToAsanaOutput
		a["dry_run"] = true
		mustCall(t, cs, "send_to_asana", a, &dry)
		delete(a, "dry_run")
		if len(dry.Confirm) != confirmLen || !strings.Contains(dry.Note, "this confirm") {
			t.Fatalf("dry run = %+v, want a confirm and a note telling to send with it", dry)
		}
		return dry.Confirm
	}
	refused := func(a map[string]any, part string) {
		t.Helper()
		before := len(fake.requests())
		wantError(t, cs, "send_to_asana", a, part)
		if got := fake.requests(); len(got) != before {
			t.Errorf("%v: refused, but Asana was asked: %v", a, got[before:])
		}
		if ops, err := st.PendingOps(context.Background()); err != nil || len(ops) != 0 {
			t.Errorf("%v: refused, but queued %+v (%v)", a, ops, err)
		}
	}

	// the notes of the task, then the name of its subtask, rewritten after the dry run
	tok := dryRun(args())
	mustCall(t, cs, "update_task", map[string]any{"gid": top.TaskGID, "notes": "見せていない文"}, nil)
	refused(args("confirm", tok), sendChanged)
	tok = dryRun(args())
	mustCall(t, cs, "update_task", map[string]any{"gid": sub.TaskGID, "name": "見せていない名前"}, nil)
	refused(args("confirm", tok), sendChanged)

	// a comment written after the dry run: refused only when the comments are sent
	withComments := args("include_comments", true)
	tok = dryRun(withComments)
	mustCall(t, cs, "add_comment", map[string]any{"gid": top.TaskGID, "text": "見せていないコメント"}, nil)
	withComments["confirm"] = tok
	refused(withComments, sendChanged)

	// a confirm is of its own dry run: other arguments, another task, a dry run, a text
	// never given, and one of 10 minutes ago are refused
	const notThis = "this confirm does not let the send through"
	tok = dryRun(args())
	refused(args("confirm", tok, "include_comments", true), notThis)
	refused(args("confirm", tok, "with_subtask_fields", true), notThis)
	refused(args("confirm", tok, "include_subtasks", false), notThis)
	refused(map[string]any{"gid": top.TaskGID, "my_tasks": true, "confirm": tok}, notThis)
	refused(map[string]any{"gid": sub.TaskGID, "project": "新居", "confirm": tok}, notThis)
	refused(args("confirm", strings.Repeat("a", confirmLen)), notThis)
	refused(args("confirm", tok, "dry_run", true), "not for a dry run")
	now := time.Now()
	s.Now = func() time.Time { return now.Add(app.GitHubDryRunTTL + time.Second) }
	refused(args("confirm", tok), notThis)
	s.Now = time.Now

	// as it was told: sent (include_subtasks: true is what leaving it out means), and
	// the same call again is the first send
	tok = dryRun(args())
	var out, again SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", args("confirm", tok, "include_subtasks", true), &out)
	if !out.Sent || !gid.IsServer(out.TaskGID) || len(out.Moved) != 2 {
		t.Fatalf("send = %+v", out)
	}
	mustCall(t, cs, "send_to_asana", args("confirm", tok), &again)
	if !strings.HasPrefix(again.Note, "already sent") || again.TaskGID != out.TaskGID {
		t.Errorf("second send = %+v, want the first one's task with \"already sent\"", again)
	}
}

// A local project's send with the confirm of its dry run: a task added to it, or one of
// its tasks rewritten, after the dry run refuses it before the project is made in Asana.
func TestSendToAsanaConfirmChangedProject(t *testing.T) {
	st := seed(t)
	fa := fakeasana.New(t)
	fa.Me("me", "Me")
	s := deskServer(t, st)
	s.Remote = remoteFor(func(context.Context) (*sync.Syncer, error) {
		api := asana.NewClient(fa.Client())
		api.BaseURL = fa.URL
		return &sync.Syncer{API: api, Store: st, RichText: richtext.Converter{}}, nil
	}, nil)
	cs := connectAsEn(t, s, "test")
	var p ProjectWriteOutput
	var w WriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "引っ越しの下書き", "local_only": true}, &p)
	mustCall(t, cs, "create_task", map[string]any{"name": "見せたタスク", "local_only": true, "project": p.ProjectGID}, &w)
	dryRun := func() string {
		t.Helper()
		var dry SendToAsanaOutput
		mustCall(t, cs, "send_to_asana", map[string]any{"gid": p.ProjectGID, "dry_run": true}, &dry)
		if len(dry.Confirm) != confirmLen || dry.DryRun == nil || !strings.Contains(dry.Note, "this confirm") {
			t.Fatalf("dry run = %+v, want a confirm and a note telling to send with it", dry)
		}
		return dry.Confirm
	}
	refused := func(a map[string]any, part string) {
		t.Helper()
		before := len(fa.Requests())
		wantError(t, cs, "send_to_asana", a, part)
		if n := len(fa.Requests()) - before; n != 0 {
			t.Errorf("%v: refused, but Asana was asked %d time(s)", a, n)
		}
	}
	tok := dryRun()
	mustCall(t, cs, "update_task", map[string]any{"gid": w.TaskGID, "notes": "見せていない文"}, nil)
	refused(map[string]any{"gid": p.ProjectGID, "confirm": tok}, sendChanged)
	tok = dryRun()
	mustCall(t, cs, "create_task", map[string]any{"name": "見せていないタスク", "local_only": true, "project": p.ProjectGID}, nil)
	refused(map[string]any{"gid": p.ProjectGID, "confirm": tok}, sendChanged)
	// other arguments than the dry run's, and a task's confirm for the project
	tok = dryRun()
	refused(map[string]any{"gid": p.ProjectGID, "confirm": tok, "include_comments": true}, "this confirm does not let the send through")
	var lone WriteOutput
	var dry SendToAsanaOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "別のタスク", "local_only": true}, &lone)
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": lone.TaskGID, "project": "新居", "dry_run": true}, &dry)
	refused(map[string]any{"gid": p.ProjectGID, "confirm": dry.Confirm}, "this confirm does not let the send through")
}

// What a confirm keeps of the arguments is a hash: an argument of megabytes passed to a
// dry run stays in no table (maxConfirms bounds how many, this how much each).
func TestSendToAsanaConfirmKeepsNoArguments(t *testing.T) {
	a := SendToAsanaInput{GID: "desk:0000000000000001", Team: strings.Repeat("x", 1<<20)}
	if n := len(asanaArgs(a)); n != 64 {
		t.Fatalf("asanaArgs is %d characters, want a SHA-256", n)
	}
	yes, no := true, false
	same := func(x, y SendToAsanaInput) bool { return asanaArgs(x) == asanaArgs(y) }
	b := a
	b.IncludeSubtasks, b.DryRun, b.Confirm = &yes, true, "c"
	if !same(a, b) {
		t.Error("include_subtasks: true, dry_run and confirm make other arguments of the same send")
	}
	for what, change := range map[string]func(*SendToAsanaInput){
		"gid": func(x *SendToAsanaInput) { x.GID = "desk:0000000000000002" }, "project": func(x *SendToAsanaInput) { x.Project = "p" },
		"section": func(x *SendToAsanaInput) { x.Section = "s" }, "parent": func(x *SendToAsanaInput) { x.Parent = "t" },
		"my_tasks": func(x *SendToAsanaInput) { x.MyTasks = true }, "team": func(x *SendToAsanaInput) { x.Team = "t" },
		"include_subtasks":    func(x *SendToAsanaInput) { x.IncludeSubtasks = &no },
		"include_comments":    func(x *SendToAsanaInput) { x.IncludeComments = true },
		"include_links":       func(x *SendToAsanaInput) { x.IncludeLinks = true },
		"with_subtask_fields": func(x *SendToAsanaInput) { x.WithSubtaskFields = true },
	} {
		c := a
		change(&c)
		if same(a, c) {
			t.Errorf("%s: another value is the same send", what)
		}
	}
}
