package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/testsupport/fakehttp"
	"github.com/amasok/asagao/internal/wire"
)

// Sending a local project to Asana, with a failure at any of its requests (the project, its
// sections, then the push of its tasks): the user sends it again until it is sent, and it is
// in Asana once, each section and task once and in its place. As sync's TestSendFaults,
// which tries the entries of the outbox one by one; here is what Desk.SendProject asks of
// Asana itself. A combination that fails is named in one line: the request and the fault.

// sendingProject is a local project being sent to a World through faults.
type sendingProject struct {
	*deskEnv
	world   *fakeasana.World
	faults  *fakehttp.Faults
	syncer  *sync.Syncer
	project string
	crashed string // the store as asagao left it when it died
}

const sentProject = "引っ越し"

// sentTasks are its tasks: name → section, or its parent's name.
var sentTasks = map[string]string{"荷造り": "準備", "箱を買う": "荷造り", "鍵を返す": "当日"}

func newSendingProject(t *testing.T) *sendingProject {
	e := &sendingProject{deskEnv: newDeskEnv(t)}
	e.now = time.Now().UTC().Truncate(time.Second) // (the syncer's clock is the real one)
	e.world = fakeasana.NewWorld(t)
	e.world.Now = func() time.Time {
		e.clockMu.Lock()
		defer e.clockMu.Unlock()
		return e.now
	}
	e.faults = fakehttp.NewFaults(e.world.Server.Server)
	c := asana.NewClient(e.faults.Client())
	c.BaseURL = e.world.URL
	c.MaxRetries = 0
	e.syncer = &sync.Syncer{API: c, Store: e.st, RichText: richtext.Converter{}}

	e.project = e.deskEnv.project(sentProject)
	sections := map[string]string{}
	for _, name := range []string{"準備", "当日"} {
		g, err := e.desk().CreateSection(e.ctx, e.project, name, model.Position{})
		e.must(err)
		sections[name] = g
	}
	pack := e.task(desk.NewTask{ProjectGID: e.project, SectionGID: sections["準備"], Name: "荷造り"})
	e.task(desk.NewTask{ParentGID: pack, Name: "箱を買う"})
	e.task(desk.NewTask{ProjectGID: e.project, SectionGID: sections["当日"], Name: "鍵を返す"})
	_, err := e.desk().AddComment(e.ctx, pack, "箱は 10 個")
	e.must(err)
	return e
}

// send is the user sending the project, and the push that follows once it is sent.
func (e *sendingProject) send(ctx context.Context) error {
	_, err := e.desk().SendProject(ctx, app.DeskSendProjectInput{GID: e.project, IncludeComments: true}, e.syncer)
	if err == nil {
		e.uc.PushNow(nil).Run(ctx, func(context.Context) (app.Pusher, error) { return e.syncer, nil }, app.PushTarget{})
	}
	return err
}

// crash is asagao dying now: the store is left as it is, and nothing more reaches Asana.
func (e *sendingProject) crash() {
	e.crashed = filepath.Join(e.t.TempDir(), "crashed.db")
	for _, side := range []string{"", "-wal"} {
		b, err := os.ReadFile(e.path + side)
		if err == nil {
			err = os.WriteFile(e.crashed+side, b, 0o600)
		}
		if err != nil {
			e.t.Errorf("copy the store: %v", err)
		}
	}
	e.faults.Down(true)
}

// reopen starts asagao again on what crash left.
func (e *sendingProject) reopen() {
	e.st.Close()
	st, err := store.Open(e.ctx, e.crashed)
	e.must(err)
	e.t.Cleanup(func() { st.Close() })
	e.faults.Down(false)
	e.path, e.st, e.syncer.Store = e.crashed, st, st
	e.uc = wire.UseCases(st).WithDesk(deskBy, e.backup)
}

// problems lists what is not in Asana as it is to be, once: what is not there has to be in
// the outbox, on the desk, or among what was dropped.
func (e *sendingProject) problems() []string {
	var out []string
	bad := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	ps := e.world.Projects()
	if len(ps) != 1 || ps[0].Name != sentProject {
		return []string{fmt.Sprintf("projects %+v", ps)}
	}
	sections, names := map[string]string{}, []string{}
	for _, s := range e.world.Sections() {
		sections[s.GID] = s.Name
		names = append(names, s.Name)
	}
	p, err := e.st.DeskProject(e.ctx, e.project)
	if err != nil {
		bad("the local project: %v", err)
	}
	want := []string{"準備", "当日"}
	for _, s := range p.Sections {
		if !slices.Contains(want, s.Name) {
			want = append(want, s.Name) // (the one a local project starts with)
		}
	}
	slices.Sort(names)
	slices.Sort(want)
	if !slices.Equal(names, want) {
		bad("sections %q, want %q", names, want)
	}

	waiting := map[string]bool{} // the tasks seen elsewhere than in Asana
	comments := 0                // the same of the comment
	ops, err := e.st.UnsentOps(e.ctx)
	e.must(err)
	for _, op := range ops {
		if op.Kind == "add_comment" {
			comments++
		} else {
			waiting[op.TaskName] = true
		}
	}
	// What Asana refused is the user's again: on the desk, or among what was dropped.
	back, err := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	e.must(err)
	for _, t := range back {
		waiting[t.Name] = true
	}
	dropped, err := e.st.RecentDiscards(e.ctx, 100)
	e.must(err)
	for _, d := range dropped {
		switch d.Kind {
		case "add_comment":
			comments++
		case "move_task":
			waiting[d.TaskName] = true // it is where Asana made it
		}
	}
	tasks, count := e.world.Tasks(), map[string]int{}
	nameOf := map[string]string{}
	for _, t := range tasks {
		nameOf[t.GID] = t.Name
	}
	for _, t := range tasks {
		count[t.Name]++
		place := sections[t.Section]
		if t.Parent != "" {
			place = nameOf[t.Parent]
		}
		if place != sentTasks[t.Name] && !waiting[t.Name] {
			bad("task %q is in %q, want %q", t.Name, place, sentTasks[t.Name])
		}
	}
	for name := range sentTasks {
		if n := count[name]; n > 1 || n == 0 && !waiting[name] {
			bad("task %q made %d times (waiting: %v)", name, n, waiting[name])
		}
	}
	items := e.world.Items()
	if len(items) > 1 || len(items)+comments == 0 || len(items) == 1 && (items[0].Text != "箱は 10 個" || nameOf[items[0].On] != "荷造り") {
		bad("comments %+v, %d waiting", items, comments)
	}
	return out
}

// projectFault is a way a request fails.
type projectFault struct {
	name  string
	make  func(e *sendingProject, stop context.CancelFunc) fakehttp.Fault
	crash bool
	// stays: an entry of the push may stay in the outbox: Asana refused it, or whether it
	// did it is not known and it did not (the push waits a minute of the real clock for it
	// to show, which the test does not).
	stays bool
}

var projectFaults = []projectFault{
	{name: "not connected", make: plainFault(fakehttp.Refused)},
	{name: "cut off before Asana", make: plainFault(fakehttp.Dropped), stays: true},
	{name: "answer lost", make: plainFault(fakehttp.Lost)},
	{name: "answer lost, shown late", make: func(e *sendingProject, _ context.CancelFunc) fakehttp.Fault {
		return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
			if r.Method == http.MethodPost && r.URL.Path == "/projects" {
				e.world.Lag(desk.ProjectRetryAfter / 2)
				defer e.world.Lag(0)
			}
			return fakehttp.Lost(r, do)
		}
	}},
	{name: "answer cut short", make: plainFault(fakehttp.Cut)},
	{name: "429", make: plainFault(fakehttp.Status(429, `{"errors":[{"message":"slow down"}]}`, 0))},
	{name: "500", make: plainFault(fakehttp.Status(500, `{"errors":[{"message":"oops"}]}`, 0)), stays: true},
	{name: "500, done", make: plainFault(fakehttp.StatusDone(500, `{"errors":[{"message":"oops"}]}`))},
	{name: "401", make: plainFault(fakehttp.Status(401, `{"errors":[{"message":"who"}]}`, 0))},
	{name: "403", make: plainFault(fakehttp.Status(403, `{"errors":[{"message":"no"}]}`, 0)), stays: true},
	{name: "404", make: plainFault(fakehttp.Status(404, `{"errors":[{"message":"gone"}]}`, 0)), stays: true},
	{name: "503", make: plainFault(fakehttp.Status(503, `{"errors":[{"message":"busy"}]}`, 0)), stays: true},
	{name: "stopped by the user once Asana had it", make: func(_ *sendingProject, stop context.CancelFunc) fakehttp.Fault {
		return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
			_, _ = fakehttp.Lost(r, do)
			stop()
			return nil, context.Canceled
		}
	}},
	{name: "asagao died before Asana had it", make: dying(fakehttp.Dropped), crash: true, stays: true},
	{name: "asagao died once Asana had it", make: dying(fakehttp.Lost), crash: true},
}

func plainFault(f fakehttp.Fault) func(*sendingProject, context.CancelFunc) fakehttp.Fault {
	return func(*sendingProject, context.CancelFunc) fakehttp.Fault { return f }
}

func dying(f fakehttp.Fault) func(*sendingProject, context.CancelFunc) fakehttp.Fault {
	return func(e *sendingProject, _ context.CancelFunc) fakehttp.Fault {
		return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
			resp, err := f(r, do)
			e.crash()
			return resp, err
		}
	}
}

func TestSendProjectFaults(t *testing.T) {
	var requests []string
	t.Run("no fault", func(t *testing.T) {
		e := newSendingProject(t)
		e.faults.Arm(0, nil)
		e.must(e.send(e.ctx))
		requests = e.faults.Sent()
		for _, p := range e.problems() {
			t.Error(p)
		}
		if n := e.unsent(); n > 0 {
			t.Errorf("%d not sent", n)
		}
	})
	if len(requests) == 0 {
		t.Fatal("nothing was sent")
	}
	for n, f := range projectFaults {
		t.Run(f.name, func(t *testing.T) {
			t.Parallel()
			for i, request := range requests {
				// With -race, which makes SQLite several times as slow, every other one: all of
				// them would take CI's PR run over half a minute. All are run without it.
				if raceEnabled && (n+i)%2 == 1 {
					continue
				}
				t.Run(fmt.Sprintf("request %d (%s)", i+1, strings.ReplaceAll(request, "/", "|")), func(t *testing.T) {
					sendProjectWith(t, f, i+1, request)
				})
			}
		})
	}
}

func sendProjectWith(t *testing.T, f projectFault, at int, request string) {
	e := newSendingProject(t)
	ctx, stop := context.WithCancel(e.ctx)
	defer stop()
	e.faults.Arm(at, f.make(e, stop))
	_ = e.send(ctx)
	if got := e.faults.Fired(); got != request {
		t.Fatalf("request %d was %q", at, got)
	}
	if f.crash {
		e.reopen()
	}
	var err error
	for _, wait := range []time.Duration{time.Minute, desk.ProjectRetryAfter, desk.ProjectRetryAfter, desk.ProjectRetryAfter} {
		e.clockMu.Lock()
		e.now = e.now.Add(wait)
		e.clockMu.Unlock()
		if err = e.send(e.ctx); err != nil && !errors.Is(err, app.ErrDeskProjectPending) && !errors.Is(err, app.ErrDeskProjectSending) {
			t.Errorf("sent again: %v", err)
		}
		if _, err := e.desk().Settle(e.ctx, e.syncer); err != nil {
			t.Errorf("settle: %v", err)
		}
	}
	if err != nil {
		t.Errorf("never sent: %v", err)
	}
	for _, p := range e.problems() {
		t.Error(p)
	}
	if n := e.unsent(); n > 0 && !f.stays {
		t.Errorf("%d not sent", n)
	}
}
