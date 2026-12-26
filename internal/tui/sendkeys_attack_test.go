package tui

import (
	"context"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
)

// Attacks on the keys that send and discard what waits (Issue #455, design.md 3 and 4):
// late answers, lists read again in between, questions, the unsent changes, the keys before
// and clocks that go wrong.

// press presses a printable key and gives back its command without running it, so that the
// answer comes as late as the test likes.
func (h *harness) tapKey(key string) tea.Cmd {
	h.t.Helper()
	r := []rune(key)[0]
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: r, Text: key})
	return cmd
}

// readAgain reads everything that waits again, as a sync does.
func (h *harness) readAgain() {
	h.t.Helper()
	h.run(h.m.loadWaiting())
	h.run(h.m.loadOutbox())
	h.run(h.m.loadApprovals())
	h.send(windowSize(h.m.width, h.m.height))
}

func sendingOn(t *testing.T) (*harness, *store.Store, *handClock, *onlyPort) {
	t.Helper()
	st, c := waitingStore(t), &handClock{at: boardNow}
	p := &onlyPort{st: st}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: c.now,
		Remote: connecting(func(context.Context) (app.AsanaPort, error) { return p, nil })})
	return h, st, c, p
}

// The answer to y comes late: y held before it, while it comes and after it approves one.
func TestAttackSendKeyLateResult(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"list":   (*harness).openLogin,
		"screen": func(h *harness) { h.openLogin(); h.key("enter") },
		"queue":  func(h *harness) { h.openTab(sectionApprovals); h.key("*"); h.key("y") },
		"table":  func(h *harness) { h.openLogin(); h.key("e") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		cmd := h.tapKey("y")
		if cmd == nil {
			t.Fatalf("%s: y does nothing: %s", name, h.m.status)
		}
		h.hold(c, "y", 40) // (the answer is not there yet)
		if n := approvedCount(t, st); n != 0 {
			t.Fatalf("%s: %d approved before the answer", name, n)
		}
		h.run(cmd)
		h.hold(c, "y", 40)
		h.readAgain()
		h.hold(c, "y", 40)
		if n := approvedCount(t, st); n != 1 {
			t.Errorf("%s: %d approved: %s", name, n, h.m.status)
		}
	}
}

// Everything read again, the window resized and keys that only say where they went, between
// the repeats: still one.
func TestAttackSendKeyHeldThroughReloads(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"list":   (*harness).openLogin,
		"screen": func(h *harness) { h.openLogin(); h.key("enter") },
		"queue":  func(h *harness) { h.openTab(sectionApprovals); h.key("*"); h.key("y") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		for i := range 40 {
			h.key("y")
			if i%3 == 0 {
				h.readAgain()
			}
			if i%5 == 0 {
				h.key("a") // (moved: does not count as letting go)
			}
			h.screen()
			c.at = c.at.Add(sendAgain - time.Millisecond)
		}
		if n := approvedCount(t, st); n != 1 {
			t.Errorf("%s: %d approved: %s", name, n, h.m.status)
		}
	}
}

// x asks, y answers: y held on must not go on to approve the one the cursor moved to.
func TestAttackSendKeyHeldAfterDiscardAnswer(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"list":   (*harness).openLogin,
		"screen": func(h *harness) { h.openLogin(); h.key("enter") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		h.key("x")
		h.hold(c, "x", 30) // (x held does not answer)
		if h.m.waiting.ask == nil || approved(t, st, boardApvLogin) {
			t.Fatalf("%s: x held answered: %s", name, h.m.status)
		}
		c.at = c.at.Add(time.Second)
		h.key("y")
		if !approved(t, st, boardApvLogin) { // (discarded)
			t.Fatalf("%s: y did not discard: %s", name, h.m.status)
		}
		h.screen()
		c.at = c.at.Add(500 * time.Millisecond) // (the terminal's delay before it repeats)
		h.hold(c, "y", 40)
		if n := approvedCount(t, st); n != 1 {
			t.Errorf("%s: %d decided with y held on: %s", name, n, h.m.status)
		}
	}
}

// y held from before the question can be answered never answers it: what was dropped while
// it was too soon counts.
func TestAttackSendKeyHeldFromTheOpeningOfAQuestion(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	h.ready(c)
	h.key("x")
	h.hold(c, "y", 40)
	if h.m.waiting.ask == nil || approved(t, st, boardApvLogin) {
		t.Errorf("y held answered the question: %s", h.m.status)
	}
}

// Overwriting is enter's alone, whatever else is pressed, and also for GitHub's rows.
func TestAttackConflictOnlyEnter(t *testing.T) {
	t.Parallel()
	h, st, c, p := sendingOn(t)
	h.onUnsent("top")
	h.ready(c)
	h.key("y")
	if h.m.waiting.ask == nil || !h.m.waiting.ask.enterOnly {
		t.Fatalf("no question for enter: %s", h.m.status)
	}
	for _, k := range []string{"y", "Y", "space", "a", "d", "x", "j"} {
		c.at = c.at.Add(3 * time.Second)
		h.key(k)
		h.screen()
		if h.m.waiting.ask == nil || opOf(t, st, "top").State != outbox.StateConflict || len(p.only) != 0 {
			t.Fatalf("%q answered or closed the question: %s", k, h.m.status)
		}
	}
	// the question closed with esc, and y held: it is asked again, never answered
	h.key("esc")
	h.hold(c, "y", 30)
	if opOf(t, st, "top").State != outbox.StateConflict || len(p.only) != 0 {
		t.Fatalf("overwritten: %v", p.only)
	}

	for _, both := range [][]string{{"y", "a"}, {"a", "y"}, {"y"}, {"zz"}, {}} {
		m := &Model{deps: Deps{KeyBindings: map[string][]string{settingSend: both}}}
		if !m.sendAskEnterOnly() {
			t.Errorf("waiting_send = %v: y may answer", both)
		}
	}
}

// A row of GitHub in conflict is overwritten by enter alone too.
func TestAttackConflictOfGitHubOnlyEnter(t *testing.T) {
	t.Parallel()
	h, st, _ := newGitHubHarnessWith(t, 200, 40, true)
	h.openGitHubItemField("gh:PVTI_1", "Status")
	h.key("enter")
	h.choose("● Done")
	ops := h.ops()
	if len(ops) != 1 {
		t.Fatalf("ops %v", ops)
	}
	if err := st.MarkGitHubOpConflict(context.Background(), ops[0].ID, "O_D", map[string]any{"value": "O_P"}); err != nil {
		t.Fatal(err)
	}
	c := &handClock{at: testNow.Add(time.Hour)}
	h.m.deps.Now = c.now
	h.run(h.m.loadOutbox())
	h.key("esc", "esc")
	h.openTab(sectionUnsent)
	h.ready(c)
	h.hold(c, "y", 30)
	for _, k := range []string{"y", "Y"} {
		c.at = c.at.Add(3 * time.Second)
		h.key(k)
		h.screen()
	}
	if h.m.waiting.ask == nil || h.ops()[0].State != outbox.StateConflict {
		t.Fatalf("y overwrote GitHub's: %+v (%s)", h.ops(), h.m.status)
	}
	h.key("enter")
	if got := h.ops(); len(got) == 1 && got[0].State == outbox.StateConflict {
		t.Errorf("enter did nothing: %s", h.m.status)
	}
}

// d on the proposals, marked or one shown in full, drops none.
func TestAttackOldDiscardKeyOnProposals(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"marked": func(h *harness) { h.key("*") },
		"full":   func(h *harness) { h.key("enter") },
	} {
		h, _ := talkJa(t, 160, 40)
		h.openTalk()
		h.key("enter")
		n := len(h.m.shownProposals())
		if n == 0 {
			t.Fatalf("%s: no proposals:\n%s", name, h.screen())
		}
		open(h)
		h.m.proposals.settledAt = time.Time{}
		h.key("d", "d")
		if got := len(h.m.shownProposals()); got != n || h.m.waiting.ask != nil {
			t.Errorf("%s: %d of %d left (%s):\n%s", name, got, n, h.m.status, h.screen())
		}
	}
}

// y held on a change not sent sends one.
func TestAttackSendKeyHeldSendsOne(t *testing.T) {
	t.Parallel()
	h, st, c, p := sendingOn(t)
	h.onUnsent("form")
	h.ready(c)
	n := len(h.ops())
	h.hold(c, "y", 20)
	h.readAgain()
	h.hold(c, "y", 20)
	if len(p.only) > 1 || len(h.ops()) < n-1 {
		t.Errorf("sent %v, %d changes of %d left", p.only, len(h.ops()), n)
	}
	if opOf(t, st, "top").State != outbox.StateConflict || h.m.waiting.ask != nil && !h.m.waiting.ask.enterOnly {
		t.Errorf("went on to the conflict: %s", h.m.status)
	}
}

// The keys before do nothing while an approval is being read or sent, on marked ones and on
// a question.
func TestAttackOldKeysInEveryState(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"loading": func(h *harness) { // (Prepare has not answered)
			h.openTab(sectionApprovals)
			h.key("*")
			h.tapKey("y")
		},
		"sending": func(h *harness) {
			h.openLogin()
			h.key("enter")
			h.screen()
			h.tapKey("y")
		},
		"marked":   func(h *harness) { h.openTab(sectionApprovals); h.key("*") },
		"asked":    func(h *harness) { h.openLogin(); h.key("x") },
		"tableOut": func(h *harness) { h.openLogin(); h.key("e"); h.tableOn("due_on"); h.ready2(); h.key("x") },
		"unsentMarked": func(h *harness) {
			h.onUnsent("top")
			h.key("V")
			h.onUnsent("news")
			h.key("V")
		},
		"unsentAsked": func(h *harness) { h.onUnsent("top"); h.ready2(); h.key("x") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		c.at = c.at.Add(5 * time.Second)
		h.screen()
		asked, screen := h.m.waiting.ask, h.m.apv.screen
		before, states := approvedCount(t, st), opStates(h.ops())
		for _, k := range []string{"a", "d", "a", "d"} {
			if cmd := h.tapKey(k); cmd != nil {
				h.run(cmd)
			}
			c.at = c.at.Add(5 * time.Second)
			h.screen()
		}
		if h.m.waiting.ask != asked || h.m.apv.screen != screen || h.m.apv.asking {
			t.Errorf("%s: a or d did something (%s):\n%s", name, h.m.status, h.screen())
		}
		if approvedCount(t, st) != before || opStates(h.ops()) != states {
			t.Errorf("%s: a or d changed what waits", name)
		}
	}
}

// ready2 lets the guards of the clock of a waitingHand harness pass.
func (h *harness) ready2() {
	h.screen()
	h.m.waiting.settleAt = time.Time{}
}

func opStates(ops []store.Op) string {
	s := ""
	for _, o := range ops {
		s += fmt.Sprint(o.ID, o.State, o.Payload, ";")
	}
	return s
}

// What is typed or chosen over what waits takes y and x; nothing is decided, and y typed
// there is not taken as a press of the key that sends.
func TestAttackSendKeyInWindowsAndInputs(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"help":        func(h *harness) { h.openLogin(); h.key("?") },
		"screen help": func(h *harness) { h.openLogin(); h.key("enter"); h.key("?") },
		"lanes":       func(h *harness) { h.openLogin(); h.key("f") },
		"space":       func(h *harness) { h.openLogin(); h.tapKey("space") }, // (its templates are not read)
		"value":       func(h *harness) { h.openLogin(); h.key("e"); h.tableOn("name"); h.key("enter") },
		"choice":      func(h *harness) { h.openLogin(); h.key("e"); h.tableOn("assignee"); h.key("enter") },
		"unsent value": func(h *harness) {
			h.onUnsent("news")
			h.key("e")
		},
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		states := opStates(h.ops())
		for range 5 {
			h.key("y", "x")
			c.at = c.at.Add(2 * time.Second)
		}
		if n := approvedCount(t, st); n != 0 {
			t.Errorf("%s: %d approved (%s)", name, n, h.m.status)
		}
		if opStates(h.ops()) != states || h.m.waiting.ask != nil {
			t.Errorf("%s: something was decided:\n%s", name, h.screen())
		}
	}
}

// What [keys] gives: only the two keys of each are taken, whatever else is written there.
func TestAttackScreenKeySettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in            []string
		send, discard string
	}{
		{nil, "y", "x"},
		{[]string{}, "y", "x"},
		{[]string{""}, "y", "x"},
		{[]string{"Y", "X", "A", "D", "space", "enter", "ctrl+y", "shift+y", " a", "ａ"}, "y", "x"},
		{[]string{"a", "a", "d", "d"}, "a", "d"},
		{[]string{"\x1b[31m", "n", "esc", "q", "r", "e", "j"}, "y", "x"},
	} {
		m := &Model{lang: i18n.Ja, deps: Deps{KeyBindings: map[string][]string{settingSend: tc.in, settingDiscard: tc.in}}}
		if got := m.screenKeyOf(screenApprovals, cmdApprove); got != tc.send {
			t.Errorf("%q: send is %q", tc.in, got)
		}
		if got := m.screenKeyOf(screenOutbox, cmdDiscard); got != tc.discard {
			t.Errorf("%q: discard is %q", tc.in, got)
		}
		for _, k := range []string{"enter", "esc", "j", "r", "e", "n", "q", "space", "Y"} {
			for _, s := range []screenID{screenApprovals, screenOutbox, screenApprovalEdit, screenProposals} {
				if cmd := m.commandFor(s, k); cmd == cmdApprove && s != screenProposals || cmd == cmdDiscard {
					t.Errorf("%q: %q on %v gives %s", tc.in, k, s, cmd)
				}
			}
		}
	}
}

// Exactly a second after the last press is taken, a nanosecond before is not.
func TestAttackSendKeyBoundary(t *testing.T) {
	t.Parallel()
	c := &handClock{at: boardNow}
	m := &Model{deps: Deps{Now: c.now}}
	m.pressedAgain("y")
	c.at = c.at.Add(sendAgain - time.Nanosecond)
	if _, again := m.pressedAgain("y"); !again {
		t.Error("taken before the second")
	}
	c.at = c.at.Add(sendAgain)
	if _, again := m.pressedAgain("y"); again {
		t.Error("not taken after the second")
	}
	if _, again := m.pressedAgain("y"); !again {
		t.Error("two at the same instant are both taken")
	}
}

// A clock set back between the repeats lets no more through. (time.Now carries a monotonic
// reading, so this does not happen with the real clock.)
func TestAttackSendKeyClockGoesBack(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	h.ready(c)
	h.key("y")
	h.screen()
	c.at = c.at.Add(-time.Hour)
	h.hold(c, "y", 40)
	if n := approvedCount(t, st); n != 1 {
		t.Errorf("%d approved after the clock went back, want 1", n)
	}
}
