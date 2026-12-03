package app_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on Issue #157.

func (e *sendEnv) creates() []store.Op {
	e.t.Helper()
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	var out []store.Op
	for _, op := range ops {
		if string(op.Kind) == "create_task" {
			out = append(out, op)
		}
	}
	return out
}

func (e *deskEnv) count(q string, args ...any) int {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.path)
	e.must(err)
	defer db.Close()
	var n int
	e.must(db.QueryRowContext(e.ctx, q, args...).Scan(&n))
	return n
}

// A placed subtask moved to hang on another Asana task goes under that one.
func TestAttack157PlacedSubtaskReparentedMeanwhile(t *testing.T) {
	e := newSendEnv(t)
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "再現する", ParentGID: "t1"})
	e.must(err)
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskSetParent(e.ctx, sub, "a1", store.Position{}, "mcp:agent", e.now))
	}}
	_, err = d.Send(e.ctx, app.DeskSendInput{GID: sub}, e.syncer)
	e.must(err)
	cs := e.creates()
	if len(cs) != 1 || cs[0].Payload["parent"] != "a1" {
		t.Fatalf("creates %+v, want one under a1", cs)
	}
}

// A placed top-level task made a subtask of another local task meanwhile is not sent to
// where it was.
func TestAttack157PlacedTaskMadeLocalSubtaskMeanwhile(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	other := e.task(desk.NewTask{Name: "親"})
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskSetParent(e.ctx, g, other, store.Position{}, "mcp:agent", e.now))
	}}
	_, err := d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	for _, c := range e.creates() {
		t.Logf("create %+v", c.Payload)
	}
	if err == nil || len(e.creates()) != 0 {
		t.Fatalf("err %v, %d creates; want a refusal and nothing queued (it became a subtask of a local-only task)", err, len(e.creates()))
	}
}

// A subtask under an Asana task moved to a local project meanwhile.
func TestAttack157PlacedSubtaskMovedToLocalProjectMeanwhile(t *testing.T) {
	e := newSendEnv(t)
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "再現する", ParentGID: "t1"})
	e.must(err)
	dp, err := e.desk().DefaultProject(e.ctx)
	e.must(err)
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskMoveTask(e.ctx, sub, dp, "", store.Position{}, "mcp:agent", e.now))
	}}
	_, err = d.Send(e.ctx, app.DeskSendInput{GID: sub}, e.syncer)
	if err == nil || len(e.creates()) != 0 {
		t.Fatalf("err %v, %d creates; want a refusal and nothing queued", err, len(e.creates()))
	}
}

// Two moves are survived (3 tries); a third is refused.
func TestAttack157PlaceTriesBoundary(t *testing.T) {
	for _, tc := range []struct {
		times int
		ok    bool
	}{{2, true}, {3, false}} {
		e := newSendEnv(t)
		g := e.placedTask("棚")
		d := e.desk()
		d.Store = &movingStore{Store: e.st, times: tc.times, move: func(n int) {
			to := []string{"s1", "s2"}[n%2]
			e.must(e.st.DeskMoveTask(e.ctx, g, "", to, store.Position{}, "mcp:agent", e.now))
		}}
		_, err := d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
		if tc.ok && err != nil {
			t.Errorf("moved %d times: %v", tc.times, err)
		}
		if !tc.ok && !errors.Is(err, readmodel.ErrDeskPlaceChanged) {
			t.Errorf("moved %d times: %v, want ErrDeskPlaceChanged", tc.times, err)
		}
		want := 0
		if tc.ok {
			want = 1
		}
		if n := len(e.creates()); n != want {
			t.Errorf("moved %d times: %d creates, want %d", tc.times, n, want)
		}
	}
}

// A dry run queues nothing, also while the task is moved.
func TestAttack157DryRunQueuesNothing(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 5, move: func(n int) {
		to := []string{"s1", "s2"}[n%2]
		e.must(e.st.DeskMoveTask(e.ctx, g, "", to, store.Position{}, "mcp:agent", e.now))
	}}
	if _, err := d.Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, e.syncer); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if n := len(e.creates()); n != 0 {
		t.Fatalf("dry run queued %d", n)
	}
	if rec := e.record(g); rec.SentTo != "" {
		t.Fatalf("dry run marked %+v", rec)
	}
}

// An explicit destination is never refused for the task having been moved.
func TestAttack157ExplicitTargetIgnoresMoves(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 10, move: func(n int) {
		to := []string{"s1", "s2"}[n%2]
		e.must(e.st.DeskMoveTask(e.ctx, g, "", to, store.Position{}, "mcp:agent", e.now))
	}}
	if _, err := d.Send(e.ctx, app.DeskSendInput{GID: g, Project: "新居", Section: "手続き"}, e.syncer); err != nil {
		t.Fatalf("explicit target: %v", err)
	}
	if n := len(e.creates()); n != 1 {
		t.Fatalf("%d creates", n)
	}
}

// ErrDeskMaybeInAsana retry (a subtask maybe in Asana) combined with the task moving.
func TestAttack157MaybeRetryWithMove(t *testing.T) {
	e := newSendEnv(t)
	g := e.placedTask("棚")
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "サブ", ParentGID: g})
	e.must(err)
	e.setSent(sub, sentLink{state: "maybe", since: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), target: `{"parent":"local:x"}`})
	d := e.desk()
	d.Store = &movingStore{Store: e.st, times: 1, move: func(int) {
		e.must(e.st.DeskMoveTask(e.ctx, g, "", "s2", store.Position{}, "mcp:agent", e.now))
	}}
	_, err = d.Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	if err != nil && !errors.Is(err, readmodel.ErrDeskMaybeInAsana) && !errors.Is(err, readmodel.ErrDeskPlaceChanged) {
		t.Fatalf("send: %v", err)
	}
	for _, c := range e.creates() {
		if c.Payload["project"] == "p1" && c.Payload["section"] != "s2" {
			t.Errorf("created in the old place: %+v", c.Payload)
		}
	}
}

// --- 2: a thread's task Asana answers 404 for ---

func (e *sendEnv) findGone() error {
	e.t.Helper()
	_, err := e.syncer.FindSentComment(e.ctx, readmodel.SentCommentQuery{Task: "t1", Me: "me", Since: time.Now().Add(-time.Hour)})
	return err
}

func TestAttack157OtherStatusesKeepTheTask(t *testing.T) {
	for _, status := range []int{403, 500, 502, 503, 429} {
		e := newSendEnv(t)
		e.thread("t1", "x")
		e.fake.storiesStatus = status
		if err := e.findGone(); err == nil {
			t.Errorf("status %d: no error", status)
		}
		if _, err := e.st.GetTask(e.ctx, "t1"); err != nil {
			t.Errorf("status %d dropped the task: %v", status, err)
		}
	}
}

func TestAttack157GoneKeepsTaskWithQueuedChange(t *testing.T) {
	e := newSendEnv(t)
	e.thread("t1", "x")
	name := "新しい名前"
	_, _, err := e.tasks().Update(e.ctx, "t1", app.UpdateTaskInput{Name: &name})
	e.must(err)
	if e.unsent() == 0 {
		t.Fatal("no op queued")
	}
	e.fake.gone["t1"] = true
	e.must(e.findGone())
	if _, err := e.st.GetTask(e.ctx, "t1"); err != nil {
		t.Fatalf("a task with a queued change was dropped: %v", err)
	}
}

func TestAttack157GoneKeepsThreadSubtaskAndAnchorName(t *testing.T) {
	e := newSendEnv(t)
	g := e.thread("t1", "x")
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "手元のサブ", ParentGID: "t1"})
	e.must(err)
	e.fake.gone["t1"] = true
	e.must(e.findGone())
	if _, err := e.st.GetTask(e.ctx, "t1"); !errors.Is(err, readmodel.ErrNotFound) {
		t.Fatalf("task stays: %v", err)
	}
	if r := e.record(sub); r.ParentGID != "t1" {
		t.Fatalf("the local subtask lost its parent: %+v", r)
	}
	if c := e.threadComment(g); c.GID != g {
		t.Fatal("thread gone")
	}
	if n := e.count(`SELECT count(*) FROM desk_anchors WHERE gid = 't1' AND name = 'ソファを買う'`); n != 1 {
		t.Fatalf("desk_anchors name lost: %d", n)
	}
}

func TestAttack157OtherAccountKeepsTheTask(t *testing.T) {
	e := newSendEnv(t)
	e.thread("t1", "x")
	e.fake.otherMe = "u2"
	e.fake.gone["t1"] = true
	if err := e.findGone(); err == nil {
		t.Fatal("another account looked")
	}
	if _, err := e.st.GetTask(e.ctx, "t1"); err != nil {
		t.Fatalf("another account's 404 dropped the task: %v", err)
	}
}

// --- 3: a section gid alone ---

func TestAttack157SectionAloneEdges(t *testing.T) {
	e := newSendEnv(t)
	for _, sec := range []string{"local:xyz", "desk:nope", "手続き", "s2 ", "s2\x1b[31m", "999"} {
		if _, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "x", LocalOnly: true, Section: sec}); err == nil {
			t.Errorf("section %q alone was taken", sec)
		}
	}
	if e.unsent() != 0 {
		t.Error("queued something")
	}
	if n := e.count(`SELECT count(*) FROM desk_tasks WHERE name = 'x'`); n != 0 {
		t.Errorf("%d tasks made by refused creates", n)
	}
	// another project's section alone: placed in that project (p2)
	r, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "y", LocalOnly: true, Section: "s3"})
	e.must(err)
	if rec := e.record(r.GID()); rec.ProjectGID != "p2" || rec.SectionGID != "s3" {
		t.Fatalf("placed %+v", rec)
	}
	// a local section's gid works as before
	p := e.project("手元")
	sec, err := e.st.DeskCreateSection(e.ctx, p, "区切り", store.Position{}, "tui", e.now)
	e.must(err)
	r, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "z", LocalOnly: true, Section: sec})
	e.must(err)
	if rec := e.record(r.GID()); rec.ProjectGID != p || rec.SectionGID != sec {
		t.Fatalf("local section placed %+v", rec)
	}
}

func TestAttack157SectionAloneLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	e := newSendEnv(t)
	var err error
	n := 0
	for ; n < desk.MaxProjectTasks+5; n++ {
		if _, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "t", LocalOnly: true, Section: "s2"}); err != nil {
			break
		}
	}
	if err == nil || n > desk.MaxProjectTasks {
		t.Fatalf("created %d via a section alone (limit %d), err %v", n, desk.MaxProjectTasks, err)
	}
}

// --- 4: same-named projects ---

func TestAttack157SameNamedProjectsRefused(t *testing.T) {
	e := newSendEnv(t)
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p8", Name: "新居", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	check := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, readmodel.ErrAmbiguous) {
			t.Errorf("%s: %v, want ErrAmbiguous", what, err)
			return
		}
		if !strings.Contains(err.Error(), "p1") || !strings.Contains(err.Error(), "p8") {
			t.Errorf("%s: %v does not name both gids", what, err)
		}
	}
	_, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "a", Project: "新居"})
	check("create --project", err)
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "a", LocalOnly: true, Project: "新居"})
	check("create --local-only --project", err)
	a := e.task(desk.NewTask{Name: "手順"})
	_, err = e.desk().Send(e.ctx, app.DeskSendInput{GID: a, Project: "新居"}, nil)
	check("send --project", err)
	if e.unsent() != 0 {
		t.Error("queued")
	}
	if _, err := e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "b", Project: "p8"}); err != nil {
		t.Errorf("by gid: %v", err)
	}
	// a name with a control character is not echoed raw
	e.must(e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "p20", Name: "悪\x1b[31m"}, {GID: "p21", Name: "悪\x1b[31m"}}, "me"))
	_, err = e.tasks().Create(e.ctx, app.CreateTaskInput{Name: "c", Project: "悪\x1b[31m"})
	if err == nil || strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("control char in the error: %q", err)
	}
}
