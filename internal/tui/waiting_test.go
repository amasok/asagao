package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// What waits for the user (waiting.go).

var bothKeymaps = []string{settings.KeymapVerbs, settings.KeymapClassic}

// openTab opens what waits on tab section.
func (h *harness) openTab(section int) {
	h.t.Helper()
	if !h.m.showing(overlayWaiting) {
		h.key("!")
	}
	for range sectionEnd {
		if h.m.apv.section == section {
			break
		}
		h.key("tab")
	}
	if !h.m.showing(overlayWaiting) || h.m.apv.section != section {
		h.t.Fatalf("not on tab %d:\n%s", section, h.screen())
	}
}

// openReply opens 返事待ち with the cursor on the conversation of task gid.
func (h *harness) openReply(gid string) {
	h.t.Helper()
	h.openTab(sectionReplies)
	i := slices.IndexFunc(h.m.waiting.replies, func(r waitingReply) bool { return r.task.GID == gid })
	if i < 0 {
		h.t.Fatalf("%s awaits no reply:\n%s", gid, h.screen())
	}
	h.key("g")
	for range i {
		h.key("j")
	}
	if h.m.waitingGID() != gid {
		h.t.Fatalf("on %s, not %s", h.m.waitingGID(), gid)
	}
}

func awaitingGIDs(t *testing.T, st *store.Store) []string {
	t.Helper()
	as, err := wire.UseCases(st).Query().AwaitingReplies(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range as {
		out = append(out, a.TaskGID)
	}
	return out
}

// tab turns the four tabs round, both ways; ! and esc close them; the same in both sets.
func TestWaitingTabs(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h, _ := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.key("!")
		first := h.m.apv.section
		for i := 1; i <= sectionEnd; i++ {
			h.key("tab")
			if want := (first + i) % sectionEnd; h.m.apv.section != want {
				t.Fatalf("%s: tab %d: on %d, not %d", keymap, i, h.m.apv.section, want)
			}
			if s := h.screen(); !strings.Contains(s, "承認待ち") || !strings.Contains(s, "AI が待っている") {
				t.Errorf("%s: tab %d has no line of tabs:\n%s", keymap, i, s)
			}
		}
		h.key("shift+tab")
		if want := (first + sectionEnd - 1) % sectionEnd; h.m.apv.section != want {
			t.Errorf("%s: shift+tab: on %d, not %d", keymap, h.m.apv.section, want)
		}
		for _, k := range []string{"!", "esc"} {
			h.openTab(sectionReplies)
			h.key(k)
			if h.m.showing(overlayWaiting) {
				t.Errorf("%s: %s did not close it", keymap, k)
			}
		}
	}
}

// ! opens the first tab that has something: no approval, some conversations.
func TestWaitingOpensFirstTab(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		st := fixtureStore(t)
		h := deskHarness(t, st, 160, 40)
		h.m.deps.Keymap = keymap
		h.key("!")
		if h.m.apv.section != sectionApprovals || !strings.Contains(h.screen(), "承認待ちはありません") {
			t.Errorf("%s: nothing waits: opened tab %d", keymap, h.m.apv.section)
		}
		h.key("esc")
		for i, g := range []string{"t2", "t1"} {
			ai := newDeskWriter(t, st, "mcp:claude", testNow.Add(time.Duration(i-5)*time.Hour))
			if _, err := ai.d.AddComment(context.Background(), g, "いつ出しますか?"); err != nil {
				t.Fatal(err)
			}
		}
		h.key("!") // (not read yet when the key is pressed)
		if h.m.apv.section != sectionReplies {
			t.Errorf("%s: opened tab %d", keymap, h.m.apv.section)
		}
		// the oldest first
		rs := h.m.waiting.replies
		if len(rs) != 2 || rs[0].task.GID != "t2" || !slices.IsSortedFunc(rs, func(a, b waitingReply) int { return strings.Compare(a.reply.At, b.reply.At) }) {
			t.Errorf("%s: the replies: %+v", keymap, rs)
		}
	}
}

// x on a conversation: no reply is needed. The row stays, faint, x puts it back, and it
// goes with the tab. Nothing is written to Asana.
func TestWaiveReplyInTab(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h, st := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		ops := len(h.ops())
		h.openReply("login")
		n := len(h.m.waiting.replies)
		h.key("x")
		if slices.Contains(awaitingGIDs(t, st), "login") {
			t.Fatalf("%s: still awaits: %s", keymap, h.m.status)
		}
		if r := h.m.waitingReplyRow(); len(h.m.waiting.replies) != n || r == nil || r.task.GID != "login" || !r.waived {
			t.Fatalf("%s: the row did not stay:\n%s", keymap, h.screen())
		}
		h.key("x")
		if !slices.Contains(awaitingGIDs(t, st), "login") || h.m.waitingReplyRow().waived {
			t.Fatalf("%s: not put back: %s", keymap, h.m.status)
		}
		h.key("x", "tab", "shift+tab")
		if slices.ContainsFunc(h.m.waiting.replies, func(r waitingReply) bool { return r.task.GID == "login" }) {
			t.Errorf("%s: the row is still there after the tab was left", keymap)
		}
		if len(h.ops()) != ops {
			t.Errorf("%s: %d changes queued", keymap, len(h.ops())-ops)
		}
	}
}

// The agent wrote again just before x: nothing is marked, and it is read again.
func TestWaiveReplyAfterAgentWroteAgain(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.openReply("login")
	ai := newDeskWriter(t, st, "mcp:claude", boardNow)
	if _, err := ai.d.AddComment(context.Background(), "login", "もう 1 つ聞きます"); err != nil {
		t.Fatal(err)
	}
	h.key("x")
	if !slices.Contains(awaitingGIDs(t, st), "login") || h.m.waitingReplyRow().waived {
		t.Errorf("the new question was marked: %s", h.m.status)
	}
	if h.m.status != tWaitGoneOn.In(i18n.Ja) || !strings.Contains(h.screen(), "もう 1 つ聞きます") {
		t.Errorf("not read again: %q\n%s", h.m.status, h.screen())
	}
}

// x in the ⌂ tab marks the comment that awaits the reply, and no other.
func TestWaiveReplyInLocalTab(t *testing.T) {
	t.Parallel()
	h, st := detailJa(t, 160, 40)
	h.openReply("login")
	h.key("enter")
	if !h.m.localFocused() {
		t.Fatalf("not on the ⌂ tab:\n%s", h.screen())
	}
	last := h.m.desk.awaiting[slices.IndexFunc(h.m.desk.awaiting, func(a readmodel.AwaitingReply) bool { return a.TaskGID == "login" })].Comment
	others := 0
	h.key("g")
	for range 30 {
		if _, c := h.m.anchorItem(h.m.anchorView.cursor); c != nil && c.GID != last {
			others++
			h.key("x")
			if !slices.Contains(awaitingGIDs(t, st), "login") || h.m.status != tWaitOnlyAsked.In(i18n.Ja) {
				t.Fatalf("x on %s: %q", c.GID, h.m.status)
			}
		}
		h.key("j")
	}
	h.key("G")
	if _, c := h.m.anchorItem(h.m.anchorView.cursor); c == nil || c.GID != last || others == 0 {
		t.Fatalf("not on the last comment (%d others)", others)
	}
	if !strings.Contains(h.screen(), "返事は不要") {
		t.Errorf("the hints do not say x:\n%s", h.screen())
	}
	h.key("x")
	if slices.Contains(awaitingGIDs(t, st), "login") {
		t.Errorf("still awaits: %s", h.m.status)
	}
}

// Opened from the sidebar, the keys of the tabs act on their rows: m never offers to send
// the project the sidebar is on, and the marks of the list behind are not used.
func TestWaitingNeverActsBehind(t *testing.T) {
	t.Parallel()
	for _, keymap := range bothKeymaps {
		h, _ := detailOn(t, i18n.Ja, keymap, 160, 40, Deps{Now: (&clock{at: boardNow}).now})
		h.openMyTasks()
		h.key("V")
		h.m.focus = paneSidebar
		ops := len(h.ops())
		for section := range sectionEnd {
			h.openTab(section)
			if h.m.inSidebar() || len(h.m.markedTasks()) > 0 {
				t.Errorf("%s: tab %d: in the sidebar, or on the marks", keymap, section)
			}
			if h.m.waitingGID() == "" && section != sectionApprovals {
				for _, k := range []string{"m", "s", "x", "c", "o", "@"} {
					h.key(k)
					if h.m.act != nil || h.m.picker != nil || h.m.prompt.mode != promptNone {
						t.Fatalf("%s: tab %d: %s opened something:\n%s", keymap, section, k, h.screen())
					}
				}
			}
			h.key("esc")
		}
		h.openReply("login")
		h.key("m", "s")
		if h.m.act != nil || h.m.picker != nil {
			t.Errorf("%s: m or s did something in 返事待ち", keymap)
		}
		if len(h.ops()) != ops {
			t.Errorf("%s: queued %d", keymap, len(h.ops())-ops)
		}
	}
}

// The sidebar has 返事待ち and AI が待っている in classic only, and choosing one opens its
// tab; 進み具合 is there in verbs only while it is open (space g p).
func TestWaitingSidebarLines(t *testing.T) {
	t.Parallel()
	now := Deps{Now: (&clock{at: boardNow}).now}
	h, _ := detailOn(t, i18n.Ja, settings.KeymapClassic, 160, 40, now)
	for kind, section := range map[scopeKind]int{scopeDeskAwaiting: sectionReplies, scopeDeskWaitingAgents: sectionAgents} {
		i := h.m.scopeIndex(kind)
		if i < 0 {
			t.Fatalf("no line of kind %v", kind)
		}
		h.m.focus = paneSidebar
		h.run(h.m.moveScope(i - h.m.scopeCursor))
		h.key("enter")
		if !h.m.showing(overlayWaiting) || h.m.apv.section != section {
			t.Errorf("kind %v opened tab %d (%v)", kind, h.m.apv.section, h.m.showing(overlayWaiting))
		}
		h.key("esc")
	}
	h, _ = detailOn(t, i18n.Ja, settings.KeymapVerbs, 160, 40, now)
	for _, kind := range []scopeKind{scopeDeskAwaiting, scopeDeskWaitingAgents, scopeDeskProgress} {
		if h.m.scopeIndex(kind) >= 0 {
			t.Errorf("verbs: a line of kind %v", kind)
		}
	}
	h.key("space", "g", "p")
	if h.m.currentScope().kind != scopeDeskProgress {
		t.Fatalf("space g p: on %v", h.m.currentScope().kind)
	}
	h.run(h.m.reloadShown())
	if h.m.currentScope().kind != scopeDeskProgress {
		t.Errorf("read again: on %v", h.m.currentScope().kind)
	}
	h.openMyTasks()
	h.run(h.m.reloadShown())
	if h.m.scopeIndex(scopeDeskProgress) >= 0 {
		t.Error("the line of 進み具合 stayed")
	}
}

// The help opened from what waits goes back to it, on the same tab.
func TestWaitingHelpComesBack(t *testing.T) {
	t.Parallel()
	h, _ := detailJa(t, 160, 40)
	h.openTab(sectionReplies)
	h.key("?", "tab", "esc")
	if !h.m.showing(overlayWaiting) || h.m.apv.section != sectionReplies {
		t.Errorf("not back:\n%s", h.screen())
	}
	h.key("esc", "?", "esc")
	if h.m.showing(overlayWaiting) {
		t.Error("the help of the list went to what waits")
	}
}
