package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/store"
)

// A place another process hands the running TUI (asagao open; Issue #297 design.md 2 章).

// arriveClock is a clock the tests move.
type arriveClock struct{ t time.Time }

func (c *arriveClock) now() time.Time      { return c.t }
func (c *arriveClock) add(d time.Duration) { c.t = c.t.Add(d) }
func ctrlO() tea.KeyPressMsg               { return tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl} }
func cliOpen(s StartAt) OpenRequest        { return OpenRequest{From: "cli", StartAt: s} }
func agentOpen(name string, s StartAt) OpenRequest {
	return OpenRequest{From: "mcp:" + name, StartAt: s}
}

// arriveHarness is a harness over st whose clock moves (c), set 1 minute after the start
// (no key pressed lately).
func arriveHarness(t *testing.T, st *store.Store) (*harness, *arriveClock) {
	t.Helper()
	h := startHarness(t, st, StartAt{}, nil, false, nil)
	c := &arriveClock{t: testNow}
	h.m.deps.Now = c.now
	c.add(time.Minute)
	return h, c
}

// arrive sends the TUI req (received now) and returns its answer.
func (h *harness) arrive(req OpenRequest) string {
	h.t.Helper()
	if req.At.IsZero() {
		req.At = h.m.deps.Now()
	}
	reply := make(chan string, 1)
	h.send(Arrived(req, reply))
	select {
	case s := <-reply:
		return s
	default:
		h.t.Fatal("no answer")
	}
	return ""
}

func TestArriveMovesToTask(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if h.m.currentProject() != "1002" || h.selected() != "601" || h.m.focus != paneDetail {
		t.Fatalf("project %q selected %q focus %v", h.m.currentProject(), h.selected(), h.m.focus)
	}
	if !strings.HasPrefix(h.m.status, "外から開きました: ") || !strings.Contains(h.m.status, "実家 を開きました") {
		t.Errorf("status %q", h.m.status)
	}
	if h.m.arrive.held != nil {
		t.Error("held as well")
	}
}

func TestArriveProjectAndView(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h, _ := arriveHarness(t, st)
	if got := h.arrive(cliOpen(StartAt{Project: " 新居 "})); got != OpenOpened || h.m.currentProject() != "1001" {
		t.Fatalf("%q %q", got, h.m.currentProject())
	}
}

// The keys right after moving are dropped: x does not complete the task moved to.
func TestArriveSettleDropsKeys(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h, c := arriveHarness(t, st)
	h.arrive(cliOpen(StartAt{Task: "601"}))
	h.key("x")
	if n := len(h.ops()); n != 0 {
		t.Fatalf("x right after moving queued %d", n)
	}
	if h.selected() != "601" || h.m.focus != paneDetail {
		t.Fatalf("selected %q focus %v", h.selected(), h.m.focus)
	}
	c.add(500 * time.Millisecond)
	h.key("x") // (after it: taken)
	if n := len(h.ops()); n != 1 {
		t.Fatalf("x after the settle queued %d", n)
	}
}

// A second place within a second of moving is held (no flicker).
func TestArriveAgainWithinASecondHeld(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.arrive(cliOpen(StartAt{Task: "601"}))
	c.add(500 * time.Millisecond)
	if got := h.arrive(cliOpen(StartAt{Project: "1001"})); got != OpenHeld || h.m.currentProject() != "1002" {
		t.Fatalf("%q %q", got, h.m.currentProject())
	}
	c.add(time.Second)
	h.send(ctrlO())
	if h.m.currentProject() != "1001" || h.m.arrive.held != nil {
		t.Fatalf("ctrl+o: %q held %+v", h.m.currentProject(), h.m.arrive.held)
	}
}

// With tasks marked (and no input open), ctrl+o reaches the shortcuts too: it does not
// move, and the marks stay.
func TestArriveCtrlOWhileMarked(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.arrive(cliOpen(StartAt{Task: "601"}))
	c.add(3 * time.Second)
	h.m.list.marked = map[string]bool{"601": true}
	if got := h.arrive(cliOpen(StartAt{Project: "1001"})); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	c.add(3 * time.Second)
	h.send(ctrlO())
	if h.m.currentProject() != "1002" || !h.m.list.marked["601"] || h.m.arrive.held == nil {
		t.Fatalf("moved %q marked %v held %v", h.m.currentProject(), h.m.list.marked, h.m.arrive.held != nil)
	}
}

// Bringing the tab to the front (a launcher does it just before open) is not typing: the
// place opened right after it moves. It is still the TUI's last input for choosing it.
func TestArriveAfterFocusMoves(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	c.add(10 * time.Second)
	h.send(tea.FocusMsg{})
	c.add(100 * time.Millisecond)
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if h.m.deps.LastInput != nil && h.m.deps.LastInput.Load() != c.now().Add(-100*time.Millisecond).Unix() {
		t.Errorf("last input %d", h.m.deps.LastInput.Load())
	}
}

// What an agent asks is held, the user not writing anything; ctrl+o moves, naming it.
func TestArriveAgentHeld(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	if got := h.arrive(agentOpen("claude", StartAt{Task: "601"})); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	if h.m.currentProject() == "1002" {
		t.Fatal("moved")
	}
	if f := h.footer(); !strings.Contains(f, "↪") || !strings.Contains(f, "ctrl+o") {
		t.Errorf("footer %q", f)
	}
	h.send(ctrlO())
	if h.m.currentProject() != "1002" || !strings.HasPrefix(h.m.status, "claude から: ") {
		t.Fatalf("project %q status %q", h.m.currentProject(), h.m.status)
	}
	if strings.Contains(h.footer(), "↪") {
		t.Error("the mark stays")
	}
}

// A key within 2 seconds: held (a key being typed does not act on the screen replaced).
func TestArriveWhileTypingHeld(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.key("j")
	c.add(1500 * time.Millisecond)
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	c.add(time.Second)
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Fatalf("after 2.5s: %q", got)
	}
}

// Received while the loop was stopped (an editor): held, asked once the editor closes.
func TestArriveLateAfterEditorAsks(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.m.editorOpen = true
	req := cliOpen(StartAt{Task: "601"})
	req.At = c.now().Add(-3 * time.Second)
	if got := h.arrive(req); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	h.send(editorDoneMsg{msg: statusMsg("")})
	if h.m.arrive.askFor == nil || !strings.Contains(h.footer(), "移りますか (y/N)") {
		t.Fatalf("not asked: %q", h.footer())
	}
	h.key("y") // (within 0.4s: dropped)
	if h.m.arrive.askFor == nil {
		t.Fatal("y right after the question was taken")
	}
	c.add(500 * time.Millisecond)
	h.key("y")
	if h.m.currentProject() != "1002" || h.m.arrive.held != nil {
		t.Fatalf("y: %q", h.m.currentProject())
	}
	// late with nothing open: only the mark
	c.add(time.Minute)
	req.At = c.now().Add(-3 * time.Second)
	req.StartAt = StartAt{Project: "1001"}
	h.arrive(req)
	h.send(statusMsg(""))
	if h.m.arrive.askFor != nil || h.m.arrive.held == nil {
		t.Errorf("late, nothing open: asked %v held %v", h.m.arrive.askFor, h.m.arrive.held)
	}
}

// A comment being written: held; the comment is kept; once it closes the question;
// n keeps the mark, ctrl+o moves later.
func TestArriveWhileCommenting(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	h, c := arriveHarness(t, st)
	h.openProject("1001")
	c.add(time.Minute)
	h.key("c")
	for _, r := range "途中" {
		h.key(string(r))
	}
	c.add(time.Minute)
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
	if h.m.prompt.mode != promptComment || h.m.prompt.area.Value() != "途中" {
		t.Fatalf("the comment was not kept: %v %q", h.m.prompt.mode, h.m.prompt.area.Value())
	}
	if !strings.Contains(h.footer(), "↪") {
		t.Errorf("no mark: %q", h.footer())
	}
	h.key("esc")
	if h.m.arrive.askFor == nil {
		t.Fatal("not asked")
	}
	c.add(time.Second)
	h.key("n")
	if h.m.currentProject() != "1001" || h.m.arrive.held == nil || h.m.arrive.askFor != nil {
		t.Fatalf("n: %q held %v", h.m.currentProject(), h.m.arrive.held)
	}
	c.add(time.Second)
	h.send(ctrlO())
	if h.m.currentProject() != "1002" {
		t.Fatalf("ctrl+o: %q", h.m.currentProject())
	}
}

// A newer place takes the held one's place; one held 10 minutes is dropped.
func TestArriveHeldReplacedAndForgotten(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.arrive(agentOpen("claude", StartAt{Task: "601"}))
	h.arrive(agentOpen("claude", StartAt{Project: "1001"}))
	if a := h.m.arrive.held; a == nil || a.want.Project != "1001" {
		t.Fatalf("held %+v", a)
	}
	c.add(11 * time.Minute)
	h.send(statusMsg(""))
	if h.m.arrive.held != nil {
		t.Fatal("kept past 10 minutes")
	}
	h.send(ctrlO())
	if h.m.currentProject() == "1001" || !strings.Contains(h.m.status, "届いている開く先はありません") {
		t.Errorf("ctrl+o: %q %q", h.m.currentProject(), h.m.status)
	}
}

// A place that arrives before the sidebar was read is opened once it is.
func TestArriveBeforeScopes(t *testing.T) {
	t.Parallel()
	st := viewsStore(t)
	d := onStore(st, Deps{Now: func() time.Time { return testNow }})
	h := &harness{t: t, m: New(context.Background(), d)}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	h.run(h.m.Init())
	if h.m.currentProject() != "1002" || h.selected() != "601" {
		t.Fatalf("project %q selected %q", h.m.currentProject(), h.selected())
	}
}

// Values of the wrong form, or of an unknown sender, are refused and show nothing.
func TestArriveRefusesBadValues(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	status := h.m.status
	for _, r := range []OpenRequest{
		{From: "cli"},
		{From: "cli", StartAt: StartAt{Task: "local:1"}},
		{From: "cli", StartAt: StartAt{Project: "a\x1b[2Jb"}},
		{From: "cli", StartAt: StartAt{Project: "a\nb"}},
		{From: "cli", StartAt: StartAt{View: "v"}},
		{From: "cli", StartAt: StartAt{Project: strings.Repeat("a", StartArgMax+1)}},
		{From: "cli", StartAt: StartAt{Task: "601"}, Approval: tuiApvID},
		{From: "cli", Approval: tuiApvID + "#1"},
		{From: "cli", Approval: "apv_short"},
		{From: "tui", StartAt: StartAt{Task: "601"}},
		{From: "cli:agent", StartAt: StartAt{Task: "601"}},
		{From: "mcp:", StartAt: StartAt{Task: "601"}},
		{From: "mcp:a\x1bb", StartAt: StartAt{Task: "601"}},
		{From: "mcp:a\nb", StartAt: StartAt{Task: "601"}},
		{From: "", StartAt: StartAt{Task: "601"}},
	} {
		if got := h.arrive(r); got != OpenBadTarget {
			t.Errorf("%+v: %q", r, got)
		}
	}
	if h.m.status != status || h.m.arrive.held != nil || h.m.currentProject() == "1002" {
		t.Errorf("shown: %q held %+v", h.m.status, h.m.arrive.held)
	}
}

func TestArriveLastInputWritten(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	var last atomic.Int64
	h.m.deps.LastInput = &last
	h.key("j")
	if last.Load() != c.now().Unix() {
		t.Fatalf("key: %d", last.Load())
	}
	c.add(5 * time.Second)
	h.send(tea.FocusMsg{})
	if last.Load() != c.now().Unix() {
		t.Fatalf("focus: %d", last.Load())
	}
	if !h.m.View().ReportFocus {
		t.Error("focus not reported")
	}
}

// Every overlay and every input is sorted into what is being written (held) and what may
// be closed (design.md 2.2): a new one not sorted fails here.
func TestArriveComposingTable(t *testing.T) {
	t.Parallel()
	writing := map[overlayKind]bool{
		overlayNone: false, overlayMenu: false, overlayHelp: false, overlayWaiting: false, overlayStatuses: false,
		overlayOverview: false, overlayGoals: false, overlayPullReviews: false,
		overlayAsk: true, overlayChatList: false, overlayProposals: false,
	}
	h, _ := arriveHarness(t, viewsStore(t))
	for k := overlayNone; k < overlayEnd; k++ {
		want, ok := writing[k]
		if !ok {
			t.Errorf("overlay %d is not sorted", k)
			continue
		}
		h.m.overlay = k
		if got := h.m.composing(); got != want {
			t.Errorf("overlay %d: composing %v", k, got)
		}
		if h.m.unsaved() { // (a screen by itself has nothing that ending loses; asagao quit)
			t.Errorf("overlay %d: unsaved", k)
		}
	}
	h.m.overlay = overlayNone
	for k := promptNone + 1; k < promptEnd; k++ {
		h.m.prompt.mode = k
		if !h.m.composing() || !h.m.unsaved() {
			t.Errorf("prompt %d is not being written", k)
		}
	}
	h.m.prompt.mode = promptNone
	if h.m.composing() {
		t.Fatal("nothing open is composing")
	}
}

// Each thing being written holds what arrives, and is not broken by it.
func TestArriveComposingStates(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(m *Model){
		"search":       func(m *Model) { m.search.active = true },
		"picker":       func(m *Model) { m.picker = &picker{kind: pickLocalAssignee, title: "担当"} },
		"bulk ask":     func(m *Model) { m.bulkAsk = &bulkPlan{} },
		"apv ask":      func(m *Model) { m.apv.ask = []string{tuiApvID} },
		"apv asking":   func(m *Model) { m.apv.asking = true },
		"apv picked":   func(m *Model) { m.apv.picked = map[string]bool{tuiApvID: true} },
		"marked":       func(m *Model) { m.list.marked = map[string]bool{"501": true} },
		"editor":       func(m *Model) { m.editorOpen = true },
		"passkeys":     func(m *Model) { m.wk = &webKeys{} },
		"ask overlay":  func(m *Model) { m.overlay = overlayAsk },
		"proposals y":  func(m *Model) { m.overlay = overlayProposals; m.proposals.confirm = true },
		"chat list y":  func(m *Model) { m.overlay = overlayChatList; m.chatList.confirm = true },
		"anchor space": func(m *Model) { m.openAnchor("601", "t"); m.anchorView.space = true },
		"approving":    func(m *Model) { m.overlay = overlayWaiting; m.apv.screen = &approvalView{approving: true} },
		"apv number":   func(m *Model) { m.overlay = overlayWaiting; m.apv.screen = &approvalView{ask: "e"} },
		"apv draft":    func(m *Model) { m.overlay = overlayWaiting; m.apv.screen = &approvalView{edit: &apvEdit{}} },
		"apv exclude":  func(m *Model) { m.overlay = overlayWaiting; m.apv.screen = &approvalView{excludeAll: true} },
		"apv busy":     func(m *Model) { m.overlay = overlayWaiting; m.apv.screen = &approvalView{busy: true} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := arriveHarness(t, viewsStore(t))
			set(h.m)
			if !h.m.composing() {
				t.Fatal("not composing")
			}
			if got := h.arrive(cliOpen(StartAt{Task: "601"})); got != OpenHeld || h.m.arrive.held == nil || !h.m.arrive.held.ask {
				t.Fatalf("answer %q held %+v", got, h.m.arrive.held)
			}
			if !h.m.composing() || h.m.currentProject() == "1002" {
				t.Fatal("what was being written was closed")
			}
		})
	}
	// the approval's screen being read, nothing more: closed when moving
	h, _ := arriveHarness(t, viewsStore(t))
	h.m.overlay, h.m.apv.screen = overlayWaiting, &approvalView{}
	if h.m.composing() {
		t.Error("an approval read is composing")
	}
}

// --approval: the approvals open with the cursor on it, nothing chosen; a does not approve
// it until the user chose it; the keys that decide are not taken for a second.
func TestArriveApproval(t *testing.T) {
	t.Parallel()
	h, st := splitHarness(t, 140, 40)
	h.key("esc")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	if got := h.arrive(StartAt{}.withApproval(tuiApvID2)); got != OpenOpened {
		t.Fatalf("answer %q", got)
	}
	if !h.m.showApprovals() || h.m.cursorApprovalID() != tuiApvID2 || h.m.apv.chosen != "" || h.m.apv.armed != "" {
		t.Fatalf("cursor %q chosen %q armed %q", h.m.cursorApprovalID(), h.m.apv.chosen, h.m.apv.armed)
	}
	if !strings.Contains(h.m.status, "外から承認待ち apv_") {
		t.Errorf("status %q", h.m.status)
	}
	c.add(500 * time.Millisecond)
	h.key("a") // (within the second: not taken)
	c.add(time.Second)
	h.key("a")
	if approvalState(t, st, tuiApvID2) != approval.StateAwaiting || !strings.Contains(h.m.status, "中身を見てから") {
		t.Fatalf("a approved it: %q %q", approvalState(t, st, tuiApvID2), h.m.status)
	}
	h.key("k")
	if h.m.apv.want != "" || h.m.apv.chosen == "" {
		t.Errorf("k did not choose: want %q chosen %q", h.m.apv.want, h.m.apv.chosen)
	}
}

// An approval not awaiting is said, the cursor left at the top.
func TestArriveApprovalMissing(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 140, 40)
	h.key("esc")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.arrive(StartAt{}.withApproval("apv_zzzzzzzzzzzzzzzzzzzz"))
	if h.m.apv.want != "" || h.m.apv.cursor != 0 || !strings.Contains(h.m.status, "は承認待ちにありません") {
		t.Fatalf("want %q cursor %d status %q", h.m.apv.want, h.m.apv.cursor, h.m.status)
	}
}

// --approval while the approvals are shown: held.
func TestArriveApprovalWhileLooking(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 140, 40)
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	if got := h.arrive(StartAt{}.withApproval(tuiApvID2)); got != OpenHeld {
		t.Fatalf("answer %q", got)
	}
}

func (s StartAt) withApproval(id string) OpenRequest {
	return OpenRequest{From: "cli", StartAt: s, Approval: id}
}

func TestCheckStart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		s  StartAt
		ok bool
	}{
		{StartAt{Task: "1203455468597469"}, true},
		{StartAt{Task: "desk:01JG0000000000000000000000"}, true},
		{StartAt{Task: "gh:PVTI_lADOAbc"}, true},
		{StartAt{Project: "窓口", View: "今週"}, true},
		{StartAt{Task: "local:1"}, false},
		{StartAt{Task: "gh:new:1"}, false},
		{StartAt{Task: "名前"}, false},
		{StartAt{View: "v"}, false},
		{StartAt{Project: " "}, false},
		{StartAt{Project: "a\tb"}, false},
		{StartAt{Project: "a‮b"}, false},
		{StartAt{Project: strings.Repeat("a", StartArgMax)}, true},
		{StartAt{Project: strings.Repeat("a", StartArgMax+1)}, false},
	} {
		if err := CheckStart(c.s); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
}
