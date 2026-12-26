package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The conversations with A, and a reply with r (Issue #455, openspec align-approval-keys
// design.md 2.3 and 2.6).

func TestChatsKey(t *testing.T) {
	t.Parallel()
	waiting := func(section int) func(t *testing.T, b map[string][]string) *harness {
		return func(t *testing.T, b map[string][]string) *harness {
			h, _ := waitingJa(t, 160, 40)
			h.m.deps.KeyBindings = b
			h.openTab(section)
			return h
		}
	}
	list := func(pane pane) func(t *testing.T, b map[string][]string) *harness {
		return func(t *testing.T, b map[string][]string) *harness {
			h := verbsHarness(t, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{KeyBindings: b})
			h.m.focus = pane
			return h
		}
	}
	for name, c := range map[string]struct {
		open  func(t *testing.T, b map[string][]string) *harness
		fixed bool // A whatever [keys] says
	}{
		"list":      {list(paneList), false},
		"detail":    {list(paneDetail), false},
		"sidebar":   {list(paneSidebar), false},
		"approvals": {waiting(sectionApprovals), true},
		"replies":   {waiting(sectionReplies), true},
		"agents":    {waiting(sectionAgents), true},
		"unsent":    {waiting(sectionUnsent), true},
		"conversation": {func(t *testing.T, b map[string][]string) *harness {
			h, _ := talkJa(t, 160, 40)
			h.m.deps.KeyBindings = b
			h.openTalk()
			return h
		}, true},
	} {
		h := c.open(t, nil)
		h.key("A")
		if !h.m.showing(overlayChatList) {
			t.Errorf("%s: A does not open the conversations (%s)", name, h.m.status)
		}
		for id, key := range map[string]string{"complete": "A", "agent_chats": "Q"} {
			h := c.open(t, map[string][]string{id: {key}})
			before := len(h.ops())
			h.key("A")
			if got := h.m.showing(overlayChatList); got != c.fixed {
				t.Errorf("%s, %s = %s: A opens the conversations: %v", name, id, key, got)
			}
			if c.fixed && len(h.ops()) != before {
				t.Errorf("%s, %s = %s: A changed something", name, id, key)
			}
		}
	}

	h := list(paneList)(t, map[string][]string{"complete": {"A"}})
	before := len(h.ops())
	h.key("A")
	if len(h.ops()) == before {
		t.Error("complete = A: the user's key does nothing")
	}
	// what waits is closed, its marks forgotten; the key told is the one that works there
	h = waiting(sectionUnsent)(t, map[string][]string{"agent_chats": {"Q"}})
	h.key("V")
	if len(h.m.waiting.picked) == 0 || h.m.chatsKeys() != "A" {
		t.Fatalf("%d marked, told %q", len(h.m.waiting.picked), h.m.chatsKeys())
	}
	h.key("A")
	if len(h.m.waiting.picked) != 0 {
		t.Error("the marks are kept after A")
	}
	h.key("esc")
	if h.m.overlay != overlayNone {
		t.Errorf("esc from the conversations goes to %v", h.m.overlay)
	}
	h = list(paneList)(t, map[string][]string{"agent_chats": {"Q"}})
	if k := h.m.chatsKeys(); k != "Q" {
		t.Errorf("agent_chats = Q: told %q in the list", k)
	}
	h.key("Q")
	if !h.m.showing(overlayChatList) {
		t.Error("agent_chats = Q: Q does not open the conversations")
	}
	if lost := LostKeys(i18n.Ja, map[string][]string{"complete": {"A"}}); len(lost) != 1 || !strings.Contains(lost[0], "「A」は complete") {
		t.Errorf("complete = A says %q", lost)
	}
}

// Not where one thing is being decided on: an approval shown whole, its table, the
// proposals.
func TestChatsKeyNotOverADecision(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(t *testing.T) *harness{
		"whole": func(t *testing.T) *harness {
			h, _ := waitingJa(t, 160, 40)
			h.openLogin()
			h.key("enter")
			return h
		},
		"table": func(t *testing.T) *harness {
			h, _ := waitingJa(t, 160, 40)
			h.openLogin()
			h.key("e")
			return h
		},
		"proposals": func(t *testing.T) *harness {
			h, _ := talkJa(t, 160, 40)
			h.openTalk()
			h.key("enter")
			return h
		},
	} {
		h := open(t)
		overlay, screen := h.m.overlay, h.m.apv.screen
		if (screen == nil) != (name == "proposals") {
			t.Fatalf("%s: not open:\n%s", name, h.screen())
		}
		h.key("A")
		if h.m.overlay != overlay || h.m.apv.screen != screen {
			t.Errorf("%s: A left it for %v", name, h.m.overlay)
		}
	}
}

// r and c open the same input for a reply, and r does not sync there; it does in the list.
func TestReplyKey(t *testing.T) {
	t.Parallel()
	var drawn []string
	for _, key := range []string{"r", "c"} {
		h, _, p := onlyHand(t, i18n.Ja)
		h.openReply("lazy")
		if !strings.Contains(h.footer(), "r 返事") {
			t.Errorf("the footer: %q", h.footer())
		}
		h.key(key)
		if h.m.prompt.mode == promptNone || h.m.prompt.anchorGID != "lazy" {
			t.Fatalf("%s: no input for a reply (%s)", key, h.m.status)
		}
		if p.syncs != 0 {
			t.Errorf("%s synced", key)
		}
		drawn = append(drawn, h.screen())
	}
	if !slices.Equal(drawn[:1], drawn[1:]) {
		t.Errorf("r and c differ:\n%s\n%s", drawn[0], drawn[1])
	}
	h, _, p := onlyHand(t, i18n.Ja)
	h.key("r")
	if p.syncs != 1 || h.m.prompt.mode != promptNone {
		t.Errorf("r in the list: synced %d", p.syncs)
	}
}
