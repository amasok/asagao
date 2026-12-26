package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The keys that send (y) and discard (x) what waits (Issue #455, openspec
// align-approval-keys design.md 2 to 6): what they do, that the ones before (a, d) do
// nothing, and that y held down decides on one thing only.

// oldSendKeys gives a and d back.
var oldSendKeys = map[string][]string{settingSend: {"a"}, settingDiscard: {"d"}}

// hold presses key n times, 90ms apart, as a terminal repeats one held down; each is drawn.
func (h *harness) hold(c *handClock, key string, n int) {
	h.t.Helper()
	for range n {
		h.key(key)
		h.screen()
		c.at = c.at.Add(90 * time.Millisecond)
	}
}

// ready lets the time go on until what is shown may be decided on.
func (h *harness) ready(c *handClock) {
	for range 2 {
		h.screen()
		c.at = c.at.Add(2 * time.Second)
	}
}

func TestOldSendKeysOnlySayTheNew(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"approvals": (*harness).openLogin,
		"screen":    func(h *harness) { h.openLogin(); h.key("enter") },
		"table":     func(h *harness) { h.openLogin(); h.key("e"); h.tableOn("due_on") },
		"conflict":  func(h *harness) { h.onUnsent("top") },
		"failed":    func(h *harness) { h.onUnsent("news") },
		"unsent":    func(h *harness) { h.onUnsent("form") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		screen, before := h.m.apv.screen, h.ops()
		for old, now := range map[string]string{"a": "y", "d": "x"} {
			for range 2 {
				h.m.status = ""
				h.key(old)
				if want := tKeyMoved.F(i18n.Ja, old, now); h.m.status != want {
					t.Errorf("%s: %s said %q, want %q", name, old, h.m.status, want)
				}
				if h.m.waiting.ask != nil || h.m.apv.asking || h.m.apv.screen != screen || screen != nil && screen.phase != apvReady {
					t.Errorf("%s: %s did something:\n%s", name, old, h.screen())
				}
			}
		}
		if n := approvedCount(t, st); n != 0 {
			t.Errorf("%s: %d approved", name, n)
		}
		after := h.ops()
		if len(after) != len(before) {
			t.Fatalf("%s: %d changes left of %d", name, len(after), len(before))
		}
		for i := range after {
			if after[i].State != before[i].State || len(after[i].Payload) != len(before[i].Payload) {
				t.Errorf("%s: %+v became %+v", name, before[i], after[i])
			}
		}
	}

	h, _ := talkJa(t, 160, 40)
	h.openTalk()
	h.key("enter")
	n := len(h.m.shownProposals())
	h.key("d")
	if len(h.m.shownProposals()) != n || h.m.status != tKeyMoved.F(i18n.Ja, "d", "x") {
		t.Errorf("proposals: %d of %d left, said %q", len(h.m.shownProposals()), n, h.m.status)
	}
}

func TestSendAndDiscardKeys(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"list":   (*harness).openLogin,
		"screen": func(h *harness) { h.openLogin(); h.key("enter") },
		"table":  func(h *harness) { h.openLogin(); h.key("e") },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		h.key("y")
		if !approved(t, st, boardApvLogin) || approvedCount(t, st) != 1 {
			t.Errorf("%s: y approved %d (%s)", name, approvedCount(t, st), h.m.status)
		}
		if name == "table" {
			continue // (x there leaves a field out: TestApprovalTableLeavesOut)
		}
		h, st, c = waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		h.key("x")
		if h.m.waiting.ask == nil || approved(t, st, boardApvLogin) {
			t.Errorf("%s: x asks nothing (%s)", name, h.m.status)
		}
	}
}

// y held down approves one; the next only after it was let go for a second, however late the
// first repeat came.
func TestSendKeyHeldApprovesOne(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"y", "a"} {
		for _, first := range []time.Duration{90 * time.Millisecond, 500 * time.Millisecond, 900 * time.Millisecond} {
			h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
			if key == "a" {
				h.m.deps.KeyBindings = oldSendKeys
			}
			h.openTab(sectionApprovals)
			h.key("j")
			h.ready(c)
			h.key(key)
			if n := approvedCount(t, st); n != 1 {
				t.Fatalf("%s: %d approved: %s", key, n, h.m.status)
			}
			h.screen()
			c.at = c.at.Add(first)
			h.hold(c, key, 30)
			if n := approvedCount(t, st); n != 1 {
				t.Fatalf("%s, first repeat after %v: %d approved", key, first, n)
			}
			if !strings.Contains(h.m.status, tWaitHeld.F(i18n.Ja, key)) && first >= confirmSettle {
				t.Errorf("%s: not told why: %q", key, h.m.status)
			}
			// let go: a second after the last one (hold went on 90ms)
			c.at = c.at.Add(sendAgain - 90*time.Millisecond - time.Nanosecond)
			h.key(key)
			if n := approvedCount(t, st); n != 1 {
				t.Fatalf("%s: %d approved within the second", key, n)
			}
			c.at = c.at.Add(sendAgain)
			if h.m.cursorApprovalID() == boardApvHeader { // (held: it is shown whole first)
				h.key("k")
				h.ready(c)
			}
			h.key(key)
			if n := approvedCount(t, st); n != 2 {
				t.Errorf("%s: %d approved after letting go: %s", key, n, h.m.status)
			}
		}
	}
}

// Overwriting what changed in Asana is never answered with the key that asked, held down or
// pressed again later: enter does it, once.
func TestSendKeyDoesNotAnswerAConflict(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"one":    func(h *harness) { h.onUnsent("top") },
		"marked": func(h *harness) { h.onUnsent("top"); h.key("V"); h.onUnsent("news"); h.key("V") },
	} {
		st, c := waitingStore(t), &handClock{at: boardNow}
		p := &onlyPort{st: st}
		h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{Now: c.now,
			Remote: connecting(func(context.Context) (app.AsanaPort, error) { return p, nil })})
		open(h)
		h.ready(c)
		h.hold(c, "y", 30)
		c.at = c.at.Add(2 * time.Second)
		h.key("y")
		h.key("Y")
		if h.m.waiting.ask == nil || opOf(t, st, "top").State != outbox.StateConflict || opOf(t, st, "news").State != outbox.StateFailed {
			t.Fatalf("%s: y answered (%s)", name, h.m.status)
		}
		if f := h.footer(); !strings.Contains(f, "enter ") || strings.Contains(f, "y ") {
			t.Errorf("%s: the footer says %q", name, f)
		}
		if len(p.only) != 0 {
			t.Fatalf("%s: sent %v", name, p.only)
		}
		h.key("enter")
		if op := opOf(t, st, "top"); op != nil && op.State != outbox.StatePending || h.m.waiting.ask != nil {
			t.Errorf("%s: enter left %+v (%s)", name, op, h.m.status)
		}
		if op := opOf(t, st, "news"); (op == nil || op.State == outbox.StatePending) != (name == "marked") {
			t.Errorf("%s: news is %+v", name, op)
		}
		sent := len(p.only)
		h.hold(c, "enter", 1)
		if len(p.only) != sent {
			t.Errorf("%s: enter again sent once more", name)
		}
	}
}

// With two marked, and after a value was changed, y shows what is sent: held down, it does
// not go on to approve that.
func TestSendKeyHeldStopsAtWhatIsShown(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(h *harness){
		"marked": func(h *harness) { h.openTab(sectionApprovals); h.key("*") },
		"table":  func(h *harness) { h.openLogin(); h.key("e"); h.editBoardTable() },
	} {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		open(h)
		h.ready(c)
		h.hold(c, "y", 30)
		if n := approvedCount(t, st); n != 0 || h.m.apv.screen == nil {
			t.Fatalf("%s: %d approved, screen %v (%s)", name, n, h.m.apv.screen != nil, h.m.status)
		}
		h.ready(c)
		h.key("y")
		if n := approvedCount(t, st); n != 1 {
			t.Errorf("%s: %d approved after letting go: %s", name, n, h.m.status)
		}
		h.hold(c, "y", 30)
		if n := approvedCount(t, st); n != 1 {
			t.Errorf("%s: %d approved, held down", name, n)
		}
	}
}

// What the second does not get in the way of.
func TestSendKeyNotHeld(t *testing.T) {
	t.Parallel()
	h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	h.ready(c)
	h.key("x")
	h.screen()
	c.at = c.at.Add(confirmSettle)
	h.key("y")
	if !approved(t, st, boardApvLogin) { // (discarded)
		t.Errorf("x, then y: %s", h.m.status)
	}

	h, st, c = waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.openLogin()
	h.key("e")
	h.ready(c)
	h.tableOn("name")
	h.key("enter")
	h.key("y", "y")
	if e := h.m.apv.screen.edit; e == nil || e.input == nil || !strings.HasSuffix(*e.input, "yy") {
		t.Errorf("yy was not typed: %s\n%s", h.m.status, h.screen())
	}
	if approvedCount(t, st) != 0 {
		t.Error("y in what is typed approved")
	}
}

// The question to move somewhere, come up while y is held down, is not answered by it.
func TestSendKeyHeldDoesNotMove(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.m.editorOpen = true
	h.arrive(cliOpen(StartAt{Task: "601"}))
	h.m.waiting.lastSend = sendPress{key: "y", at: c.now()}
	h.send(editorDoneMsg{msg: statusMsg("")})
	for range 10 {
		c.add(500 * time.Millisecond)
		h.key("y")
		if h.m.arrive.askFor == nil {
			t.Fatal("y held down answered")
		}
	}
	c.add(sendAgain)
	h.key("y")
	if h.m.arrive.askFor != nil {
		t.Error("y after a second did not answer")
	}
}

func TestSendKeysGivenBack(t *testing.T) {
	t.Parallel()
	old := func(t *testing.T) (*harness, func(task string) *outbox.Op, *handClock, func() int) {
		h, st, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
		h.m.deps.KeyBindings = oldSendKeys
		return h, func(task string) *outbox.Op { return opOf(t, st, task) }, c, func() int { return approvedCount(t, st) }
	}
	h, _, c, count := old(t)
	h.openLogin()
	h.ready(c)
	h.m.status = ""
	h.key("y", "x")
	if count() != 0 || h.m.waiting.ask != nil {
		t.Errorf("y or x still decides: %s", h.m.status)
	}
	if f := h.footer(); !strings.Contains(f, "a 承認") || !strings.Contains(f, "d 捨てる") || strings.Contains(f, "y ") || strings.Contains(f, "x ") {
		t.Errorf("the footer says %q", f)
	}
	h.key("d")
	if h.m.waiting.ask == nil {
		t.Errorf("d asks nothing: %s", h.m.status)
	}
	h.key("esc")
	h.ready(c)
	h.key("a")
	if count() != 1 {
		t.Errorf("a: %d approved: %s", count(), h.m.status)
	}

	// a asks, y answers, as before; it says so
	h, op, c, _ := old(t)
	h.onUnsent("top")
	h.ready(c)
	if s := h.screen(); !strings.Contains(s, "a こちらの") || !strings.Contains(s, "d こちらを") {
		t.Errorf("the keys of the row:\n%s", s)
	}
	h.key("s")
	if want := tKeyMoved.F(i18n.Ja, "s", "d"); h.m.status != want {
		t.Errorf("s said %q, want %q", h.m.status, want)
	}
	h.key("a")
	h.ready(c)
	h.key("y")
	if op("top").State != outbox.StatePending {
		t.Errorf("a, y: %+v (%s)", op("top"), h.m.status)
	}

	// both: y may ask, so y does not answer
	h, op, c, _ = old(t)
	h.m.deps.KeyBindings = map[string][]string{settingSend: {"y", "a"}}
	h.onUnsent("top")
	h.ready(c)
	h.key("y")
	h.ready(c)
	h.key("y")
	if h.m.waiting.ask == nil || op("top").State != outbox.StateConflict {
		t.Error("y answered what y asked")
	}

	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		if n := ScreenKeyNotices(l, oldSendKeys); len(n) != 0 {
			t.Errorf("a and d are told of: %q", n)
		}
		bad := map[string][]string{settingSend: {"e"}, settingDiscard: {"y", "d"}}
		n := ScreenKeyNotices(l, bad)
		if len(n) != 2 || !strings.Contains(n[0], settingSend) || !strings.Contains(n[1], settingDiscard) {
			t.Errorf("notices %q", n)
		}
		m := &Model{lang: l, deps: Deps{KeyBindings: bad}}
		if k := m.screenKeyOf(screenApprovals, cmdApprove); k != "y" {
			t.Errorf("waiting_send = e gives %q", k)
		}
		if k := m.screenKeyOf(screenOutbox, cmdDiscard); k != "d" {
			t.Errorf("waiting_discard = y, d gives %q", k)
		}
		if m.commandFor(screenApprovals, "e") != cmdEdit {
			t.Error("e no longer changes one")
		}
	}
	// told at the start too
	st := waitingStore(t)
	m := New(context.Background(), onStore(st, Deps{Now: func() time.Time { return boardNow }, Lang: i18n.Ja, KeyBindings: map[string][]string{settingSend: {"e"}}}))
	if !strings.Contains(m.status, settingSend) {
		t.Errorf("at the start: %q", m.status)
	}
}

// What the screens say of the keys that send and discard names the ones of [keys]: none is
// written in a text.
func TestSendKeysAreNotWrittenInTexts(t *testing.T) {
	t.Parallel()
	texts := map[string]i18n.Text{
		"tArriveApproval": tArriveApproval, "tArriveApprovalBy": tArriveApprovalBy, "tArriveApprovalLook": tArriveApprovalLook,
		"tApvBuildHelp": tApvBuildHelp, "tApvEditSaved": tApvEditSaved, "tApvEditedBanner": tApvEditedBanner,
		"tApvAgain": tApvAgain, "tApvTakenOut": tApvTakenOut, "tApvTableNote": tApvTableNote,
		"tUnsentAsks": tUnsentAsks, "tUnsentWaitCheck": tUnsentWaitCheck, "tUnsentNoFix": tUnsentNoFix, "tWaitHeld": tWaitHeld,
		"tApvExcluded": tApvExcluded, "tApvRestored": tApvRestored, "tApvRowAdded": tApvRowAdded,
	}
	ja, en := regexp.MustCompile(`(^|[^A-Za-z%])[adxy]([^A-Za-z]|$)`), regexp.MustCompile(`(^|[^A-Za-z%'])[dxy]([^A-Za-z]|$)`)
	check := func(name string, l i18n.Lang, s string) {
		re := ja
		if l == i18n.En { // ("a" is a word)
			re = en
		}
		if name != "tUnsentAsks" && re.MatchString(s) {
			t.Errorf("%s names a key: %q", name, s)
		}
		if !strings.Contains(s, "%s") {
			t.Errorf("%s takes no key: %q", name, s)
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for name, text := range texts {
			check(name, l, text.In(l))
		}
		m := &Model{lang: l, deps: Deps{KeyBindings: oldSendKeys}}
		if s := m.unsentAsks(); strings.Contains(s, "enter") || strings.Contains(s, "x") && l == i18n.Ja {
			t.Errorf("with a and d: %q", s)
		}
		if s := (&Model{lang: l}).unsentAsks(); !strings.Contains(s, "enter") {
			t.Errorf("enter is not told: %q", s)
		}
	}
	// drawn with a and d: the table, what is shown after it, and the help
	h, _, c := waitingHand(t, settings.KeymapVerbs, 160, 40)
	h.m.deps.KeyBindings = oldSendKeys
	h.openLogin()
	h.key("e")
	h.editBoardTable()
	h.tableRowOn(tableHead, 2)
	h.key("d")
	h.ready(c)
	h.key("y")
	h.ready(c)
	mark := regexp.MustCompile(`(^|[ (・])[xy]([ )・]|$)`)
	for _, step := range []string{"the table", "what is sent"} {
		if s := h.screen(); mark.MatchString(strings.ReplaceAll(s, "\n", " ")) {
			t.Errorf("%s names y or x:\n%s", step, s)
		}
		h.key("a")
		h.ready(c)
	}
	for _, s := range []screenID{screenApprovals, screenApprovalEdit, screenOutbox} {
		if lines := strings.Join(h.m.helpScreenLines(s, 100), "\n"); mark.MatchString(strings.ReplaceAll(lines, "\n", " ")) {
			t.Errorf("the help names y or x:\n%s", lines)
		}
	}
}
