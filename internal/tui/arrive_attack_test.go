package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/approval"
)

// Attacks on the place another process hands the TUI (Issue #297, arrive.go).

// The editor reports an error (or never starts): editorOpen goes down, and what arrived
// meanwhile is asked about.
func TestArriveAttackEditorErrorLowersEditorOpen(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	var done func(error) tea.Msg
	h.m.deps.RunEditor = func(path string, d func(error) tea.Msg) tea.Cmd {
		done = d
		return func() tea.Msg { return nil }
	}
	cmd := h.m.runEditor("x", func(err error) tea.Msg { return statusMsg("") })
	if cmd == nil || !h.m.editorOpen || !h.m.composing() {
		t.Fatal("editor not marked open")
	}
	h.arrive(cliOpen(StartAt{Task: "601"}))
	if h.m.arrive.held == nil || !h.m.arrive.held.ask {
		t.Fatal("not held with ask")
	}
	h.send(done(errors.New("editor failed")))
	if h.m.editorOpen || h.m.arrive.askFor == nil {
		t.Fatalf("editorOpen %v askFor %v", h.m.editorOpen, h.m.arrive.askFor)
	}
	c.add(time.Second)
	h.key("n")
	if h.m.composing() {
		t.Error("still composing after n")
	}

	// an editor that does not start (nil command): never marked open
	h.m.deps.RunEditor = func(string, func(error) tea.Msg) tea.Cmd { return nil }
	if h.m.runEditor("x", nil); h.m.editorOpen {
		t.Error("marked open without a command")
	}
}

// The keys after moving do not reach the old operations (c completes, enter, d, x, clicks).
func TestArriveAttackSettleLeaks(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"x", "c", "d", "enter", "a", "e", "y", "space", "n", "/", "@"} {
		h, c := arriveHarness(t, viewsStore(t))
		h.arrive(cliOpen(StartAt{Task: "601"}))
		c.add(399 * time.Millisecond)
		h.key(k)
		if n := len(h.ops()); n != 0 || h.m.composing() || h.m.search.active {
			t.Errorf("key %q within the settle: ops %d composing %v", k, n, h.m.composing())
		}
	}
	h, c := arriveHarness(t, viewsStore(t))
	h.arrive(cliOpen(StartAt{Task: "601"}))
	c.add(100 * time.Millisecond)
	h.send(tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseLeft})
	h.send(tea.MouseWheelMsg{X: 3, Y: 3, Button: tea.MouseWheelDown})
	if h.selected() != "601" {
		t.Errorf("mouse moved the selection: %q", h.selected())
	}
	c.add(300 * time.Millisecond) // exactly 400ms: taken
	h.key("x")
	if n := len(h.ops()); n != 1 {
		t.Errorf("x at 400ms queued %d", n)
	}
}

// The question's own settle: the key typed within 0.4s is dropped, whatever it is; any
// key but y declines and moves nowhere.
func TestArriveAttackAskKeys(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"enter", "esc", "Y", "n", " ", "x"} {
		h, c := arriveHarness(t, viewsStore(t))
		h.m.editorOpen = true
		h.arrive(cliOpen(StartAt{Task: "601"}))
		h.send(editorDoneMsg{msg: statusMsg("")})
		if h.m.arrive.askFor == nil {
			t.Fatal("not asked")
		}
		h.key("y")
		c.add(time.Second)
		h.key(k)
		if h.m.currentProject() == "1002" || h.m.arrive.askFor != nil || len(h.ops()) != 0 {
			t.Errorf("%q: project %q askFor %v ops %d", k, h.m.currentProject(), h.m.arrive.askFor, len(h.ops()))
		}
	}
}

// The edges of each time.
func TestArriveAttackBoundaries(t *testing.T) {
	t.Parallel()
	open := func(h *harness, req OpenRequest) string { return h.arrive(req) }
	// late: 1500ms is not late, 1501ms is
	h, c := arriveHarness(t, viewsStore(t))
	req := cliOpen(StartAt{Task: "601"})
	req.At = c.now().Add(-1501 * time.Millisecond)
	if got := open(h, req); got != OpenHeld {
		t.Errorf("1501ms late: %q", got)
	}
	h, c = arriveHarness(t, viewsStore(t))
	req.At = c.now().Add(-1500 * time.Millisecond)
	if got := open(h, req); got != OpenOpened {
		t.Errorf("1500ms late: %q", got)
	}
	// typing: 2s exactly opens, 1999ms holds
	h, c = arriveHarness(t, viewsStore(t))
	h.key("j")
	c.add(1999 * time.Millisecond)
	if got := open(h, cliOpen(StartAt{Task: "601"})); got != OpenHeld {
		t.Errorf("1999ms after a key: %q", got)
	}
	h, c = arriveHarness(t, viewsStore(t))
	h.key("j")
	c.add(2 * time.Second)
	if got := open(h, cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Errorf("2s after a key: %q", got)
	}
	// the focus is not typing (a launcher brings the tab to the front just before open)
	h, c = arriveHarness(t, viewsStore(t))
	h.send(tea.FocusMsg{})
	c.add(time.Second)
	if got := open(h, cliOpen(StartAt{Task: "601"})); got != OpenOpened {
		t.Errorf("1s after focus: %q", got)
	}
	// again: 999ms holds, 1s opens
	h, c = arriveHarness(t, viewsStore(t))
	open(h, cliOpen(StartAt{Task: "601"}))
	c.add(999 * time.Millisecond)
	if got := open(h, cliOpen(StartAt{Project: "1001"})); got != OpenHeld {
		t.Errorf("999ms after moving: %q", got)
	}
	c.add(time.Millisecond)
	if got := open(h, cliOpen(StartAt{Project: "1001"})); got != OpenOpened {
		t.Errorf("1s after moving: %q", got)
	}
	// keep: exactly 10 minutes is kept, a nanosecond more is dropped
	h, c = arriveHarness(t, viewsStore(t))
	h.arrive(agentOpen("claude", StartAt{Task: "601"}))
	c.add(10 * time.Minute)
	h.send(statusMsg(""))
	if h.m.arrive.held == nil {
		t.Error("dropped at exactly 10 minutes")
	}
	c.add(time.Nanosecond)
	h.send(statusMsg(""))
	if h.m.arrive.held != nil {
		t.Error("kept past 10 minutes")
	}
}

// A sender that lies about itself.
func TestArriveAttackFrom(t *testing.T) {
	t.Parallel()
	bad := []string{"cli\n", "cli ", " cli", "CLI", "mcp:", "mcp: ", "mcp:\t", "mcp:a\rb", "mcp:" + strings.Repeat("a", maxFromName+1),
		"mcp:a‮b", "mcp:\x9b2J", "mcp:\x00", "mcp\n", "MCP:x", "cli:", "mcp::"}
	for _, from := range bad[:len(bad)-1] {
		h, _ := arriveHarness(t, viewsStore(t))
		if got := h.arrive(OpenRequest{From: from, StartAt: StartAt{Task: "601"}}); got != OpenBadTarget || h.m.arrive.held != nil {
			t.Errorf("%q: %q held %v", from, got, h.m.arrive.held)
		}
	}
	// the longest name is held and never makes the bottom line spill or carry controls
	h, c := arriveHarness(t, viewsStore(t))
	name := strings.Repeat("あ", maxFromName/3)
	if got := h.arrive(agentOpen(name, StartAt{Task: "601"})); got != OpenHeld {
		t.Fatalf("long name: %q", got)
	}
	if got := h.arrive(OpenRequest{From: "mcp:" + strings.Repeat("a", maxFromName), StartAt: StartAt{Task: "601"}}); got != OpenHeld {
		t.Fatalf("128 bytes: %q", got)
	}
	c.add(time.Second)
	h.send(ctrlO())
	if strings.ContainsAny(h.m.status, "\x1b\r") || strings.Contains(h.m.status, strings.Repeat("a", maxFromName)) {
		t.Errorf("status %q", h.m.status)
	}
	// the agent's own name is not mistaken for the CLI: "mcp" alone is an agent
	h, _ = arriveHarness(t, viewsStore(t))
	if got := h.arrive(OpenRequest{From: "mcp", StartAt: StartAt{Task: "601"}}); got != OpenHeld {
		t.Errorf("mcp: %q", got)
	}
}

// What is held shows only safe text, however long.
func TestArriveAttackFooterSafe(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	long := strings.Repeat("プ", 80)
	h.arrive(agentOpen("claude", StartAt{Project: long}))
	for _, w := range []int{20, 40, 80, 140} {
		h.send(tea.WindowSizeMsg{Width: w, Height: 30})
		f := h.footer()
		if strings.ContainsAny(f, "\x1b\r\n") {
			t.Errorf("width %d: %q", w, f)
		}
	}
	h.m.arrive.held.want.Project = "a\x1b[2Jb\nc"
	h.m.arrive.askFor = h.m.arrive.held
	if f := ansi.Strip(h.m.arriveFooter("")); strings.ContainsAny(f, "\x1b\n") {
		t.Errorf("footer %q", f)
	}
}

// What was held is replaced by a newer one (agent over cli, cli over agent), and an agent's
// place never turns into a question once what was written closed.
func TestArriveAttackReplace(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.m.search.active = true
	h.arrive(cliOpen(StartAt{Task: "601"}))
	if a := h.m.arrive.held; a == nil || !a.ask {
		t.Fatal("not held with ask")
	}
	h.arrive(agentOpen("claude", StartAt{Project: "1001"}))
	if a := h.m.arrive.held; a == nil || a.want.Project != "1001" || a.ask {
		t.Fatalf("held %+v", a)
	}
	h.m.search.active = false
	h.send(statusMsg(""))
	if h.m.arrive.askFor != nil {
		t.Error("an agent's place was asked about")
	}
	// ctrl+o while a question is asked declines it (not moves)
	c.add(time.Minute)
	h.m.search.active = true
	h.arrive(cliOpen(StartAt{Task: "601"}))
	h.m.search.active = false
	h.send(statusMsg(""))
	if h.m.arrive.askFor == nil {
		t.Fatal("not asked")
	}
	// a place arriving while the question stands replaces the held one, not the question
	h.arrive(cliOpen(StartAt{Project: "1001"}))
	if h.m.arrive.askFor == nil || h.m.arrive.askFor.want.Task != "601" {
		t.Errorf("question changed: %+v", h.m.arrive.askFor)
	}
	c.add(time.Second)
	h.key("y")
	if h.m.currentProject() != "1002" {
		t.Errorf("y: %q", h.m.currentProject())
	}
	if h.m.arrive.held == nil || h.m.arrive.held.want.Project != "1001" {
		t.Errorf("the newer one was lost: %+v", h.m.arrive.held)
	}
}

// ctrl+o typed into something being written is the input's, not a move.
func TestArriveAttackCtrlOWhileWriting(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.arrive(agentOpen("claude", StartAt{Task: "601"}))
	c.add(time.Second)
	h.key("/")
	h.send(ctrlO())
	if h.m.currentProject() == "1002" || h.m.arrive.held == nil {
		t.Errorf("moved while searching: %q", h.m.currentProject())
	}
}

// --approval: every key that decides is dropped for a second; nothing is approved,
// discarded or opened; once it has passed, a still does not approve what was not chosen.
func TestArriveAttackApprovalKeys(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"a", "enter", "d", "x", "e", "y", "space"} {
		h, st := splitHarness(t, 140, 40)
		h.key("esc")
		c := &arriveClock{t: testNow.Add(time.Minute)}
		h.m.deps.Now = c.now
		h.arrive(StartAt{}.withApproval(tuiApvID2))
		c.add(500 * time.Millisecond) // past the 0.4s settle, within the second
		if k == "space" {
			h.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		} else {
			h.key(k)
		}
		if h.m.apv.screen != nil || h.m.apv.asking || h.m.waiting.ask != nil || len(h.m.apv.picked) != 0 || h.m.apv.queue != nil {
			t.Errorf("%q within the second: screen %v ask %v picked %v", k, h.m.apv.screen, h.m.waiting.ask, h.m.apv.picked)
		}
		for _, id := range []string{tuiApvID, tuiApvID2} {
			if approvalState(t, st, id) != approval.StateAwaiting {
				t.Errorf("%q changed %s", k, id)
			}
		}
	}
	// after the second: a only says look first, d asks about nothing it was not shown
	h, st := splitHarness(t, 140, 40)
	h.key("esc")
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.arrive(StartAt{}.withApproval(tuiApvID2))
	c.add(time.Second)
	for range 3 { // (a second apart: sendHeld does not take them otherwise)
		h.key("y")
		c.add(sendAgain)
	}
	if approvalState(t, st, tuiApvID2) != approval.StateAwaiting {
		t.Fatal("a approved what was not chosen")
	}
	// a held place arriving does not choose it either: a second --approval replaces the want
	h.arrive(StartAt{}.withApproval(tuiApvID))
	c.add(2 * time.Second)
	h.arrive(StartAt{}.withApproval(tuiApvID))
	c.add(time.Second)
	h.key("y")
	if approvalState(t, st, tuiApvID) != approval.StateAwaiting || approvalState(t, st, tuiApvID2) != approval.StateAwaiting {
		t.Error("a approved after the second --approval")
	}
}

// An approval's value that is not an ID alone is refused whatever else is set.
func TestArriveAttackApprovalValues(t *testing.T) {
	t.Parallel()
	h, _ := arriveHarness(t, viewsStore(t))
	for _, id := range []string{tuiApvID + "\n", " " + tuiApvID, strings.ToUpper(tuiApvID), tuiApvID + "#0", tuiApvID + "#1", tuiApvID + "\x1b", "apv_" + strings.Repeat("a", 500)} {
		if got := h.arrive(OpenRequest{From: "cli", Approval: id}); got != OpenBadTarget {
			t.Errorf("%q: %q", id, got)
		}
	}
	if got := h.arrive(OpenRequest{From: "cli", Approval: tuiApvID, StartAt: StartAt{View: "x"}}); got != OpenBadTarget {
		t.Errorf("approval with a view: %q", got)
	}
}

// An approval opened for moving is held while the user writes an approval's change, and
// the draft is kept.
func TestArriveAttackApprovalDraftKept(t *testing.T) {
	t.Parallel()
	h, _ := splitHarness(t, 140, 40)
	c := &arriveClock{t: testNow.Add(time.Minute)}
	h.m.deps.Now = c.now
	h.m.apv.screen = &approvalView{id: tuiApvID, edit: &apvEdit{pick: &apvPick{}}}
	for _, req := range []OpenRequest{cliOpen(StartAt{Task: "601"}), StartAt{}.withApproval(tuiApvID2)} {
		if got := h.arrive(req); got != OpenHeld {
			t.Fatalf("%+v: %q", req, got)
		}
		if h.m.apv.screen == nil || h.m.apv.screen.edit == nil || h.m.apv.screen.edit.pick == nil {
			t.Fatal("the draft was dropped")
		}
	}
}
