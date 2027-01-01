package sync

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/testsupport/fakehttp"
)

// A send that fails at any of its requests, in any way (the connection, Asana's answer,
// asagao itself): once Asana can be reached again and synced with until nothing changes,
// each change is in Asana once, where it belongs, or the user sees that it is not; nothing
// is sent that was not approved, and a colleague's things are left alone.
//
// Every scenario is run with every fault at each request of its push, in order, so that a
// run that fails is the same the next time. Where a request that creates something may have
// been done, it is run again with a colleague making something like it at that moment, and
// with a second fault at each request of a later push, the one that looks for what the first
// may have made. A run is named in one line:
//
//	comment / request 2 (POST /tasks/t1/stories) / answer lost / then request 1 (GET
//	/tasks/t1/stories) / 500: ...

// fault is a way a request fails.
type fault struct {
	name string
	// make is what becomes of the request.
	make func(w *sendWorld) fakehttp.Fault
	// retries: how often the client sends a request again by itself (0: not, so that the
	// push sees the answer).
	retries int
	// known: the push can tell that Asana did nothing. refused: for good (what was asked may
	// be left to the user). After any other fault, everything arrives by itself.
	known, refused bool
	// crash: asagao died.
	crash bool
	// lost: Asana did what was asked, which the push cannot know.
	lost bool
	// twice: run also with a second fault (secondFaults) later.
	twice bool
}

func always(f fakehttp.Fault) func(*sendWorld) fakehttp.Fault {
	return func(*sendWorld) fakehttp.Fault { return f }
}

func status(code int) func(*sendWorld) fakehttp.Fault {
	after := 0
	if code == http.StatusTooManyRequests {
		after = 30
	}
	return always(fakehttp.Status(code, errorBody(code), after))
}

func statusDone(code int) func(*sendWorld) fakehttp.Fault {
	return always(fakehttp.StatusDone(code, errorBody(code)))
}

// shownLate is Lost, with what the request makes not in Asana's lists until just before the
// push stops waiting for it.
func shownLate(w *sendWorld) fakehttp.Fault {
	return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
		kind := outbox.KindCreateTask
		if strings.HasSuffix(r.URL.Path, "/duplicate") {
			kind = outbox.KindDuplicateTask
		}
		w.asana.Lag(settleTime(kind) - 10*time.Second)
		defer w.asana.Lag(0)
		return fakehttp.Lost(r, do)
	}
}

// crashing is asagao dying during the request: before Asana has it, or (done) after.
func crashing(done bool) func(*sendWorld) fakehttp.Fault {
	return func(w *sendWorld) fakehttp.Fault {
		return func(r *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
			f := fakehttp.Dropped
			if done {
				f = fakehttp.Lost
			}
			resp, err := f(r, do)
			w.crash()
			return resp, err
		}
	}
}

var (
	answerLost = fault{name: "answer lost", make: always(fakehttp.Lost), lost: true, twice: true}
	answer500  = fault{name: "500", make: status(500)}
	diedAfter  = fault{name: "asagao died once Asana had it", make: crashing(true), crash: true, lost: true}

	faults = []fault{
		{name: "not connected", make: always(fakehttp.Refused), known: true},
		{name: "cut off before Asana", make: always(fakehttp.Dropped), twice: true},
		answerLost,
		{name: "answer lost, shown late", make: shownLate, lost: true},
		{name: "answer cut short", make: always(fakehttp.Cut), lost: true},
		{name: "429", make: status(429), known: true},
		{name: "429, retried", make: status(429), retries: 1, known: true},
		answer500,
		{name: "500, done", make: statusDone(500), lost: true},
		{name: "503, done, retried", make: statusDone(503), retries: 1, lost: true},
		{name: "401", make: status(401), known: true},
		{name: "403", make: status(403), known: true, refused: true},
		{name: "404", make: status(404), known: true, refused: true},
		{name: "asagao died before Asana had it", make: crashing(false), crash: true},
		diedAfter,
	}
	secondFaults = []fault{answerLost, answer500, diedAfter}
)

// scenario is some changes the user makes, sent in one push.
type scenario struct {
	name  string
	queue func(w *sendWorld)
	// lostOnly: run with the faults that lose an answer only.
	lostOnly bool
	// asks: with a colleague's thing like it in Asana and not the user's, whether a lost
	// change arrived may be left to the user.
	asks bool
}

func done(t *fakeasana.Task) bool { return t.Completed }

func dueOn(day string) func(*fakeasana.Task) bool {
	return func(t *fakeasana.Task) bool { return t.DueOn == day }
}

var scenarios = []scenario{
	{name: "create", queue: func(w *sendWorld) {
		w.create(store.NewTask{ProjectGID: "p1", Name: "新しい", Notes: "説明", DueOn: "2027-03-01"}, "")
	}},
	{name: "create in a section", queue: func(w *sendWorld) {
		w.create(store.NewTask{ProjectGID: "p1", SectionGID: "s2", Name: "新しい"}, "")
	}},
	{name: "create a subtask", queue: func(w *sendWorld) {
		w.create(store.NewTask{ParentGID: "t1", Name: "子"}, "元")
	}},
	{name: "edit", queue: func(w *sendWorld) { w.edit("t1", "元", "due_on", "2027-03-01", dueOn("2027-03-01")) }},
	{name: "edit several", queue: func(w *sendWorld) { // one POST /batch
		w.edit("t1", "元", "due_on", "2027-03-01", dueOn("2027-03-01"))
		w.edit("t2", "二", "completed", true, done)
		w.move("t3", "三", "s2")
	}},
	{name: "comment", queue: func(w *sendWorld) { w.comment("t1", "元", "了解") }},
	{name: "attach", queue: func(w *sendWorld) { w.attach("t1", "元", "a.txt") }},
	{name: "duplicate", asks: true, queue: func(w *sendWorld) { w.duplicate("t1", "元のコピー") }},
	{name: "move", queue: func(w *sendWorld) { w.move("t1", "元", "s2") }},
	{name: "move under a task", queue: func(w *sendWorld) { w.setParent("t2", "二", "t1", "元") }},
	{name: "delete", queue: func(w *sendWorld) { w.delete("t3", "三") }},
	{name: "status update", lostOnly: true, queue: func(w *sendWorld) {
		w.item(fakeasana.Status, "p1", "順調", func(ctx context.Context) error {
			_, err := w.st.CreateStatusLocal(ctx, "p1", "on_track", "順調", "本文", "", store.UserRef{GID: fakeasana.Me}, w.now())
			return err
		})
	}},
	{name: "time entry", lostOnly: true, queue: func(w *sendWorld) {
		w.item(fakeasana.TimeEntry, "元", "2027-01-05", func(ctx context.Context) error {
			_, err := w.st.AddTimeEntryLocal(ctx, "t1", entryMinutes, "2027-01-05", store.UserRef{GID: fakeasana.Me}, w.now())
			return err
		})
	}},
	{name: "approved", queue: func(w *sendWorld) { // among what nobody approved
		w.notApproved()
		w.approved(func() {
			w.edit("t2", "二", "due_on", "2027-03-01", dueOn("2027-03-01"))
			w.comment("t1", "元", "承認済み")
			w.create(store.NewTask{ProjectGID: "p1", SectionGID: "s2", Name: "承認した作成"}, "")
		})
	}},

	// several changes that need each other
	{name: "a family", queue: func(w *sendWorld) {
		parent := w.create(store.NewTask{ProjectGID: "p1", SectionGID: "s2", Name: "親"}, "")
		child := w.create(store.NewTask{ParentGID: parent, Name: "子"}, "親")
		w.create(store.NewTask{ParentGID: child, Name: "孫"}, "子")
		w.comment(child, "子", "子へのコメント")
	}},
	{name: "on one task", queue: func(w *sendWorld) { // the same comment twice
		w.comment("t1", "元", "ping")
		w.edit("t1", "元", "completed", true, done)
		w.comment("t1", "元", "ping")
		w.attach("t1", "元", "b.txt")
	}},
	{name: "a copy, then changed", asks: true, queue: func(w *sendWorld) {
		c := w.duplicate("t1", "コピー")
		w.edit(c, "コピー", "due_on", "2027-03-01", dueOn("2027-03-01"))
		w.comment(c, "コピー", "コピーへのコメント")
		w.move(c, "コピー", "s2")
	}},
	{name: "a subtask saved from its parent's deletion", queue: func(w *sendWorld) {
		p := w.create(store.NewTask{ProjectGID: "p1", Name: "新しい親"}, "")
		w.setParent("t4", "四", p, "新しい親")
		w.delete("t3", "三")
		w.comment("t4", "四", "移した")
	}},
}

// raceEvery: with -race, one combination in so many is run, every scenario and every fault
// among them (where they start moves with the scenario). Each is a single goroutine but for
// the HTTP, so -race finds nothing in the others, and with it SQLite is several times as
// slow: all of them would take CI's PR run over a minute. All are run without -race.
const raceEvery = 4

func TestSendFaults(t *testing.T) {
	var runs, all atomic.Int64
	t.Cleanup(func() { t.Logf("%d of %d combinations", runs.Load(), all.Load()) })
	for i, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			n := i
			run := func(r sendRun) {
				all.Add(1)
				if n++; !raceEnabled || n%raceEvery == 0 {
					r.run(t)
					runs.Add(1)
				}
			}
			first, _ := (&sendRun{scenario: sc}).run(t) // as it is without a fault
			for _, f := range faults {
				if sc.lostOnly && !f.lost {
					continue
				}
				for at, request := range first {
					r := sendRun{scenario: sc, first: faultAt{f, at + 1, request}}
					unsure := creates(request) && !f.known
					if !unsure || !f.twice {
						run(r)
					}
					if !unsure {
						continue
					}
					if f.twice {
						all.Add(1)
						runs.Add(1)
						_, second := r.run(t) // always, for the requests it has
						for _, f2 := range secondFaults {
							for at, request := range second {
								r.second = faultAt{f2, at + 1, request}
								run(r)
							}
						}
						r.second = faultAt{}
					}
					r.lookalike = true
					run(r)
				}
			}
		})
	}
}

// creates reports whether the request is one that makes something: done twice, there are two.
func creates(request string) bool {
	path, post := strings.CutPrefix(request, "POST ")
	return post && slices.ContainsFunc([]string{"/tasks", "/subtasks", "/stories", "/duplicate", "/attachments", "/status_updates", "/time_tracking_entries"},
		func(end string) bool { return strings.HasSuffix(path, end) })
}

// faultAt is fault at request at of a push (0: none), which was request.
type faultAt struct {
	fault
	at      int
	request string
}

func (f faultAt) String() string { return fmt.Sprintf("request %d (%s) / %s", f.at, f.request, f.name) }

// sendRun is one combination.
type sendRun struct {
	scenario  scenario
	first     faultAt // of the push that sends the changes
	second    faultAt // of the one that looks for them (lookingPush)
	lookalike bool    // a colleague makes what looks like them, at the first fault
}

func (r *sendRun) String() string {
	s := r.scenario.name
	if r.first.at > 0 {
		s += " / " + r.first.String()
	}
	if r.lookalike {
		s += " / a colleague's like it"
	}
	if r.second.at > 0 {
		s += " / then " + r.second.String()
	}
	return s
}

// Asana is pushed to again after the first fault at once, when it may not show everything
// yet, and once it does; later comes a sync.
const (
	pushSoon  = 5 * time.Second
	pushShown = 6 * time.Minute
	syncLater = 20 * time.Minute
	syncFull  = 25 * time.Hour // a full sync, which removes what Asana does not have
)

// lookingPush is the push that finds what the first fault lost: the next one when it is in
// Asana, else the one that no longer waits for it to show (and sends it again).
func (r *sendRun) lookingPush() time.Duration {
	if r.first.lost {
		return pushSoon
	}
	return pushShown
}

// run runs the combination, and gives the requests of the first push and of lookingPush.
func (r *sendRun) run(t *testing.T) (first, looking []string) {
	ctx := context.Background()
	w := newSendWorld(t)
	defer func() { w.close() }()
	r.scenario.queue(w)

	// push pushes with f, and gives its requests.
	push := func(d time.Duration, f faultAt, meanwhile func()) []string {
		w.at(d)
		if f.at == 0 {
			w.faults.Arm(0, nil)
			if _, err := w.s.Push(ctx); err != nil {
				t.Errorf("%s: the push after %s: %v", r, d, err)
			}
			return w.faults.Sent()
		}
		api := w.s.API.(*asana.Client)
		api.MaxRetries, api.MaxRetryDelay = f.retries, time.Nanosecond
		fail := f.make(w)
		w.faults.Arm(f.at, func(req *http.Request, do func() (*http.Response, error)) (*http.Response, error) {
			meanwhile()
			return fail(req, do)
		})
		_, _ = w.s.Push(ctx) // (what it says is told by the outbox too)
		if got := w.faults.Fired(); got != f.request {
			t.Errorf("%s: request %d was %q", r, f.at, got)
		}
		api.MaxRetries = 0
		if f.crash {
			w.reopen()
		}
		return w.faults.Sent()
	}
	first = push(time.Second, r.first, func() {
		if r.lookalike {
			w.colleague()
		}
	})
	for _, d := range []time.Duration{pushSoon, pushShown} {
		if d != r.lookingPush() {
			push(d, faultAt{}, nil)
			continue
		}
		looking = push(d, r.second, func() {})
	}
	w.faults.Arm(0, nil)
	w.at(syncLater)
	if _, err := w.s.Run(ctx, false); err != nil {
		t.Errorf("%s: the sync: %v", r, err)
	}
	bad := w.unlinked()
	if w.unsent() > 0 { // what is left stays, and as it is
		settled := w.state()
		w.at(syncFull)
		if _, err := w.s.Run(ctx, true); err != nil {
			t.Errorf("%s: the full sync: %v", r, err)
		}
		if now := w.state(); now != settled {
			bad = append(bad, "not settled: "+settled+" became "+now)
		}
	}
	if r.first.name == "404" && strings.HasPrefix(r.first.request, "DELETE ") {
		// what a 404 to a delete says is what was asked: it is gone
		w.wants = slices.DeleteFunc(w.wants, func(c *want) bool { return strings.HasPrefix(c.what, "delete ") })
	}
	for _, p := range append(bad, w.problems(!r.first.refused && !(r.lookalike && r.scenario.asks && !r.first.lost))...) {
		t.Errorf("%s: %s", r, p)
	}
	return first, looking
}
