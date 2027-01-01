package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
)

// Waiting for something new (Issue #361, openspec/changes/archive/2026-12-23-agent-watch design-wait.md 1〜4
// 章).

// waitEnv is a desk with a wait whose time passes only by its Sleep.
type waitEnv struct {
	*deskEnv
	a *app.Activity
	// slept counts the sleeps; each is called with the count after each one.
	slept int
	each  func(n int)
	// rows counts the reads of rows; fail is what the reads fail with; pageSize, when not
	// 0, cuts the pages.
	rows     int
	fail     error
	pageSize int
	// afterRev is called once, right after the desk's revision is read.
	afterRev func()
}

func newWaitEnv(t *testing.T) *waitEnv {
	e := &waitEnv{deskEnv: newDeskEnv(t)}
	e.a = e.uc.Activity(func() time.Time { return e.now })
	e.a.Source = waitSource{e.uc.Query(), e}
	at := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	e.a.Now = func() time.Time { return at }
	e.a.Sleep = func(ctx context.Context, d time.Duration) error {
		if d <= 0 || d > time.Second {
			t.Errorf("sleeps %s", d)
		}
		at = at.Add(d)
		e.slept++
		if e.each != nil {
			e.each(e.slept)
		}
		return ctx.Err()
	}
	return e
}

type waitSource struct {
	app.Query
	e *waitEnv
}

func (s waitSource) DeskRev(ctx context.Context) (int64, error) {
	if s.e.fail != nil {
		return 0, s.e.fail
	}
	rev, err := s.Query.DeskRev(ctx)
	if f := s.e.afterRev; f != nil {
		s.e.afterRev = nil
		f()
	}
	return rev, err
}

func (s waitSource) LocalActivity(ctx context.Context, in app.LocalActivityInput) (app.LocalActivityPage, error) {
	if in.After != nil {
		s.e.rows++
		if s.e.pageSize > 0 {
			in.Limit = s.e.pageSize
		}
	}
	return s.Query.LocalActivity(ctx, in)
}

func (s waitSource) AsanaChanges(ctx context.Context, in app.AsanaChangesInput) (app.AsanaChangesPage, error) {
	s.e.rows++
	if s.e.pageSize > 0 {
		in.Limit = s.e.pageSize
	}
	return s.Query.AsanaChanges(ctx, in)
}

// row writes a row of the local activity as by with lane.
func (e *waitEnv) row(by, lane, action, project string) {
	e.t.Helper()
	e.sql(`INSERT INTO desk_activity(at, by, lane, action, target_gid, project_gid, name) VALUES('2026-12-23T15:00:00Z', ?, ?, ?, 'desk:1', ?, 'SECRET')`,
		by, lane, action, project)
	e.sql(`INSERT INTO desk_meta(key, value) VALUES('rev', '1') ON CONFLICT(key) DO UPDATE SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT)`)
}

func (e *waitEnv) asanaRow(project string) {
	e.t.Helper()
	e.sql(`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-23T15:00:00Z', 'task_changed', 't1', ?)`, `["`+project+`"]`)
}

func (e *waitEnv) wait(in app.WaitInput) app.WaitResult {
	e.t.Helper()
	res, err := e.a.Wait(e.ctx, in)
	e.must(err)
	return res
}

func localSeqs(res app.WaitResult) (out []int64) {
	for _, it := range res.Local.Items {
		out = append(out, it.Seq)
	}
	return out
}

// Every line of the table of the rows that wake (design-wait.md 4 章).
func TestWaitWakes(t *testing.T) {
	for _, c := range []struct {
		by, lane, action string
		wakes, included  bool
	}{
		{"tui", "", "add_comment", true, true},
		{"tui", "app", "add_comment", true, true},
		{"web", "", "add_comment", true, true},
		{"chrome", "", "add_comment", true, true}, // (the Chrome extension's user: Issue #436)
		{"mcp:chrome", "", "add_comment", false, true},
		{deskBy, "app", "approval_sent", true, true},
		{"system", "", "approval_failed", true, true},
		{"cli", "", "approval_held", true, true},
		{"tui", "", "approval_rejected", true, true},
		{deskBy, "app", "add_comment", false, false}, // its own
		{deskBy, "infra", "add_comment", false, true},
		{"mcp:codex", "app", "add_comment", false, true},
		{"mcp:tui", "app", "add_comment", false, true},
		{"cli", "", "add_comment", false, true},
		{"cli:agent", "app", "add_comment", false, true},
		{"system", "", "add_comment", false, false},
	} {
		for _, include := range []bool{false, true} {
			t.Run(fmt.Sprint(c.by, c.lane, c.action, include), func(t *testing.T) {
				e := newWaitEnv(t)
				e.row(c.by, c.lane, c.action, "")
				res := e.wait(app.WaitInput{Cursor: "l0.a0", OwnLane: "app", IncludeAgents: include})
				want := c.wakes
				if include {
					want = c.included
				}
				if got := len(res.Local.Items) == 1; got != want || (res.Status == app.WaitActivity) != want || res.Cursor != "l1.a0" {
					t.Errorf("%+v, want it to wake: %v", res, want)
				}
			})
		}
	}
}

// A client's long name is cut in the rows: its own rows are still its own.
func TestWaitOwnLongName(t *testing.T) {
	e := newWaitEnv(t)
	e.a.By = "mcp:" + strings.Repeat("a", 64)
	e.row(e.a.By, "", "add_comment", "")
	if res := e.wait(app.WaitInput{Cursor: "l0.a0", IncludeAgents: true}); res.Status != app.WaitTimeout {
		t.Errorf("%+v", res)
	}
}

func TestWaitNarrowed(t *testing.T) {
	e := newWaitEnv(t)
	e.row("tui", "app", "add_comment", "p1")
	e.row("tui", "", "add_comment", "p2")
	e.asanaRow("p1")
	e.asanaRow("p2")
	all := app.WaitInput{Cursor: "l0.a0"}
	in := all
	in.Projects = []string{"p2"}
	if res := e.wait(in); fmt.Sprint(localSeqs(res)) != "[2]" || len(res.Asana.Items) != 1 || res.Asana.Items[0].Seq != 2 || res.Cursor != "l2.a2" {
		t.Errorf("projects: %+v", res)
	}
	in = all
	in.Lane = "app" // the local rows only
	if res := e.wait(in); fmt.Sprint(localSeqs(res)) != "[1]" || len(res.Asana.Items) != 2 || res.Cursor != "l2.a2" {
		t.Errorf("lane: %+v", res)
	}
	in = all
	in.Sources = []string{app.WaitLocal} // the other's seq stays as given
	if res := e.wait(in); fmt.Sprint(localSeqs(res)) != "[2 1]" || len(res.Asana.Items) != 0 || res.Cursor != "l2.a0" {
		t.Errorf("local only: %+v", res)
	}
	// left out rows move the cursor, also when the time is up
	in = all
	in.Projects, in.Wait = []string{"p9"}, 3*time.Second
	if res := e.wait(in); res.Status != app.WaitTimeout || res.Cursor != "l2.a2" || e.slept != 3 {
		t.Errorf("none of them: %+v after %d", res, e.slept)
	}
	// without a cursor: from now, in every source
	in = app.WaitInput{Sources: []string{app.WaitRequests}}
	if res := e.wait(in); res.Status != app.WaitTimeout || res.Cursor != "l2.a2" {
		t.Errorf("from now: %+v", res)
	}
}

// While nothing changes no row is read; a change wakes at the next look.
func TestWaitReadsRowsOnChangeOnly(t *testing.T) {
	e := newWaitEnv(t)
	e.row("tui", "", "add_comment", "")
	read := 0
	e.each = func(n int) {
		switch n {
		case 1:
			read = e.rows
		case 40:
			if e.rows != read {
				t.Errorf("%d reads of rows while nothing changed", e.rows-read)
			}
			e.row("tui", "", "add_comment", "")
		case 41:
			t.Error("the change did not wake it")
		}
	}
	if res := e.wait(app.WaitInput{Wait: time.Minute}); fmt.Sprint(localSeqs(res)) != "[2]" || e.slept != 40 {
		t.Errorf("%+v after %d", res, e.slept)
	}
	// Asana's alike
	e.slept, e.each = 0, func(n int) {
		if n == 2 {
			e.asanaRow("p1")
		}
	}
	if res := e.wait(app.WaitInput{Wait: time.Minute}); len(res.Asana.Items) != 1 || res.Cursor != "l2.a1" || e.slept != 2 {
		t.Errorf("%+v after %d", res, e.slept)
	}
}

// The user's row behind many of its own is found at once, in small pages too, both at the
// start and while it waits.
func TestWaitGoesOnPastRowsLeftOut(t *testing.T) {
	for _, size := range []int{0, 20} {
		e := newWaitEnv(t)
		e.pageSize = size
		fill := func() {
			for range 45 {
				e.row(deskBy, "", "add_comment", "")
			}
			e.row("tui", "", "add_comment", "")
		}
		fill()
		res := e.wait(app.WaitInput{Cursor: "l0.a0", Wait: time.Minute})
		if fmt.Sprint(localSeqs(res)) != "[46]" || e.slept != 0 {
			t.Fatalf("pages of %d, at the start: %+v after %d", size, res, e.slept)
		}
		e.each = func(n int) {
			if n == 1 {
				fill()
			}
		}
		res = e.wait(app.WaitInput{Cursor: res.Cursor, Wait: time.Minute})
		if fmt.Sprint(localSeqs(res)) != "[92]" || e.slept != 1 {
			t.Errorf("pages of %d, while it waits: %+v after %d", size, res, e.slept)
		}
	}
}

// More than 100 rows come 100 at a time, the oldest first, and has_more is true only when
// a next wait returns something.
func TestWaitHundredAtATime(t *testing.T) {
	e := newWaitEnv(t)
	for range 200 {
		e.row("tui", "", "add_comment", "")
	}
	e.row(deskBy, "", "add_comment", "")
	res := e.wait(app.WaitInput{Cursor: "l0.a0"})
	if len(res.Local.Items) != 100 || !res.Local.HasMore || res.Local.Items[0].Seq != 100 || res.Cursor != "l100.a0" {
		t.Fatalf("%d, %v, %s", len(res.Local.Items), res.Local.HasMore, res.Cursor)
	}
	again := e.wait(app.WaitInput{Cursor: "l0.a0"}) // the answer was lost
	if fmt.Sprint(localSeqs(again)) != fmt.Sprint(localSeqs(res)) {
		t.Error("the same cursor returned other rows")
	}
	res = e.wait(app.WaitInput{Cursor: res.Cursor})
	if len(res.Local.Items) != 100 || res.Local.HasMore || res.Cursor != "l201.a0" {
		t.Errorf("%d, %v, %s", len(res.Local.Items), res.Local.HasMore, res.Cursor)
	}
}

// A row written right after the revision was read is not lost.
func TestWaitRowWrittenAfterRevision(t *testing.T) {
	e := newWaitEnv(t)
	e.afterRev = func() { e.row(deskBy, "", "add_comment", "") }
	e.each = func(n int) {
		if n == 1 { // before the second look: its revision is not the one read first
			e.afterRev = func() { e.row("tui", "", "add_comment", "") }
		}
	}
	res := e.wait(app.WaitInput{Cursor: "l0.a0", Wait: 10 * time.Second})
	if fmt.Sprint(localSeqs(res)) != "[2]" || e.slept > 2 {
		t.Errorf("%+v after %d", res, e.slept)
	}
}

func TestWaitGap(t *testing.T) {
	e := newWaitEnv(t)
	for range 4 {
		e.row("tui", "", "add_comment", "")
		e.asanaRow("p1")
	}
	e.sql(`DELETE FROM desk_activity WHERE id <= 2`)
	e.sql(`INSERT INTO desk_meta(key, value) VALUES('activity_dropped', '2')`)
	if res := e.wait(app.WaitInput{Cursor: "l1.a4"}); !res.Local.Gap || res.Asana.Gap || fmt.Sprint(localSeqs(res)) != "[4 3]" {
		t.Errorf("dropped: %+v", res)
	}
	if res := e.wait(app.WaitInput{Cursor: "l99.a99"}); !res.Local.Gap || !res.Asana.Gap || res.Cursor != "l4.a4" {
		t.Errorf("made again: %+v", res)
	}
	// another account: every Asana row is gone, and the gap is told once
	e.sql(`DELETE FROM asana_changes`)
	res := e.wait(app.WaitInput{Cursor: "l4.a1", Wait: time.Second})
	if !res.Asana.Gap || res.Status != app.WaitActivity || e.slept != 0 || res.Cursor != "l4.a4" {
		t.Errorf("all gone: %+v", res)
	}
	if res = e.wait(app.WaitInput{Cursor: res.Cursor}); res.Status != app.WaitTimeout {
		t.Errorf("told again: %+v", res)
	}
}

func TestWaitRefuses(t *testing.T) {
	e := newWaitEnv(t)
	big := strings.Repeat("9", 19)
	for _, c := range []string{"1", "l1", "l1.a", "l.a1", "a1.l1", "l1.a1.", "l-1.a1", "l+1.a1", " l1.a1", "l1.a1\n", "l1.a" + big, "l1.a1" + strings.Repeat("0", 64), "L1.A1", "l1.a１"} {
		if _, err := e.a.Wait(e.ctx, app.WaitInput{Cursor: c}); err == nil {
			t.Errorf("cursor %q", c)
		}
	}
	for name, in := range map[string]app.WaitInput{
		"a source":     {Sources: []string{"local", "github"}},
		"a lane":       {Lane: "a b"},
		"a project":    {Projects: []string{""}},
		"11 projects":  {Projects: make([]string, 11)},
		"a wait":       {Wait: -1},
		"a long thing": {Sources: []string{strings.Repeat("x", 1<<20)}},
	} {
		if _, err := e.a.Wait(e.ctx, in); err == nil || len(err.Error()) > 500 {
			t.Errorf("%s: %.100v", name, err)
		}
	}
	if e.slept != 0 || e.rows != 0 {
		t.Error("it waited")
	}
}

func TestWaitEndsOnFailures(t *testing.T) {
	e := newWaitEnv(t)
	bad := errors.New("disk")
	in := app.WaitInput{Cursor: "l0.a0", Wait: time.Hour}
	e.fail = bad
	if _, err := e.a.Wait(e.ctx, in); !errors.Is(err, bad) || e.slept != 29 {
		t.Errorf("%v after %d", err, e.slept)
	}
	// 29 in a row, then one that works: it goes on
	e.slept, e.each = 0, func(n int) {
		e.fail = bad
		if n%30 == 29 {
			e.fail = nil
		}
		if n == 100 {
			e.fail = nil
			e.row("tui", "", "add_comment", "")
		}
	}
	if res, err := e.a.Wait(e.ctx, in); err != nil || len(res.Local.Items) != 1 {
		t.Errorf("%+v, %v after %d", res, err, e.slept)
	}
	// only a look, and the time up while it fails: the failure is told
	e.each, e.fail = nil, bad
	for _, d := range []time.Duration{0, 3 * time.Second} {
		in.Wait = d
		if _, err := e.a.Wait(e.ctx, in); !errors.Is(err, bad) {
			t.Errorf("%s: %v", d, err)
		}
	}
	// the store's file: at the start and every minute
	e.fail = nil
	moved := errors.New("moved")
	checks := 0
	in = app.WaitInput{Wait: time.Hour, Moved: func() error {
		if checks++; checks == 3 {
			return moved
		}
		return nil
	}}
	e.slept = 0
	if _, err := e.a.Wait(e.ctx, in); !errors.Is(err, moved) || e.slept != 120 {
		t.Errorf("%v after %d", err, e.slept)
	}
}

// failingRev fails the first reads of Asana's revision, each calling then.
type failingRev struct {
	app.ActivitySource
	fails int
	then  func()
}

func (s *failingRev) AsanaChangesRev(ctx context.Context) (int64, error) {
	if s.fails > 0 {
		s.fails--
		s.then()
		return 0, errors.New("busy")
	}
	return s.ActivitySource.AsanaChangesRev(ctx)
}

// Without a cursor, "now" is when the wait starts, also when a read fails after it was read.
func TestWaitFromNowAfterFailedLook(t *testing.T) {
	e := newWaitEnv(t)
	e.a.Source = &failingRev{e.a.Source, 1, func() { e.row("tui", "", "add_comment", "") }}
	if res := e.wait(app.WaitInput{Wait: 5 * time.Second}); fmt.Sprint(localSeqs(res)) != "[1]" {
		t.Errorf("the row written during the wait is lost: %+v", res)
	}
}

// Only the last look fails: the time is up, with the cursor read before.
func TestWaitLastLookFails(t *testing.T) {
	e := newWaitEnv(t)
	e.row("tui", "", "add_comment", "")
	e.each = func(n int) {
		if n == 3 {
			e.row("tui", "", "add_comment", "") // (not read)
			e.fail = errors.New("busy")
		}
	}
	res := e.wait(app.WaitInput{Wait: 3 * time.Second})
	if res.Status != app.WaitTimeout || res.Cursor != "l1.a0" {
		t.Errorf("%+v", res)
	}
	e.fail = nil
	if res = e.wait(app.WaitInput{Cursor: res.Cursor}); fmt.Sprint(localSeqs(res)) != "[2]" {
		t.Errorf("after it: %+v", res)
	}
}

// The agent ends (Issue #372): one more look, then what is new, or that it is gone.
func TestWaitGone(t *testing.T) {
	const at = 3
	busy := errors.New("busy")
	for name, c := range map[string]struct {
		wait time.Duration
		// before is called when the agent ends, before the last look.
		before func(e *waitEnv)
		// broken: no look works.
		broken bool
		status string
		cursor string
		err    error
	}{
		"nothing new":           {wait: time.Hour, status: app.WaitParentGone, cursor: "l1.a0"},
		"a row came with it":    {wait: time.Hour, before: func(e *waitEnv) { e.row("tui", "", "add_comment", "") }, status: app.WaitActivity, cursor: "l2.a0"},
		"a row left out":        {wait: time.Hour, before: func(e *waitEnv) { e.row("system", "", "add_comment", "") }, status: app.WaitParentGone, cursor: "l2.a0"},
		"the time is up too":    {wait: at * time.Second, status: app.WaitParentGone, cursor: "l1.a0"},
		"the last look fails":   {wait: time.Hour, before: func(e *waitEnv) { e.row("tui", "", "add_comment", ""); e.fail = busy }, status: app.WaitParentGone, cursor: "l1.a0"},
		"it fails, the time up": {wait: at * time.Second, before: func(e *waitEnv) { e.fail = busy }, status: app.WaitParentGone, cursor: "l1.a0"},
		"no look worked":        {wait: time.Hour, broken: true, err: busy},
	} {
		t.Run(name, func(t *testing.T) {
			e := newWaitEnv(t)
			e.row("tui", "", "add_comment", "")
			if c.broken {
				e.fail = busy
			}
			gone := false
			e.each = func(n int) {
				if n == at {
					gone = true
					if c.before != nil {
						c.before(e)
					}
				}
			}
			res, err := e.a.Wait(e.ctx, app.WaitInput{Wait: c.wait, Gone: func() bool { return gone }})
			if !errors.Is(err, c.err) || res.Status != c.status || res.Cursor != c.cursor || e.slept != at {
				t.Errorf("%+v, %v after %d", res, err, e.slept)
			}
			if c.status == app.WaitParentGone && (len(res.Requests)+len(res.Local.Items)+len(res.Asana.Items) != 0 || res.Requests == nil || res.Local.Items == nil) {
				t.Errorf("rows: %+v", res)
			}
		})
	}
}

// What comes after the look for the agent is read by the same look: a request too.
func TestWaitGoneWithRequest(t *testing.T) {
	e := newWaitEnv(t)
	tui, _ := e.asking()
	res := e.wait(app.WaitInput{Watcher: testWatcher, Wait: time.Hour, Gone: func() bool {
		if e.slept < 2 {
			return false
		}
		e.must(tui.Create(e.ctx, askTask("q")))
		return true
	}})
	if res.Status != app.WaitActivity || len(res.Requests) != 1 {
		t.Errorf("%+v", res)
	}
}

// A logout takes the requests while an agent waits: the wait goes on, and the next request
// comes as ever.
func TestWaitAcrossLogout(t *testing.T) {
	e := newWaitEnv(t)
	tui, _ := e.asking()
	e.each = func(n int) {
		switch n {
		case 2:
			e.must(tui.Create(e.ctx, askTask("before")))
			e.must(e.uc.AgentChats(e.clock).DeleteAll(e.ctx))
		case 4:
			e.must(tui.Create(e.ctx, askTask("after")))
		}
	}
	res := e.wait(app.WaitInput{Watcher: testWatcher, Wait: time.Hour})
	if res.Status != app.WaitActivity || len(res.Requests) != 1 || e.slept != 4 {
		t.Errorf("after %d: %+v", e.slept, res)
	}
}

func TestWaitCancelled(t *testing.T) {
	e := newWaitEnv(t)
	ctx, cancel := context.WithCancel(e.ctx)
	e.each = func(n int) {
		if n == 2 {
			cancel()
		}
	}
	if _, err := e.a.Wait(ctx, app.WaitInput{Wait: time.Hour}); !errors.Is(err, context.Canceled) || e.slept != 2 {
		t.Errorf("%v after %d", err, e.slept)
	}
}

// A request comes whatever the cursor and the narrowing, until it is taken; one of another
// watcher never.
func TestWaitRequests(t *testing.T) {
	e := newWaitEnv(t)
	tui, agent := e.asking()
	in := app.WaitInput{Watcher: testWatcher, Projects: []string{"p2"}, Lane: "x", Wait: time.Minute}
	var made agentwatch.Request
	e.each = func(n int) {
		if n == 3 {
			var err error
			made, _, err = tui.Create(e.ctx, askTask("SECRET?"))
			e.must(err)
		}
	}
	res := e.wait(in)
	if len(res.Requests) != 1 || e.slept != 3 || res.Requests[0].ID != made.ID || res.Requests[0].TargetGID != "t1" || res.Requests[0].Scope != "task" {
		t.Fatalf("%+v after %d", res, e.slept)
	}
	in.Cursor, in.Wait = res.Cursor, 0
	if res = e.wait(in); len(res.Requests) != 1 {
		t.Errorf("not taken yet: %+v", res)
	}
	other := in
	other.Watcher = app.NewWatcherID()
	if res = e.wait(other); len(res.Requests) != 0 {
		t.Errorf("another watcher's: %+v", res)
	}
	other = in
	other.Sources = []string{app.WaitLocal}
	if res = e.wait(other); len(res.Requests) != 0 {
		t.Errorf("not waited for: %+v", res)
	}
	_, err := agent.Take(e.ctx, made.ID, testWatcher, app.TakeInput{})
	e.must(err)
	if res = e.wait(in); res.Status != app.WaitTimeout {
		t.Errorf("taken: %+v", res)
	}
	// marked tasks: their gids, not the target made of them
	ask := askTask("q")
	ask.Task, ask.Scope, ask.Marked = "", app.AskScopeMarked, []string{"a1", "a2"}
	e.must(tui.Create(e.ctx, ask))
	if res = e.wait(in); len(res.Requests) != 1 || res.Requests[0].TargetGID != "" || fmt.Sprint(res.Requests[0].MarkedGIDs) != "[a1 a2]" {
		t.Errorf("marked: %+v", res)
	}
}

func TestNewWatcherID(t *testing.T) {
	a, b := app.NewWatcherID(), app.NewWatcherID()
	if a == b || !agentwatch.IsWatcherID(a) {
		t.Errorf("%s, %s", a, b)
	}
}
