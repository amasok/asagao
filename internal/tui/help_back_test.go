package tui

import "testing"

// The help goes back to the screen it was opened over, whichever key closes it, and what
// that screen holds is held under the help too (Issue #386).
func TestHelpGoesBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		open func(h *harness) // opens the help over back
		back overlayKind
		// hold puts something in that screen which ending asagao, or moving, would lose
		hold      func(m *Model)
		move, end bool
	}{
		"the panes": {open: func(h *harness) { h.key("?") }, back: overlayNone, hold: func(*Model) {}},
		"what waits": {open: func(h *harness) { h.key("!", "?") }, back: overlayWaiting,
			hold: func(m *Model) { m.waiting.picked = map[int64]bool{1: true} }, end: true},
		"what waits, an approval queued": {open: func(h *harness) { h.key("!", "?") }, back: overlayWaiting,
			hold: func(m *Model) { m.apv.queue = []string{tuiApvID} }, end: true},
		"a question": {open: func(h *harness) { h.m.openHelpOver(overlayAsk) }, back: overlayAsk, hold: func(*Model) {}, move: true},
		"proposals": {open: func(h *harness) { h.m.openHelpOver(overlayProposals) }, back: overlayProposals,
			hold: func(m *Model) { m.proposals.picked = map[int]bool{1: true} }, move: true, end: true},
		"the conversations": {open: func(h *harness) { h.m.openHelpOver(overlayChatList) }, back: overlayChatList,
			hold: func(m *Model) { m.chatList.fromAsk, m.askView.draft = true, "q" }, move: true, end: true},
	} {
		for _, key := range helpClose {
			h := newHarness(t, 140, 40)
			c.open(h)
			if !h.m.showing(overlayHelp) {
				t.Fatalf("%s: no help", name)
			}
			c.hold(h.m)
			if move, end := h.m.composing(), h.m.unsaved(); move != c.move || end != c.end {
				t.Errorf("%s: under the help, moving loses %v and ending %v, want %v and %v", name, move, end, c.move, c.end)
			}
			h.m.waiting.picked, h.m.apv.queue = nil, nil
			h.key(key)
			if h.m.overlay != c.back {
				t.Errorf("%s: %s goes to overlay %d, want %d", name, key, h.m.overlay, c.back)
			}
			// opened again over the panes, it does not go back there
			h.m.overlay = overlayNone
			h.m.openHelp()
			if h.key(key); h.m.overlay != overlayNone {
				t.Errorf("%s: %s goes to overlay %d after the help of the panes", name, key, h.m.overlay)
			}
		}
	}
}
