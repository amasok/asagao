package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/store"
)

// Moving down and up a list drawn as items, in short terminals, two lines or one: the chosen
// item (the thick bar) is always on the screen, and the offset stays inside the rows.
func TestItemListsKeepChosenVisible(t *testing.T) {
	t.Parallel()
	type mk func(t *testing.T) *harness
	cases := map[string]mk{
		"awaiting": func(t *testing.T) *harness {
			h, _, _ := awaitingHarness(t, 100)
			h.openScopeKind(scopeDeskAwaiting)
			return h
		},
		"inbox": func(t *testing.T) *harness {
			h, _ := inboxHarness(t, store.InboxState{Status: store.InboxOK})
			h.key("h", "j", "l")
			return h
		},
	}
	for name, make := range cases {
		for _, height := range []int{9, 11, 14, 20} {
			for _, oneLine := range []bool{false, true} {
				h := make(t)
				h.send(tea.WindowSizeMsg{Width: 70, Height: height})
				h.m.noColor = true
				if oneLine != h.m.listOneLine() {
					h.key("'")
				}
				if oneLine != h.m.listOneLine() {
					continue // (a list too low is one line whatever ' says)
				}
				check := func(step string) {
					if h.m.list.offset < 0 || h.m.list.offset >= max(1, len(h.m.list.rows)) {
						t.Fatalf("%s h=%d one=%v %s: offset %d of %d rows", name, height, oneLine, step, h.m.list.offset, len(h.m.list.rows))
					}
					if !strings.Contains(h.screen(), "┃") {
						t.Fatalf("%s h=%d one=%v %s: no chosen item on the screen (cursor %d, offset %d):\n%s",
							name, height, oneLine, step, h.m.list.cursor, h.m.list.offset, h.screen())
					}
				}
				check("start")
				for i := 0; i < len(h.m.list.rows)+2; i++ {
					h.key("j")
					check("j")
				}
				for i := 0; i < len(h.m.list.rows)+2; i++ {
					h.key("k")
					check("k")
				}
			}
		}
	}
}
