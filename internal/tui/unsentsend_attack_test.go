package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
)

// Sending alone from the tab, pressed at bad moments and on small screens (Issue #331).

// While one is being sent a second y sends nothing, marked or not.
func TestAttackUnsentSecondPressSendsNothing(t *testing.T) {
	h, _, p := onlyHand(t, i18n.Ja)
	h.queueNeeding()
	h.onUnsent("form")
	h.m.outboxView.send.running = true
	h.key("y")
	if len(p.only) != 0 || h.m.status != tUnsentOneGoing.In(i18n.Ja) {
		t.Errorf("sent %v, said %q", p.only, h.m.status)
	}
	h.key("V")
	h.onUnsent("release")
	h.key("V", "y")
	if len(p.only) != 0 || h.m.status != tUnsentOneGoing.In(i18n.Ja) || h.m.waiting.ask != nil {
		t.Errorf("marked: sent %v, said %q", p.only, h.m.status)
	}
}

// A change to be verified among the marked ones is not sent as chosen, and does not keep the
// others from being sent.
func TestAttackUnsentMarkedWithOneToVerify(t *testing.T) {
	h, st, p := onlyHand(t, i18n.Ja)
	h.queueNeeding()
	h.onUnsent("form")
	id := h.m.unsentOp().ID
	if ok, err := st.BeginSend(context.Background(), id, boardNow); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := st.MarkOpVerify(context.Background(), id, ""); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadOutbox())
	h.onUnsent("release") // (pending)
	h.key("V")
	h.onUnsent("form")
	h.key("V", "y")
	if h.m.waiting.ask != nil {
		h.key("enter")
	}
	if len(p.only) != 1 || len(p.only[0]) != 1 || slices.Contains(p.only[0], id) {
		t.Errorf("sent %v (%s)", p.only, h.m.status)
	}
}

// The tab stays within the screen with what goes first shown, narrow and short, in both
// languages.
func TestAttackUnsentNarrow(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, size := range [][2]int{{100, 30}, {60, 20}, {44, 14}, {30, 10}} {
			h, _, p := onlyHand(t, l)
			g := h.queueNeeding()
			h.onUnsent(g)
			for h.m.unsentOp().Kind != "add_comment" {
				h.key("j")
			}
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			lines := strings.Split(h.screen(), "\n")
			if len(lines) > size[1] {
				t.Errorf("%v %v: %d lines:\n%s", l, size, len(lines), strings.Join(lines, "\n"))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > size[0] {
					t.Errorf("%v %v: too wide %q", l, size, line)
				}
			}
			h.key("y")
			if len(p.only) != 1 {
				t.Errorf("%v %v: sent %v (%s)", l, size, p.only, h.m.status)
			}
		}
	}
}
