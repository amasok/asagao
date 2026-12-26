package tui

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/testsupport/poll"
)

// Ending asagao from outside (closing.go; openspec tui-quit design-state.md 4 章).

// quitting is a request to end that the tests make.
type quitting struct {
	gaveUp  bool
	claimed atomic.Bool
	why     string
}

func (q *quitting) Claim() bool {
	if q.gaveUp {
		return false
	}
	q.claimed.Store(true)
	return true
}
func (q *quitting) Answer(why string) { q.why = why }

// loop runs a Closing as the program does: every command in a goroutine, the messages one
// at a time (here, when the test says so).
type loop struct {
	t    *testing.T
	c    *Closing
	msgs chan tea.Msg
}

// closingLoop is a loop over m, begun. m may have run before: what it does is counted from
// here on.
func closingLoop(t *testing.T, m *Model) *loop {
	t.Helper()
	l := &loop{t: t, c: NewClosing(m), msgs: make(chan tea.Msg, 256)}
	if got := l.c.Activity(); got != "" {
		t.Errorf("activity %q before anything", got)
	}
	return l
}

func (l *loop) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				l.start(c)
			}
		default:
			l.msgs <- msg
		}
	}()
}

// send hands msg over, and starts what comes of it.
func (l *loop) send(msg tea.Msg) {
	l.t.Helper()
	_, cmd := l.c.Update(msg)
	l.start(cmd)
}

// until hands the messages over until ok. It looks again and again: the count moves without
// a message too, and nothing tells.
func (l *loop) until(what string, ok func() bool) {
	l.t.Helper()
	came := false
	defer func() {
		if !came {
			l.t.Logf("not %s: %s (status %q)", what, l.c.Activity(), l.c.m.status)
		}
	}()
	poll.Until(l.t, what, func() bool {
		for !ok() {
			select {
			case msg := <-l.msgs:
				l.send(msg)
			default:
				return false
			}
		}
		came = true
		return true
	})
}

// untilIdle waits until the real program of c is idle: its own goroutines move the count,
// and it tells nobody.
func untilIdle(t *testing.T, c *Closing) {
	t.Helper()
	poll.Until(t, "the program is idle", func() bool { return c.Activity() == ActivityIdle })
}

func (l *loop) untilActivity(want string) {
	l.t.Helper()
	l.until(want, func() bool { return l.c.Activity() == want })
}

// ask asks to end, and gives why not ("": it ends).
func (l *loop) ask() string {
	l.t.Helper()
	q := &quitting{}
	_, cmd := l.c.Update(QuitAsked(q))
	if (cmd != nil) != (q.why == "") || q.claimed.Load() != (q.why == "") || l.c.EndedFromOutside() != (q.why == "") {
		l.t.Errorf("why %q, claimed %v, ended %v", q.why, q.claimed.Load(), l.c.EndedFromOutside())
	}
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); !ok {
			l.t.Error("it does not quit")
		}
	}
	return q.why
}

// askSettled asks until it is not busy, and gives why not: what a background command brought
// (a look, the detail of the task under the cursor) counts until it was handled, and may come
// at any moment, just after the TUI was idle too.
func (l *loop) askSettled() (why string) {
	l.t.Helper()
	l.until("not busy", func() bool { why = l.ask(); return why != QuitBusy })
	return why
}

// --- the count ---

type thingMsg struct{ n int }

func thing(n int) tea.Cmd { return func() tea.Msg { return thingMsg{n} } }

func TestWorkCounts(t *testing.T) {
	t.Parallel()
	w, m := &work{}, &Model{}
	m.work = w
	want := func(when string, n int) {
		t.Helper()
		if w.n != n {
			t.Errorf("%s: %d counted, want %d", when, w.n, n)
		}
	}
	if w.count(nil) != nil || m.background(nil) != nil {
		t.Error("no command became one")
	}
	// A command counts from when it is returned until its result was handled.
	cmd := w.count(thing(1))
	want("returned", 1)
	if msg, ok := cmd().(doneMsg); !ok || msg.msg != (thingMsg{1}) {
		t.Errorf("gave %#v", msg)
	}
	want("not handled yet", 1)
	w.add(-1)
	// Those of a batch by themselves.
	batch := w.count(tea.Batch(thing(1), m.background(thing(2)), thing(3)))
	want("a batch returned", 1)
	cmds := batch().(tea.BatchMsg)
	want("a batch begun", 3)
	cmds[0]()
	w.add(-1)
	cmds[2]()
	w.add(-1)
	want("the background's left", 1)
	cmds[1]()
	want("its result not handled yet", 1)
	w.add(-1)
	// What gives nothing, or something of Bubble Tea's own.
	for _, c := range []tea.Cmd{func() tea.Msg { return nil }, tea.Quit, tea.ClearScreen} {
		if _, wrapped := w.count(c)().(doneMsg); wrapped {
			t.Error("Bubble Tea would not see its own message")
		}
		want("nothing for Update", 0)
	}
	// A background command does not count while it runs, nor do the commands it gives.
	during := -1
	look := func() tea.Msg { during = w.n; return thingMsg{} }
	w.count(m.background(look))()
	if during != 0 {
		t.Errorf("a background command counts %d while it runs", during)
	}
	w.add(-1)
	for _, c := range w.count(m.background(m.background(tea.Batch(look, look))))().(tea.BatchMsg) {
		during = -1
		c()
		if during != 1 { // (the other one: not begun)
			t.Errorf("a background batch's command: %d", during)
		}
		w.add(-1)
		during = -1
		break
	}
	want("one of two left", 1)
	// Without a Closing nothing is wrapped.
	if msg := (&Model{}).background(thing(4))(); msg != (thingMsg{4}) {
		t.Errorf("gave %#v", msg)
	}
}

// backgroundUses are the functions that take a command out of the count, and why nothing is
// lost when asagao ends while it runs. Nothing that writes what the user asked for may be
// here (startSyncAsked: what it sends counts, SyncOptions.BeginSend).
var backgroundUses = map[string]string{
	"startSyncAsked":        "fetches into the cache; its sends count by themselves",
	"scheduleSync":          "waits for the next sync",
	"retrySyncAfter":        "waits for the next sync",
	"fetchDetails":          "fetches into the cache",
	"loadDetailSoon":        "waits before reading",
	"debounceDetail":        "waits before fetching",
	"deskTick":              "waits for the next look",
	"readRevs":              "reads two numbers",
	"onDeskTick":            "reads the approvals and the agents, every 2 seconds",
	"findChatsGone":         "reads which conversations there are",
	"askTick":               "waits for the next second",
	"awaitExplain":          "waits for the user's own command, which is never stopped and lives on",
	"openProjectLater":      "waits before opening",
	"openProject":           "fetches into the cache",
	"fetchCompleted":        "fetches into the cache",
	"fetchPullDetails":      "fetches into the cache",
	"followOverview":        "waits before fetching",
	"askOverview":           "fetches into the cache",
	"loadGoalList":          "fetches into the cache",
	"loadGoalDetail":        "fetches into the cache",
	"fillGoals":             "fetches into the cache",
	"fetchTaskTemplates":    "fetches to choose from",
	"fetchProjectTemplates": "fetches to choose from",
	"searchAsana":           "searches",
	"loadInline":            "fetches images",
	"viewImagesOf":          "fetches images",
	"refreshGitHubItem":     "fetches into the cache",
	"openStatuses":          "fetches into the cache",
	"loadTimeEntries":       "fetches into the cache",
	"wantPreview":           "waits before reading",
	"githubPushed":          "waits before sending what is in the outbox",
}

// background is used where the list says, every wait is in it (else asagao is busy for as
// long as it waits), and nothing gives its commands in a way the count cannot follow.
func TestBackgroundUses(t *testing.T) {
	t.Parallel()
	set, files := tuiFiles(t)
	seen := map[string]bool{}
	walkFuncs(files, func(fn string, in []ast.Node, n ast.Node) {
		switch calls(n) {
		case "background", "quietly":
			if fn == "background" || fn == "run" { // (closing.go itself)
				return
			}
			seen[fn] = true
			if backgroundUses[fn] == "" {
				t.Errorf("%s: %s takes a command out of the count: only what loses nothing when asagao ends may be; if so, say why in backgroundUses", set.Position(n.Pos()), fn)
			}
		case "Sequence", "Sequentially":
			t.Errorf("%s: the count does not follow a sequence (closing.go)", set.Position(n.Pos()))
		case "Tick", "Every":
			if fn == "sendAloneNow" {
				return // (busyNow: outboxView.send.running)
			}
			for _, p := range in {
				if calls(p) == "background" {
					return
				}
			}
			t.Errorf("%s: %s waits, and counts as work", set.Position(n.Pos()), fn)
		}
	})
	for fn := range backgroundUses {
		if !seen[fn] {
			t.Errorf("%s has no background any more: remove it from the list", fn)
		}
	}
}

// --- busy ---

// What is under way though no command may be running.
func TestBusyNow(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	clean := *h.m
	if clean.busyNow() {
		t.Fatal("busy with nothing under way")
	}
	for name, c := range map[string]struct {
		set  func(m *Model)
		busy bool
	}{
		"asked of [agent]": {func(m *Model) { m.askView.phase = askWaiting }, true},
		"the details fetched first, for a watcher": {func(m *Model) {
			m.askView.phase, m.askView.waitFetch, m.askView.to.to = askWaiting, true, agentwatch.ToWatcher
		}, true},
		"asked of a watcher": {func(m *Model) {
			m.askView.phase, m.askView.req = askWaiting, agentwatch.Request{ID: "r"}
		}, false},
		"answered":             {func(m *Model) { m.askView.phase = askAnswered }, false},
		"the answer put":       {func(m *Model) { m.askView.placing = true }, true},
		"a question returning": {func(m *Model) { m.asks = &askRuns{}; m.asks.running.Add(1) }, true},
		"approving":            {func(m *Model) { m.apv.screen = &approvalView{phase: apvApproving} }, true},
		"an approval written":  {func(m *Model) { m.apv.screen = &approvalView{phase: apvWriting} }, true},
		"a preview approved":   {func(m *Model) { m.apv.previews = map[string]*approvalView{"a": {phase: apvApproving}} }, true},
		"a preview read":       {func(m *Model) { m.apv.previews = map[string]*approvalView{"a": {}} }, false},
		"proposals made":       {func(m *Model) { m.proposals.applying = true }, true},
		"GitHub sent to":       {func(m *Model) { m.githubPush.running = true }, true},
		"changes sent":         {func(m *Model) { m.outboxView.send.running = true }, true},
		"changes to send next": {func(m *Model) { m.outboxView.send.nextIDs = []int64{1} }, true},
		"a field saved":        {func(m *Model) { m.fieldSaving = map[string]bool{"f": true} }, true},
		"a field to save":      {func(m *Model) { m.fieldQueued = map[string]*queuedField{"f": {}} }, true},
		"card fields saved":    {func(m *Model) { m.cardFieldsSaving = &cardFieldsWrite{} }, true},
		"card fields to save":  {func(m *Model) { m.cardFieldsQueued = &cardFieldsWrite{} }, true},
		"a change rewritten":   {func(m *Model) { m.waiting.edit = &unsentEdit{busy: true} }, true},
		"a passkey written":    {func(m *Model) { m.wk = &webKeys{busy: true} }, true},
		"a sync":               {func(m *Model) { m.syncState.running = true }, false},
	} {
		m := clean
		c.set(&m)
		if m.busyNow() != c.busy {
			t.Errorf("%s: busy %v", name, m.busyNow())
		}
		if want := c.busy; want && m.whyNot(false) == "" {
			t.Errorf("%s: it would end", name)
		}
	}
}

// A write counts until its result was handled; one that failed gives back what was typed.
func TestClosingWaitsForAWrite(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		st := fixtureStore(t)
		_, task := deskNotes(t, st)
		h := deskHarness(t, st, 160, 40)
		h.openDeskProject("作業メモ")
		h.selectTaskNamed("#123 を直す手順")
		c := &arriveClock{t: testNow}
		h.m.deps.Now = c.now
		l := closingLoop(t, h.m)
		l.send(keyMsg("c"))
		l.send(tea.PasteMsg{Content: "一行のコメント"})
		l.untilActivity(ActivityWriting)
		c.add(time.Minute)
		if why := l.ask(); why != QuitWriting {
			t.Fatalf("while typing: %q", why)
		}
		_, cmd := l.c.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		c.add(time.Minute)
		if why := l.ask(); why != QuitBusy || l.c.Activity() != ActivityBusy {
			t.Fatalf("the write not begun: %q %q", why, l.c.Activity())
		}
		if fails {
			if _, err := h.m.deps.App.Desk(c.now).DeleteTask(context.Background(), task); err != nil {
				t.Fatal(err)
			}
		}
		l.start(cmd)
		msg := <-l.msgs // (written, not handled)
		if why := l.ask(); why != QuitBusy {
			t.Fatalf("written and not handled: %q", why)
		}
		l.send(msg)
		if !fails {
			l.untilActivity(ActivityIdle)
			if why := l.askSettled(); why != "" {
				t.Errorf("after it: %q", why)
			}
			continue
		}
		l.until("nothing under way", func() bool { return !l.c.work.busy() })
		if got := l.c.Activity(); got != ActivityWriting {
			t.Fatalf("not saved: %q (%s)", got, h.m.status)
		}
		h.m.status = "another message" // (the user may not have seen it: still so)
		if why := l.ask(); why != QuitWriting {
			t.Errorf("not saved: %q", why)
		}
		l.send(keyMsg("j"))
		l.untilActivity(ActivityIdle)
		c.add(time.Minute)
		if why := l.askSettled(); why != "" {
			t.Errorf("after a key: %q", why)
		}
	}
}

// --- the background sync ---

// gatedPort is an Asana whose sync says where it is, and waits: before it asks to send
// (connecting), while it sends, and after (fetching).
type gatedPort struct {
	app.AsanaPort
	at    chan string
	on    chan struct{}
	sent  atomic.Int32
	fails bool
	did   chan error
}

func newGatedPort() *gatedPort {
	return &gatedPort{at: make(chan string, 8), on: make(chan struct{}), did: make(chan error, 8)}
}

func (p *gatedPort) step(at string) {
	p.at <- at
	<-p.on
}

func (p *gatedPort) RunWith(_ context.Context, o readmodel.SyncOptions) (res readmodel.SyncResult, err error) {
	defer func() { p.did <- err }()
	p.step("connecting")
	end, err := o.Sending()
	if err != nil {
		return res, err
	}
	p.step("sending")
	p.sent.Add(1)
	end()
	if p.fails {
		return res, errors.New("refused")
	}
	p.step("fetching")
	return res, nil
}

// syncingLoop is a TUI whose sync is p's, started.
func syncingLoop(t *testing.T, p *gatedPort) *loop {
	t.Helper()
	now := testNow
	d := onStore(viewsStore(t), Deps{Now: func() time.Time { return now },
		DeskPoll: time.Hour, // (the tests send the looks)
		Remote:   connecting(func(context.Context) (app.AsanaPort, error) { return p, nil })})
	d.App = d.App.WithDesk(desk.ByTUI, t.TempDir())
	l := closingLoop(t, New(context.Background(), d))
	l.start(l.c.Init())
	l.send(tea.WindowSizeMsg{Width: 140, Height: 40})
	l.until("syncing", func() bool { return l.c.m.syncState.running })
	return l
}

func (l *loop) reached(p *gatedPort, want string) {
	l.t.Helper()
	at := ""
	l.until(want, func() bool {
		select {
		case at = <-p.at:
		default:
		}
		return at != ""
	})
	if at != want {
		l.t.Fatalf("the sync is %s, want %s", at, want)
	}
}

// Settled, the TUI is idle though a sync fetches and it looks every 2 seconds; busy only
// while the sync sends.
func TestClosingIdleWhileSyncing(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		p := newGatedPort()
		p.fails = fails
		l := syncingLoop(t, p)
		l.reached(p, "connecting")
		l.untilActivity(ActivityIdle)
		p.on <- struct{}{}
		l.reached(p, "sending")
		if got, why := l.c.Activity(), l.ask(); got != ActivityBusy || why != QuitBusy {
			t.Fatalf("sending: %q %q", got, why)
		}
		p.on <- struct{}{}
		if fails {
			l.until("the sync failed", func() bool { return !l.c.m.syncState.running })
			l.untilActivity(ActivityIdle)
			continue
		}
		l.reached(p, "fetching")
		l.untilActivity(ActivityIdle)
		// ten looks, each handled whole; the next one is waited for all the time
		for range 10 {
			l.send(deskTickMsg{})
			l.untilActivity(ActivityIdle)
		}
		if why := l.askSettled(); why != "" {
			t.Errorf("fetching: %q", why)
		}
		close(p.on)
	}
}

// Once it is decided to end, a sync that had not sent yet sends nothing.
func TestClosingShutsTheGate(t *testing.T) {
	t.Parallel()
	p := newGatedPort()
	l := syncingLoop(t, p)
	l.reached(p, "connecting")
	l.untilActivity(ActivityIdle)
	if why := l.askSettled(); why != "" {
		t.Fatalf("not ended: %q", why)
	}
	close(p.on)
	if err := <-p.did; !errors.Is(err, readmodel.ErrEnding) || p.sent.Load() != 0 {
		t.Errorf("%v, sent %d times", err, p.sent.Load())
	}
}

// Sending and deciding to end at once: never both.
func TestClosingGateRace(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	ended, sent := 0, 0
	for range 1000 {
		m := *h.m
		c := NewClosing(&m)
		c.work.publish(&m)
		// (sent is not ended until both are over: then only one may have got through)
		var wg sync.WaitGroup
		var began, claimed bool
		both := make(chan struct{})
		wg.Go(func() { <-both; _, began = c.work.beginSend() })
		wg.Go(func() { <-both; _, claimed = c.decide(&quitting{}) })
		close(both)
		wg.Wait()
		if began == claimed {
			t.Fatalf("sending %v, ending %v", began, claimed)
		}
		if claimed {
			ended++
		} else {
			sent++
		}
	}
	t.Logf("ended %d times, sent %d times", ended, sent)
}

// --- the request ---

// snapshot is all that the Model holds, to see that nothing changed.
func snapshot(m *Model) string { return fmt.Sprintf("%+v\n%s", m, m.render()) }

func TestQuitKeepsEverythingWhenItMayNot(t *testing.T) {
	t.Parallel()
	for why, set := range map[string]func(m *Model){
		QuitWriting:     func(m *Model) { m.leftSaid = true },
		QuitBusy:        func(m *Model) { m.proposals.applying = true },
		QuitRecentInput: func(m *Model) { m.arrive.lastInput = m.deps.Now() },
	} {
		h, _ := arriveHarness(t, viewsStore(t))
		set(h.m)
		l := closingLoop(t, h.m)
		before := snapshot(h.m)
		if got := l.ask(); got != why {
			t.Errorf("%q, want %q", got, why)
		}
		if snapshot(h.m) != before {
			t.Errorf("%s: something changed", why)
		}
	}
	// the asker gave up: neither an answer nor the end
	h, _ := arriveHarness(t, viewsStore(t))
	l := closingLoop(t, h.m)
	q := &quitting{gaveUp: true}
	if _, cmd := l.c.Update(QuitAsked(q)); cmd != nil || q.why != "" || l.c.EndedFromOutside() {
		t.Errorf("given up: %v %q", cmd != nil, q.why)
	}
	if end, ok := l.c.work.beginSend(); !ok {
		t.Error("given up, and nothing is sent any more")
	} else {
		end()
	}
}

// A key pressed, an editor or the images closed 1.9 seconds ago: not yet; 2 seconds: it ends.
func TestQuitAfterInput(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(l *loop){
		"key":    func(l *loop) { l.send(keyMsg("j")) },
		"editor": func(l *loop) { l.c.m.editorOpen = true; l.send(editorDoneMsg{}) },
		"images": func(l *loop) { l.c.m.arrive.imagesOpen = true; l.send(ImagesClosed()) },
	} {
		h, c := arriveHarness(t, viewsStore(t))
		l := closingLoop(t, h.m)
		do(l)
		l.untilActivity(ActivityIdle)
		c.add(1900 * time.Millisecond)
		if why := l.askSettled(); why != QuitRecentInput {
			t.Errorf("%s, 1.9 seconds: %q", name, why)
		}
		c.add(100 * time.Millisecond)
		if why := l.askSettled(); why != "" {
			t.Errorf("%s, 2 seconds: %q", name, why)
		}
	}
	// the images on the screen, however long ago the last key was
	h, _ := arriveHarness(t, viewsStore(t))
	h.m.arrive.imagesOpen = true
	if why := closingLoop(t, h.m).ask(); why != QuitRecentInput {
		t.Errorf("images shown: %q", why)
	}
}

// After it was decided to end, nothing pressed nor pasted does anything.
func TestQuitTakesNothingAfter(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 140, 40)
	c := &arriveClock{t: testNow.Add(time.Hour)}
	h.m.deps.Now = c.now
	l := closingLoop(t, h.m)
	if why := l.ask(); why != "" {
		t.Fatalf("not ended: %q", why)
	}
	ctx := context.Background()
	state := func() string {
		ops, err := st.ListOps(ctx)
		if err != nil {
			t.Fatal(err)
		}
		revs, err := h.m.deps.App.Query().Revs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%+v %+v", ops, revs)
	}
	before, model := state(), snapshot(h.m)
	for _, msg := range []tea.Msg{keyMsg("a"), tea.KeyPressMsg{Code: tea.KeyEnter}, keyMsg("y"), tea.PasteMsg{Content: "x"},
		deskTickMsg{}, doneMsg{syncTickMsg{}}, QuitAsked(&quitting{})} {
		if _, cmd := l.c.Update(msg); cmd != nil {
			t.Errorf("%T does something", msg)
		}
	}
	if state() != before || snapshot(h.m) != model {
		t.Error("something changed")
	}
}

// q and a request from outside both end the real program without an error.
func TestQuitEndsTheProgram(t *testing.T) {
	t.Parallel()
	for _, outside := range []bool{false, true} {
		h, _ := arriveHarness(t, viewsStore(t))
		c := NewClosing(h.m)
		in, w := io.Pipe()
		p := tea.NewProgram(c, tea.WithInput(in), tea.WithOutput(io.Discard), tea.WithoutSignalHandler(), tea.WithWindowSize(100, 30))
		done := make(chan error, 1)
		go func() { _, err := p.Run(); done <- err }()
		untilIdle(t, c)
		if outside {
			p.Send(QuitAsked(&quitting{}))
		} else {
			p.Send(keyMsg("q"))
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("outside %v: %v", outside, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("outside %v: it does not end", outside)
		}
		if c.EndedFromOutside() != outside {
			t.Errorf("ended from outside: %v, want %v", c.EndedFromOutside(), outside)
		}
		w.Close()
	}
}

// --- the proposals written again ---

func TestQuitProposalsWrittenAgain(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) (*harness, *string) {
		h, _ := talkJa(t, 160, 40)
		doc := "直した名前\n\n直した本文"
		h.m.deps.RunEditor = fakeEditor(t, func(string) string { return doc })
		h.openTalk()
		h.key("enter")
		return h, &doc
	}
	unsaved := func(t *testing.T, h *harness, when string, want bool) {
		t.Helper()
		h.m.leftSaid = false
		if h.m.unsaved() != want {
			t.Errorf("%s: unsaved %v", when, !want)
		}
	}
	leave := func(h *harness) { h.settle(); h.key("esc", "esc") }

	t.Run("made", func(t *testing.T) {
		t.Parallel()
		h, doc := open(t)
		unsaved(t, h, "read", false)
		h.key("e")
		leave(h)
		unsaved(t, h, "written again", true)
		h.openTalk()
		h.key("enter", "a")
		h.settle()
		h.key("y")
		leave(h)
		unsaved(t, h, "made", false)
		*doc = "もう一度直した名前\n\n直した本文"
		h.openTalk()
		h.key("enter", "e")
		leave(h)
		unsaved(t, h, "written once more", true)
	})
	t.Run("dropped", func(t *testing.T) {
		t.Parallel()
		h, doc := open(t)
		h.key("e", "x")
		leave(h)
		unsaved(t, h, "dropped", false)
		*doc = "もう一度直した名前\n\n直した本文"
		h.openTalk()
		h.key("enter", "e")
		leave(h)
		unsaved(t, h, "written after", true)
	})
	for _, elsewhere := range []bool{false, true} {
		t.Run(fmt.Sprint("deleted elsewhere ", elsewhere), func(t *testing.T) {
			t.Parallel()
			h, _ := open(t)
			h.key("e")
			id := h.m.proposals.tp.Chat.ID
			leave(h)
			h.run(h.m.findChatsGone())
			unsaved(t, h, "still there", true)
			if elsewhere {
				if err := h.m.deps.App.AgentChats(h.m.deps.Now).Delete(context.Background(), id); err != nil {
					t.Fatal(err)
				}
				unsaved(t, h, "not looked yet", true)
				h.run(h.m.findChatsGone())
			} else {
				h.m.forgetRewritten(id)
			}
			unsaved(t, h, "deleted", false)
			if h.m.findChatsGone() != nil {
				t.Error("it still looks")
			}
		})
	}
}

// What the editor of a proposal left is not ended over.
func TestQuitProposalLeft(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.m.deps.RunEditor = fakeEditor(t, func(string) string { return " \n" })
	h.openTalk()
	h.key("enter", "e")
	leftIsSaid(t, h)
	keptFile(t, h.m.status)
}

// The marks of the changes not sent go with their screen; those of the approvals stay.
func TestQuitMarksOffTheScreen(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 140, 40)
	h.m.waiting.picked = map[int64]bool{1: true}
	h.key("esc")
	if h.m.unsaved() {
		t.Error("marks nobody sees are held")
	}
	h.openApprovals()
	h.m.apv.picked = map[string]bool{tuiApvID: true}
	h.key("esc")
	if !h.m.unsaved() {
		t.Error("the approvals' marks are not held")
	}
}

// A conversation under the list opened from it: asagao open moves away when all of it is
// kept, and nothing holds the end after. What only the screen has is not dropped: the place
// is only held, the help over the list or not (Issue #373).
func TestQuitAfterMovingFromAConversation(t *testing.T) {
	t.Parallel()
	for _, help := range []bool{false, true} {
		for _, unkept := range []bool{false, true} {
			h, _ := talkJa(t, 160, 40)
			h.openTalk()
			if unkept {
				h.m.askView.turns = append(h.m.askView.turns, askTurn{question: "q", notKept: errors.New("x")})
			}
			turns := len(h.m.askView.turns)
			h.key("tab")
			if !h.m.showing(overlayChatList) || h.m.unsaved() != unkept {
				t.Fatalf("not the list over it: overlay %v", h.m.overlay)
			}
			if help {
				h.key("?")
			}
			over := h.m.overlay
			h.m.deps.Now = func() time.Time { return boardNow.Add(time.Hour) }
			got := h.arrive(cliOpen(StartAt{Task: "top"}))
			if !unkept {
				if got != OpenOpened || h.m.overlay != overlayNone || h.m.unsaved() {
					t.Errorf("help %v, all kept: answer %q, overlay %v, unsaved %v", help, got, h.m.overlay, h.m.unsaved())
				}
				continue
			}
			if got != OpenHeld || h.m.overlay != over || h.m.arrive.held == nil || !strings.Contains(h.footer(), "↪") {
				t.Errorf("help %v, not kept: answer %q, overlay %v, footer %q", help, got, h.m.overlay, h.footer())
			}
			if help {
				h.key("esc")
			}
			h.key("esc")
			if !h.m.showing(overlayAsk) || len(h.m.askView.turns) != turns {
				t.Errorf("help %v: not back on the conversation: overlay %v, %d turns", help, h.m.overlay, len(h.m.askView.turns))
			}
		}
	}
}

// Proposals made after their screen was closed are over.
func TestQuitProposalsMadeOffTheScreen(t *testing.T) {
	t.Parallel()
	h, _ := talkJa(t, 160, 40)
	h.m.proposals.seq, h.m.proposals.applying = 7, true
	h.send(proposalsAppliedMsg{seq: 6})
	if !h.m.busyNow() {
		t.Error("another screen's ended it")
	}
	h.send(proposalsAppliedMsg{seq: 7})
	if h.m.busyNow() {
		t.Error("busy for ever")
	}
}

// What is read for a chooser, out of the count, is run and still brings its message with the
// number of the last asking.
func TestForHereKeepsBackground(t *testing.T) {
	t.Parallel()
	m := &Model{work: &work{}}
	msg := m.work.count(m.forHere(m.forHere(m.background(thing(1)))))()
	if d, ok := msg.(doneMsg); !ok || d.msg != (hereMsg{seq: 2, msg: thingMsg{1}}) {
		t.Errorf("gave %#v", msg)
	}
}

// A place to open, and an answer waited for from a watcher, in the real screens.
func TestQuitWhileAWatcherAnswers(t *testing.T) {
	t.Parallel()
	e := newWatch(t, i18n.Ja, settings.KeymapVerbs, 120, false)
	e.watches(1, "claude-code", "app", 3*time.Minute)
	e.key("@", "m")
	e.ask("enter")
	if e.m.askView.phase != askWaiting || e.m.askView.req.ID == "" {
		t.Fatalf("not asked:\n%s", e.screen())
	}
	e.now = e.now.Add(time.Minute)
	if why := closingLoop(t, e.m).ask(); why != "" {
		t.Errorf("a watcher's answer waited for: %q", why)
	}
	if e.m.askView.to.to != agentwatch.ToWatcher {
		t.Errorf("asked of %v", e.m.askView.to.to)
	}
}
