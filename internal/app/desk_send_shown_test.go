package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/store"
)

// A send given what its confirmation showed (DeskSendInput.Shown) sends that, or nothing.

// shown is the dry run of in, with its Shown put in in.
func (e *sendEnv) shown(in app.DeskSendInput) app.DeskSendInput {
	e.t.Helper()
	dry := in
	dry.DryRun = true
	out, err := e.desk().Send(e.ctx, dry, nil)
	e.must(err)
	in.Shown = out.DryRun.Shown
	return in
}

// refused checks that in is refused as changed, with nothing queued, and goes once shown
// again.
func (e *sendEnv) refused(what string, in app.DeskSendInput) {
	e.t.Helper()
	if _, err := e.desk().Send(e.ctx, in, e.syncer); !errors.Is(err, app.ErrDeskSendChanged) {
		e.t.Errorf("%s changed: %v, want ErrDeskSendChanged", what, err)
	}
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) != 0 || e.record(in.GID).SentTo != "" {
		e.t.Errorf("%s changed: %d queued", what, len(ops))
	}
	if _, err := e.desk().Send(e.ctx, e.shown(in), e.syncer); err != nil {
		e.t.Errorf("%s: shown again: %v", what, err)
	}
}

// Each change of a task there is: what is sent stops the send, the rest does not.
func TestSendShownTaskChanges(t *testing.T) {
	str := func(s string) *string { return &s }
	yes := true
	type change struct {
		c    func(e *sendEnv, sub, other string) desk.TaskChanges
		stop bool
	}
	set := func(c desk.TaskChanges) func(*sendEnv, string, string) desk.TaskChanges {
		return func(*sendEnv, string, string) desk.TaskChanges { return c }
	}
	changes := map[string]change{
		"Name":      {set(desk.TaskChanges{Name: str("別の名前")}), true},
		"NotesMD":   {set(desk.TaskChanges{NotesMD: str("別の本文")}), true},
		"DueOn":     {set(desk.TaskChanges{DueOn: str("2026-12-24")}), true},
		"StartOn":   {set(desk.TaskChanges{StartOn: str("2026-12-10")}), true},
		"Completed": {set(desk.TaskChanges{Completed: &yes}), true},
		"Subtype":   {set(desk.TaskChanges{Subtype: str(desk.SubtypeMilestone)}), true},
		"Assignee":  {set(desk.TaskChanges{Assignee: str("agent")}), false},
		"AddDeps": {func(_ *sendEnv, sub, _ string) desk.TaskChanges {
			return desk.TaskChanges{AddDeps: []string{sub}}
		}, true},
		"AddDependents": {func(_ *sendEnv, _, other string) desk.TaskChanges { // (one side stays on the desk)
			return desk.TaskChanges{AddDependents: []string{other}}
		}, false},
		"RemoveDeps":       {nil, true}, // (as AddDeps)
		"RemoveDependents": {nil, true},
		"ReadChangedAt":    {nil, false}, // (not a value)
	}
	for i, typ := 0, reflect.TypeFor[desk.TaskChanges](); i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		c, known := changes[name]
		if !known {
			t.Errorf("TaskChanges.%s: does it change what is sent? Say so here", name)
		}
		if c.c == nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			e := newSendEnv(t)
			p := e.project("実験")
			g := e.task(desk.NewTask{ProjectGID: p, Name: "調べる", NotesMD: "本文", DueOn: "2026-12-20"})
			sub := e.task(desk.NewTask{ParentGID: g, Name: "子"})
			other := e.task(desk.NewTask{ProjectGID: p, Name: "ほか"})
			in := e.shown(app.DeskSendInput{GID: g, Project: "p1", IncludeSubtasks: true})
			_, err := e.desk().UpdateTask(e.ctx, g, c.c(e, sub, other))
			e.must(err)
			if c.stop {
				e.refused(name, in)
			} else if _, err := e.desk().Send(e.ctx, in, e.syncer); err != nil {
				t.Errorf("%s stopped the send: %v", name, err)
			}
		})
	}
}

// Nothing changed: the send goes, a moment later, with whatever answer.
func TestSendShownUnchangedGoes(t *testing.T) {
	for _, in := range []app.DeskSendInput{{}, {IncludeComments: true}, {WithSubtaskFields: true}, {IncludeComments: true, WithSubtaskFields: true}} {
		e := fieldSendEnv(t)
		g := e.placedTask("棚")
		e.must(e.setFields(g, map[string]any{"優先度": "高", "見積もり": 2.0}, false))
		sub := e.task(desk.NewTask{ParentGID: g, Name: "測る"})
		e.must(e.setFields(sub, map[string]any{"優先度": "低"}, false))
		_, err := e.desk().AddComment(e.ctx, g, "コメント")
		e.must(err)
		in.GID = g
		if _, err := e.desk().Send(e.ctx, e.shown(in), e.syncer); err != nil {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

// The local values of the custom fields: the subtasks' count only when they are sent.
func TestSendShownFieldChanged(t *testing.T) {
	for _, c := range []struct{ sub, with, stop bool }{{false, false, true}, {true, false, false}, {true, true, true}} {
		e := fieldSendEnv(t)
		g := e.placedTask("棚")
		sub := e.task(desk.NewTask{ParentGID: g, Name: "測る"})
		e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
		e.must(e.setFields(sub, map[string]any{"優先度": "高"}, false))
		in := e.shown(app.DeskSendInput{GID: g, WithSubtaskFields: c.with})
		of := g
		if c.sub {
			of = sub
		}
		e.must(e.setFields(of, map[string]any{"優先度": "低"}, false))
		if c.stop {
			e.refused("a field", in)
		} else if _, err := e.desk().Send(e.ctx, in, e.syncer); err != nil {
			t.Errorf("a value that is not sent stopped the send: %v", err)
		}
	}
}

// A placed task moved since goes nowhere: it was shown going to where it was, whether it
// is moved before the send or while it is on its way.
func TestSendShownPlaceMoved(t *testing.T) {
	for _, during := range []bool{false, true} {
		e := newSendEnv(t)
		g := e.placedTask("棚")
		in := e.shown(app.DeskSendInput{GID: g})
		move := func(int) { e.must(e.st.DeskMoveTask(e.ctx, g, "", "s2", store.Position{}, "mcp:agent", e.now)) }
		d := e.desk()
		if during {
			d.Store = &movingStore{Store: e.st, times: 1, move: move}
		} else {
			move(0)
		}
		if _, err := d.Send(e.ctx, in, e.syncer); !errors.Is(err, app.ErrDeskSendChanged) {
			t.Errorf("during=%v: %v, want ErrDeskSendChanged", during, err)
		}
		if n := e.opsOf("create_task"); n != 0 {
			t.Errorf("during=%v: %d queued", during, n)
		}
	}
}

// --- a project ---

// midStore runs made once the project is made in Asana, before that is recorded, and read
// once its tasks to send are read (once each).
type midStore struct {
	*store.Store
	made, read func()
}

func once(f *func()) {
	if g := *f; g != nil {
		*f = nil
		g()
	}
}

func (m *midStore) DeskProjectSentWith(ctx context.Context, g, real string, keep bool, by string, now time.Time) error {
	once(&m.made)
	return m.Store.DeskProjectSentWith(ctx, g, real, keep, by, now)
}

func (m *midStore) DeskClaimProjectSections(ctx context.Context, g, by string, now time.Time) (string, bool, error) {
	once(&m.read)
	return m.Store.DeskClaimProjectSections(ctx, g, by, now)
}

// shownProject makes a project of two tasks, a section and a reference, and gives the
// input of its send as it is shown.
func (e *sendEnv) shownProject() (in app.DeskSendProjectInput, a, b string) {
	e.t.Helper()
	e.must(e.st.UpsertTasks(e.ctx, []model.Task{{GID: "1301", Name: "参照", Workspace: &model.Ref{GID: "w1"}},
		{GID: "1302", Name: "参照 2", Workspace: &model.Ref{GID: "w1"}}}))
	p := e.project("引っ越し")
	a = e.task(desk.NewTask{ProjectGID: p, Name: "荷造り"})
	b = e.task(desk.NewTask{ProjectGID: p, Name: "掃除"})
	_, err := e.desk().AddComment(e.ctx, a, "コメント")
	e.must(err)
	_, err = e.st.DeskLink(e.ctx, []string{"1301"}, p, "", desk.ByTUI, e.now)
	e.must(err)
	return e.showProject(app.DeskSendProjectInput{GID: p}), a, b
}

func (e *sendEnv) showProject(in app.DeskSendProjectInput) app.DeskSendProjectInput {
	e.t.Helper()
	pv, err := e.desk().PreviewProjectSend(e.ctx, in.GID)
	e.must(err)
	in.Shown = pv.Shown
	return in
}

func TestSendProjectShown(t *testing.T) {
	name := "別の名前"
	for what, c := range map[string]struct {
		change          func(e *sendEnv, p, a, b string)
		comments, links bool
		stop            bool
	}{
		"nothing": {change: func(*sendEnv, string, string, string) {}, comments: true, links: true},
		"its name": {change: func(e *sendEnv, p, _, _ string) {
			e.must(e.desk().UpdateProject(e.ctx, p, desk.ProjectChanges{Name: &name}))
		}, stop: true},
		"a new task":  {change: func(e *sendEnv, p, _, _ string) { e.task(desk.NewTask{ProjectGID: p, Name: "足した"}) }, stop: true},
		"a subtask":   {change: func(e *sendEnv, _, a, _ string) { e.task(desk.NewTask{ParentGID: a, Name: "足した"}) }, stop: true},
		"a task gone": {change: func(e *sendEnv, _, a, _ string) { _, err := e.desk().DeleteTask(e.ctx, a); e.must(err) }, stop: true},
		"a section": {change: func(e *sendEnv, p, _, _ string) {
			_, err := e.desk().CreateSection(e.ctx, p, "足した", model.Position{})
			e.must(err)
		}, stop: true},
		"a dependency": {change: func(e *sendEnv, _, a, b string) {
			_, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{AddDeps: []string{b}})
			e.must(err)
		}, stop: true},
		"a comment that stays": {change: addComment},
		"a comment that goes":  {change: addComment, comments: true, stop: true},
		"a reference not sent": {change: addLink},
		"a reference sent":     {change: addLink, links: true, stop: true},
	} {
		t.Run(what, func(t *testing.T) {
			e := newSendEnv(t)
			in, a, b := e.shownProject()
			in.IncludeComments, in.IncludeLinks = c.comments, c.links
			c.change(e, in.GID, a, b)
			out, err := e.desk().SendProject(e.ctx, in, e.syncer)
			if !c.stop {
				e.must(err)
				return
			}
			if !errors.Is(err, app.ErrDeskSendChanged) || out.ProjectGID != "" || e.opsOf("create_task") != 0 {
				t.Fatalf("%v, %+v, want ErrDeskSendChanged and nothing made", err, out)
			}
			for _, r := range e.srv.Requests() {
				if r.Method != "GET" {
					t.Errorf("Asana got %s %s", r.Method, r.Path)
				}
			}
			if _, err := e.desk().SendProject(e.ctx, e.showProject(in), e.syncer); err != nil {
				t.Errorf("shown again: %v", err)
			}
		})
	}
}

func addComment(e *sendEnv, _, a, _ string) {
	_, err := e.desk().AddComment(e.ctx, a, "あとから")
	e.must(err)
}

func addLink(e *sendEnv, p, _, _ string) {
	_, err := e.st.DeskLink(e.ctx, []string{"1302"}, p, "", desk.ByTUI, e.now)
	e.must(err)
}

// What changes once the project is made in Asana is left on the desk, and told; the next
// send, shown, goes on with it.
func TestSendProjectShownChangedOnItsWay(t *testing.T) {
	notes := "あとから足した本文"
	for what, set := range map[string]func(e *sendEnv, m *midStore, p, a string){
		"a task": func(e *sendEnv, m *midStore, _, a string) {
			m.read = func() { _, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{NotesMD: &notes}); e.must(err) }
		},
		"a comment": func(e *sendEnv, m *midStore, _, a string) { m.read = func() { addComment(e, "", a, "") } },
	} {
		t.Run(what, func(t *testing.T) {
			e := newSendEnv(t)
			in, a, b := e.shownProject()
			in.IncludeComments = true
			m := &midStore{Store: e.st}
			set(e, m, in.GID, a)
			d := e.desk()
			d.Store = m
			out, err := d.SendProject(e.ctx, in, e.syncer)
			if !errors.Is(err, app.ErrDeskSendLeft) || out.ProjectGID == "" || out.Progress != "1/2" {
				t.Fatalf("%v, %+v", err, out)
			}
			if e.record(a).SentTo != "" || e.record(b).SentTo == "" {
				t.Errorf("sent: %q %q, want only the one as shown", e.record(a).SentTo, e.record(b).SentTo)
			}
			out, err = e.desk().SendProject(e.ctx, e.showProject(in), e.syncer)
			if err != nil || out.Progress != "2/2" {
				t.Errorf("again: %v, %+v", err, out)
			}
		})
	}
}

// Nor is anything of the project itself: a dependency made since stays, and nothing else
// of it can change.
func TestSendProjectShownFixedOnItsWay(t *testing.T) {
	e := newSendEnv(t)
	in, a, b := e.shownProject()
	in.IncludeLinks = true
	d := e.desk()
	d.Store = &midStore{Store: e.st, read: func() {
		_, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{AddDeps: []string{b}})
		e.must(err)
	}}
	out, err := d.SendProject(e.ctx, in, e.syncer)
	e.must(err)
	if len(out.LinksAdded) != 1 || len(out.DependenciesSent) != 0 || e.opsOf("add_dependency") != 0 {
		t.Errorf("a dependency made since was sent: %+v", out)
	}

	// the desk itself refuses to change these of a project being sent (SendProject compares
	// them only as the send starts)
	name := "社外秘"
	for _, sent := range []bool{false, true} {
		e = newSendEnv(t)
		in, a, _ = e.shownProject()
		in.IncludeLinks = true
		tried := false
		change := func() {
			tried = true
			_, link := e.st.DeskLink(e.ctx, []string{"1302"}, in.GID, "", desk.ByTUI, e.now)
			_, section := e.desk().CreateSection(e.ctx, in.GID, name, model.Position{})
			_, task := e.desk().CreateTask(e.ctx, desk.NewTask{ProjectGID: in.GID, Name: name})
			for what, err := range map[string]error{"a reference": link, "a section": section, "a task": task,
				"a section's name": e.desk().RenameSection(e.ctx, e.record(a).SectionGID, name),
				"its name":         e.desk().UpdateProject(e.ctx, in.GID, desk.ProjectChanges{Name: &name})} {
				if err == nil {
					t.Errorf("sent=%v: %s changed while the project is being sent", sent, what)
				}
			}
		}
		m := &midStore{Store: e.st, made: change}
		if sent {
			m = &midStore{Store: e.st, read: change}
		}
		d = e.desk()
		d.Store = m
		out, err = d.SendProject(e.ctx, in, e.syncer)
		if err != nil || !tried || out.Progress != "2/2" || len(out.LinksAdded) != 1 {
			t.Errorf("sent=%v: %v, %+v", sent, err, out)
		}
	}
}
