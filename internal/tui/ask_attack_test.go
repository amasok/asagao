package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/agentask"
	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #173 段 3 (design.md 6 章): asking the agent of [agent] from the TUI.

// fakeAsker is an agentask.Asker the tests steer. Ask records the text, says it started,
// and then returns when release is closed (ans, err), or when ctx is stopped
// (ctx.Err(); with dying set, only once that is closed: the process takes its time to go).
type fakeAsker struct {
	mu       sync.Mutex
	texts    []string
	ctxs     []context.Context
	started  chan struct{} // one send per call
	stopped  chan struct{} // one send per ctx seen stopped
	returned chan struct{} // one send per return
	release  chan struct{}
	ans      agentask.Answer
	err      error
	dying    chan struct{}
}

func newFakeAsker() *fakeAsker {
	return &fakeAsker{started: make(chan struct{}, 8), stopped: make(chan struct{}, 8), returned: make(chan struct{}, 8),
		release: make(chan struct{})}
}

func (f *fakeAsker) Ask(ctx context.Context, text string) (agentask.Answer, error) {
	f.mu.Lock()
	f.texts = append(f.texts, text)
	f.ctxs = append(f.ctxs, ctx)
	f.mu.Unlock()
	f.started <- struct{}{}
	defer func() { f.returned <- struct{}{} }()
	select {
	case <-f.release:
		return f.ans, f.err
	case <-ctx.Done():
		f.stopped <- struct{}{}
		if f.dying != nil {
			<-f.dying
		}
		return agentask.Answer{}, ctx.Err()
	}
}

// asking reports whether a question is under way: from the Update that starts it, before
// the agent is called, until the agent returned.
func (h *harness) asking() bool { return h.m.asks != nil && h.m.asks.running.Load() > 0 }

func (f *fakeAsker) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.texts)
}

func (f *fakeAsker) lastText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.texts) == 0 {
		return ""
	}
	return f.texts[len(f.texts)-1]
}

func (f *fakeAsker) ctx(i int) context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctxs[i]
}

func (f *fakeAsker) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-f.started:
	case <-time.After(commandHang):
		t.Fatal("the agent was not asked")
	}
}

func (f *fakeAsker) waitReturned(t *testing.T) {
	t.Helper()
	select {
	case <-f.returned:
	case <-time.After(commandHang):
		t.Fatal("Ask did not return")
	}
}

func agentHarness(t *testing.T, a func() (agentask.Asker, error)) (*harness, *deskWriter) {
	t.Helper()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	h := deskHarness(t, st, 120, 40)
	h.m.deps.Agent = AgentDeps{Asker: a, Name: "claude", Timeout: 5 * time.Minute}
	return h, ai
}

func askerOf(f *fakeAsker) func() (agentask.Asker, error) {
	return func() (agentask.Asker, error) { return f, nil }
}

// submit presses Enter on the question's prompt and drives the commands it returns in
// goroutines: what they return (the ask's result, the first tick) comes on the channel.
func (h *harness) submit(q string) chan tea.Msg {
	h.t.Helper()
	h.typeText(q)
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return h.spawn(cmd)
}

func (h *harness) spawn(cmd tea.Cmd) chan tea.Msg {
	out := make(chan tea.Msg, 16)
	var start func(c tea.Cmd)
	start = func(c tea.Cmd) {
		if c == nil {
			return
		}
		go func() {
			msg := c()
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, c := range b {
					start(c)
				}
				return
			}
			if msg != nil {
				out <- msg
			}
		}()
	}
	start(cmd)
	return out
}

// deliver feeds the message of type askDoneMsg to the model (the ticks are dropped).
func (h *harness) deliver(ch chan tea.Msg) {
	h.t.Helper()
	deadline := time.After(commandHang)
	for {
		select {
		case msg := <-ch:
			if _, ok := msg.(askTickMsg); ok {
				continue
			}
			h.send(msg)
			if _, ok := msg.(askDoneMsg); ok {
				return
			}
		case <-deadline:
			h.t.Fatal("no answer came")
		}
	}
}

// openAsk opens the prompt about task name alone (@, tab, @) and fails if it did not open.
func (h *harness) openAsk(name string) {
	h.t.Helper()
	h.selectTaskNamed(name)
	h.key("@", "tab", "@")
	if h.m.prompt.ask.task == "" || h.m.prompt.ask.scope != app.AskScopeTask {
		h.t.Fatalf("@ tab @ did not open the prompt (%s):\n%s", h.m.status, h.screen())
	}
}

// askOn opens the prompt of the next question of the conversation shown; of a new one when
// that cannot be gone on with.
func (h *harness) askOn() {
	h.t.Helper()
	h.key("@")
	switch {
	case h.m.prompt.mode == promptAsk: // (a question that failed is typed again at once)
	case h.m.askWin != nil && h.m.askRows()[h.m.askWin.cursor].key == askGoOnKey:
		h.key("enter")
	default:
		h.key("@")
	}
}

func (h *harness) askAndAnswer(f *fakeAsker, name string, ans agentask.Answer) {
	h.t.Helper()
	f.ans = ans
	h.openAsk(name)
	ch := h.submit("summarize")
	f.waitStarted(h.t)
	close(f.release)
	h.deliver(ch)
	if h.m.askView.phase != askAnswered {
		h.t.Fatalf("not answered: %+v", h.m.askView)
	}
}

func TestAskFlowEnterWaitsEscStopsAndDropsTheAnswer(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "LATE ANSWER"}
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	if !strings.Contains(h.screen(), tAskWin.In(i18n.Ja)) {
		t.Errorf("no prompt:\n%s", h.screen())
	}
	ch := h.submit("what is this")
	f.waitStarted(t)
	if !h.m.showing(overlayAsk) || h.m.askView.phase != askWaiting {
		t.Fatalf("not waiting: %+v", h.m.askView)
	}
	if s := h.screen(); !strings.Contains(s, "待っています") || !strings.Contains(s, "ソファを買う") || !strings.Contains(s, "what is this") {
		t.Errorf("waiting screen:\n%s", s)
	}
	// every key but Esc does nothing
	for _, k := range []string{"q", "d", "a", "j", "k", "y", "enter", "tab", "space"} {
		if k == "enter" {
			h.send(tea.KeyPressMsg{Code: tea.KeyEnter})
		} else {
			h.key(k)
		}
		if !h.m.showing(overlayAsk) || h.m.askView.phase != askWaiting {
			t.Fatalf("key %q left the waiting screen", k)
		}
	}
	if f.ctx(0).Err() != nil {
		t.Fatal("the agent was stopped by a key other than Esc")
	}
	h.key("esc")
	if h.m.showing(overlayAsk) {
		t.Fatal("Esc did not close the waiting screen")
	}
	f.waitReturned(t)
	if f.ctx(0).Err() == nil {
		t.Fatal("Esc did not stop the agent's ctx")
	}
	// what comes back for it is dropped: no answer screen
	h.deliver(ch)
	if h.m.showing(overlayAsk) || h.m.askView.phase != 0 {
		t.Errorf("an answer screen came back after Esc: %+v", h.m.askView)
	}
	if strings.Contains(h.screen(), "LATE") || strings.Contains(h.screen(), "エージェントの答え") {
		t.Errorf("the answer was shown:\n%s", h.screen())
	}
}

func TestAskStopAgentStopsAndWaits(t *testing.T) {
	f := newFakeAsker()
	f.dying = make(chan struct{}) // the process takes its time to go
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	h.submit("q")
	f.waitStarted(t)
	early := make(chan bool, 1)
	go func() {
		h.m.StopAgent()
		select {
		case <-f.returned:
			early <- false
		default:
			early <- true
		}
	}()
	select {
	case <-f.stopped:
	case <-time.After(commandHang):
		t.Fatal("StopAgent did not stop the ctx")
	}
	select {
	case <-early:
		t.Fatal("StopAgent did not wait for Ask to return")
	default:
	}
	close(f.dying)
	if <-early {
		t.Fatal("StopAgent returned before Ask returned")
	}
}

// How long StopAgent waits, by a clock of its own (the questions are played: with the store
// there is no such clock).
func TestAskStopAgentWaits(t *testing.T) {
	for name, c := range map[string]struct {
		asked bool
		dies  time.Duration // after its ctx is stopped
		want  time.Duration
	}{
		"nothing asked":      {want: 0},
		"goes in its time":   {asked: true, dies: askStopWait - time.Second, want: askStopWait - time.Second},
		"gives up after all": {asked: true, dies: time.Hour, want: askStopWait},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &Model{}
				if c.asked {
					ctx, cancel := context.WithCancel(context.Background())
					m.asks = &askRuns{cancels: map[int]context.CancelFunc{1: cancel}}
					m.asks.wg.Go(func() {
						<-ctx.Done()
						time.Sleep(c.dies)
					})
				}
				start := time.Now()
				m.StopAgent()
				if d := time.Since(start); d != c.want {
					t.Errorf("waited %s, want %s", d, c.want)
				}
				if c.asked {
					m.asks.wg.Wait() // (the clock goes on only while the test waits)
				}
			})
		})
	}
}

func TestAskAnswerControlCharactersReport(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	evil := "before \x1b]0;PWNED\x07 mid \x1b[2J\x1b[31m red \x00 nul \x9b31m c1 \x1b]8;;http://evil\x1b\\link after"
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: evil})
	raw := h.m.render()
	for _, bad := range []string{"\x1b]0;", "\x1b[2J", "\x07", "\x00", "\u009b", "\x1b]8;;http://evil"} {
		// (C1 as a character: the byte 0x9b is also inside valid UTF-8 such as 置)
		if strings.Contains(raw, bad) {
			// agentask's clean runs first in production; the TUI cleans the answer again
			t.Errorf("the screen carries %q when the Asker returns it", bad)
		}
	}
}

func TestAskDPlacesOnTheTaskAskedAboutAsAnAsanaTask(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	before := len(h.ops())
	h.openAsk("ソファを買う")
	// the list's cursor moves to another task while the prompt is open
	for i, r := range h.m.list.rows {
		if r.task != nil && r.task.GID == "t2" {
			h.m.list.cursor = i
		}
	}
	f.ans = agentask.Answer{Text: "THE ANSWER", Took: time.Second}
	ch := h.submit("q")
	f.waitStarted(t)
	if !strings.Contains(f.lastText(), "ソファを買う") {
		t.Errorf("asked about the wrong task:\n%s", f.lastText())
	}
	close(f.release)
	h.deliver(ch)
	h.key("m")
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 || cs[0].TextMD != "THE ANSWER" || cs[0].CreatedBy != desk.ByTUI {
		t.Fatalf("thread of t1: %+v (%s)", cs, h.m.status)
	}
	if got := h.threadCommentsOf("t2"); len(got) != 0 {
		t.Errorf("t2 got the answer: %+v", got)
	}
	if len(h.ops()) != before {
		t.Errorf("the outbox grew: %+v", h.ops())
	}
	if h.m.askView.phase != 0 {
		t.Error("the answer screen stayed after placing")
	}
	if !h.m.localFocused() {
		t.Errorf("an Asana task's thread is not opened after placing (overlay %v)", h.m.overlay)
	}
}

func (h *harness) threadCommentsOf(g string) []readmodel.DeskCommentRow {
	h.t.Helper()
	cs, _, err := h.m.deps.App.Query().Desk.DeskThread(context.Background(), g, 0, 100)
	if err != nil {
		h.t.Fatal(err)
	}
	return cs
}

func (h *harness) localComments(g string) []readmodel.StoryView {
	h.t.Helper()
	r, err := h.m.deps.App.Query().ReadTask(context.Background(), g)
	if err != nil || r.Task == nil {
		h.t.Fatalf("ReadTask %s: %v %+v", g, err, r)
	}
	var out []readmodel.StoryView
	for _, s := range r.Task.Stories {
		if s.Type == "comment" {
			out = append(out, s)
		}
	}
	return out
}

func TestAskDPlacesOnALocalOnlyTask(t *testing.T) {
	f := newFakeAsker()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	memo := ai.project("作業メモ")
	local := ai.task(desk.NewTask{ProjectGID: memo, Name: "ローカルの用事"})
	other := ai.task(desk.NewTask{ProjectGID: memo, Name: "別の用事"})
	h := deskHarness(t, st, 120, 40)
	h.m.deps.Agent = AgentDeps{Asker: askerOf(f), Name: "claude"}
	h.openDeskProject("作業メモ")
	before := len(h.ops())
	h.askAndAnswer(f, "ローカルの用事", agentask.Answer{Text: "LOCAL ANSWER"})
	if !strings.Contains(f.lastText(), "ローカルの用事") {
		t.Errorf("text:\n%s", f.lastText())
	}
	h.key("m")
	cs := h.localComments(local)
	if len(cs) != 1 || !strings.Contains(cs[0].Text, "LOCAL ANSWER") {
		t.Fatalf("thread: %+v (%s)", cs, h.m.status)
	}
	if cs[0].CreatedBy == nil || cs[0].CreatedBy.Name != desk.ByTUI {
		t.Errorf("author: %+v", cs[0].CreatedBy)
	}
	if len(h.localComments(other)) != 0 {
		t.Error("the other task got it")
	}
	if len(h.ops()) != before {
		t.Errorf("the outbox grew: %+v", h.ops())
	}
}

func TestAskLongAnswerIsConfirmedBeforeItIsPlaced(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: strings.Repeat("あ", desk.MaxTextLen+5)})
	h.key("m")
	if h.m.waiting.ask == nil || len(h.threadCommentsOf("t1")) != 0 {
		t.Fatalf("not asked first: %+v", h.m.waiting.ask)
	}
	if !strings.Contains(h.screen(), tTalkCut.In(i18n.Ja)) {
		t.Errorf("no question:\n%s", h.screen())
	}
	h.key("n")
	if h.m.waiting.ask != nil || len(h.threadCommentsOf("t1")) != 0 || h.m.askView.phase != askAnswered {
		t.Fatal("n placed it or closed the screen")
	}
	h.key("m")
	h.key("y")
	cs := h.threadCommentsOf("t1")
	if len(cs) != 1 || len([]rune(cs[0].TextMD)) != desk.MaxTextLen {
		t.Fatalf("placed: %d comments", len(cs))
	}
}

func TestAskExactlyMaxTextLenIsNotCut(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: strings.Repeat("a", desk.MaxTextLen)})
	h.key("m")
	if h.m.waiting.ask != nil {
		t.Fatal("asked to confirm an answer that fits")
	}
	if len(h.threadCommentsOf("t1")) != 1 {
		t.Fatalf("not placed (%s)", h.m.status)
	}
}

func TestAskTruncatedAnswerIsConfirmed(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "half an ans", Truncated: true})
	h.key("m")
	if h.m.waiting.ask == nil || len(h.threadCommentsOf("t1")) != 0 {
		t.Fatal("a truncated answer was not confirmed")
	}
	h.key("x", "m") // (keys that answer nothing)
	if len(h.threadCommentsOf("t1")) != 0 {
		t.Fatal("placed on a key other than y")
	}
	h.key("y")
	if len(h.threadCommentsOf("t1")) != 1 {
		t.Fatalf("not placed after y (%s)", h.m.status)
	}
}

func TestAskFailedAnswerCannotBePlaced(t *testing.T) {
	f := newFakeAsker()
	f.err = errors.New("agent exploded")
	f.ans = agentask.Answer{Text: "should not be put"} // (even with a Text)
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	ch := h.submit("q")
	f.waitStarted(t)
	close(f.release)
	h.deliver(ch)
	if tn := h.m.askView.openTurn(); tn == nil || tn.err == nil || !strings.Contains(h.screen(), "agent exploded") {
		t.Fatalf("the failure is not shown:\n%s", h.screen())
	}
	h.key("m")
	if len(h.threadCommentsOf("t1")) != 0 || h.m.waiting.ask != nil || !h.m.showing(overlayAsk) {
		t.Error("m worked on a failed answer")
	}
	if strings.Contains(h.footer(), tFootPutLocal.In(i18n.Ja)) {
		t.Error("the failed screen offers m")
	}
}

func TestAskEmptyAnswerCannotBePlaced(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: " \n\t "})
	h.key("m")
	if len(h.threadCommentsOf("t1")) != 0 || !h.m.showing(overlayAsk) {
		t.Errorf("an empty answer was placed (%s)", h.m.status)
	}
}

func TestAskFailedPlaceKeepsTheAnswerScreen(t *testing.T) {
	f := newFakeAsker()
	st := fixtureStore(t)
	ai := newDeskWriter(t, st, "mcp:claude-code", testNow.Add(-2*time.Minute))
	memo := ai.project("作業メモ")
	local := ai.task(desk.NewTask{ProjectGID: memo, Name: "消される用事"})
	h := deskHarness(t, st, 120, 40)
	h.m.deps.Agent = AgentDeps{Asker: askerOf(f), Name: "claude"}
	h.openDeskProject("作業メモ")
	h.askAndAnswer(f, "消される用事", agentask.Answer{Text: "KEEP ME"})
	if _, err := ai.d.DeleteTask(context.Background(), local); err != nil { // another process deletes it
		t.Fatal(err)
	}
	h.key("m")
	if !h.m.showing(overlayAsk) || h.m.askView.phase != askAnswered || h.m.askView.placing {
		t.Fatalf("the answer screen is gone or stuck: %+v", h.m.askView)
	}
	if !strings.Contains(h.m.status, "置けませんでした") {
		t.Errorf("status: %q", h.m.status)
	}
	if !strings.Contains(h.screen(), "KEEP ME") {
		t.Errorf("the answer is not on the screen:\n%s", h.screen())
	}
}

func TestAskNoAgentSaysSo(t *testing.T) {
	for name, a := range map[string]func() (agentask.Asker, error){
		"nil":     nil,
		"error":   func() (agentask.Asker, error) { return nil, errors.New("refused setting X") },
		"nil,nil": func() (agentask.Asker, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := agentHarness(t, a)
			h.selectTaskNamed("ソファを買う")
			h.key("@")
			if h.m.askWin != nil || h.m.prompt.ask.task != "" || h.m.showing(overlayAsk) {
				t.Fatal("a prompt opened without an agent")
			}
			want := "[agent]"
			if name == "error" {
				want = "refused setting X"
			}
			if !strings.Contains(h.m.status, want) {
				t.Errorf("status %q lacks %q", h.m.status, want)
			}
		})
	}
}

func TestAskAgentGoneAtEnterSaysSo(t *testing.T) {
	f := newFakeAsker()
	broken := false
	h, _ := agentHarness(t, func() (agentask.Asker, error) {
		if broken {
			return nil, errors.New("setting vanished")
		}
		return f, nil
	})
	h.openAsk("ソファを買う")
	broken = true
	h.typeText("q")
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil && h.m.showing(overlayAsk) {
		t.Fatal("asked without an agent")
	}
	if !strings.Contains(h.m.status, "setting vanished") || f.calls() != 0 {
		t.Errorf("status %q", h.m.status)
	}
}

func TestAskWaitsForTheDetailsBeingFetched(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	h.m.detail.fetchingFor = "t1"
	ch := h.submit("q")
	if h.asking() || f.calls() != 0 {
		t.Fatal("asked before the details came")
	}
	if !h.m.askView.waitFetch || h.m.askView.phase != askWaiting {
		t.Fatalf("not waiting for the fetch: %+v", h.m.askView)
	}
	// the details of another task come: still waiting
	_, cmd := h.m.Update(detailFetchedMsg{gid: "t2"})
	if cmd != nil {
		h.spawn(cmd)
	}
	if h.asking() || f.calls() != 0 {
		t.Fatal("asked on another task's details")
	}
	_, cmd = h.m.Update(detailFetchedMsg{gid: "t1"})
	h.spawn(cmd)
	f.waitStarted(t)
	if h.m.askView.waitFetch {
		t.Error("still waitFetch")
	}
	if !strings.Contains(f.lastText(), "ソファを買う") {
		t.Errorf("text:\n%s", f.lastText())
	}
	if strings.Contains(f.lastText(), "キャッシュのもの") {
		t.Errorf("the text says stale though the fetch worked:\n%s", f.lastText())
	}
	close(f.release)
	_ = ch
}

func TestAskFetchFailureMakesTheTextSayCache(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	h.m.detail.fetchingFor = "t1"
	h.submit("q")
	_, cmd := h.m.Update(detailFetchedMsg{gid: "t1", err: errors.New("offline")})
	h.spawn(cmd)
	f.waitStarted(t)
	if !strings.Contains(f.lastText(), "キャッシュのもの") {
		t.Errorf("the text does not say it is the cache's:\n%s", f.lastText())
	}
	close(f.release)
}

func TestAskEscWhileWaitingForDetailsNeverAsks(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	h.m.detail.fetchingFor = "t1"
	h.submit("q")
	h.key("esc")
	_, cmd := h.m.Update(detailFetchedMsg{gid: "t1"})
	h.spawn(cmd)
	if h.asking() || f.calls() != 0 || h.m.showing(overlayAsk) {
		t.Errorf("a cancelled question was asked (calls %d)", f.calls())
	}
}

func TestAskAgainReopensThePromptForTheSameTask(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "x"})
	h.askOn()
	// (the conversation stays under the prompt: Esc there goes back to it; Issue #262)
	if h.m.prompt.mode != promptAsk || h.m.prompt.ask.task != "t1" || h.m.prompt.ask.chat == "" {
		t.Fatalf("a: %+v", h.m.prompt.ask.task)
	}
}

func TestAskSecondQuestionAfterTheFirstIsDropped(t *testing.T) {
	f := newFakeAsker()
	f.ans = agentask.Answer{Text: "SECOND"}
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	first := h.submit("one")
	f.waitStarted(t)
	h.key("esc")
	f.waitReturned(t)
	// asked again at once: the first is out of the way (its goroutine returned)
	h.openAsk("ソファを買う")
	second := h.submit("two")
	f.waitStarted(t)
	close(f.release)
	h.deliver(first) // the old, stopped result must not replace the new question
	if h.m.askView.phase != askWaiting && h.m.askView.phase != askAnswered {
		t.Fatalf("phase %v", h.m.askView.phase)
	}
	h.deliver(second)
	if tn := h.m.askView.openTurn(); h.m.askView.phase != askAnswered || tn == nil || tn.answer != "SECOND" || tn.question != "two" {
		t.Fatalf("%+v", h.m.askView)
	}
}

func TestAskAnswerScrollKeysDoNotPanic(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: strings.Repeat("line\n\n", 200)})
	for _, k := range []string{"j", "j", "k", "k", "k", "g", "ctrl+f", "ctrl+f", "q"} {
		h.key(k)
		_ = h.screen()
	}
	if h.m.showing(overlayAsk) {
		t.Error("q did not close")
	}
}
