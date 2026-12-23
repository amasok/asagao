package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// A question about a change not sent is answered only when all of it can be read, in either
// set of keys: asked on a low terminal, or on one made low while it is open.
func TestUnsentQuestionOnLowTerminal(t *testing.T) {
	t.Parallel()
	inBothKeymaps(t, func(t *testing.T, keymap string) {
		for _, size := range [][2]int{{160, 24}, {60, 14}, {50, 10}, {40, 8}, {30, 6}} {
			for i := range 4 {
				first, key := i%2 == 0, []string{"d", "l"}[i/2]
				if keymap == settings.KeymapVerbs && key == "l" {
					key = "d" // (it opens the choice there)
				}
				t.Run(fmt.Sprintf("%dx%d/%d", size[0], size[1], i), func(t *testing.T) {
					t.Parallel()
					h, st, c := waitingHand(t, keymap, 160, 40)
					h.onUnsent("top")
					before := opOf(t, st, "top")
					low := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
					c.at = c.at.Add(time.Second)
					if first {
						h.send(low)
					}
					h.key(key)
					if !first {
						if h.m.waiting.ask == nil {
							t.Fatalf("not asked on a high terminal: %s", h.m.status)
						}
						h.send(low)
					}
					c.at = c.at.Add(time.Second)
					if h.m.waiting.ask != nil {
						if size[1] <= 6 {
							t.Errorf("asked on %d lines\n%s", size[1], h.screen())
						}
						screen := h.screen()
						title, lines := h.m.waitAskLines(h.m.windowSize(confirmWidth, h.m.bodyHeight()))
						for _, l := range append(lines, title) {
							if l = strings.TrimSpace(ansi.Strip(l)); !strings.Contains(screen, l) {
								t.Errorf("asked without %q\n%s", l, screen)
							}
						}
						return
					}
					if size[1] >= 24 {
						t.Errorf("not asked with room for it: %s", h.m.status)
					}
					if h.m.status != tAskTooLow.In(i18n.Ja) {
						t.Errorf("status %q", h.m.status)
					}
					h.key("y")
					if op := opOf(t, st, "top"); op == nil || op.State != before.State {
						t.Errorf("y answered a question not shown: %+v", op)
					}
				})
			}
		}
	})
}

// The other questions of classic are as they were: only the window is dropped.
func TestClassicOtherQuestionsStayOnLowTerminal(t *testing.T) {
	t.Parallel()
	h := verbsHarness(t, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{})
	h.key("*", "x")
	if h.m.bulkAsk == nil {
		t.Fatalf("not asked: %s", h.m.status)
	}
	h.send(tea.WindowSizeMsg{Width: 100, Height: 10})
	if h.m.bulkAsk == nil || !strings.Contains(h.screen(), "(y/n)") {
		t.Errorf("the question went (%s)\n%s", h.m.status, h.screen())
	}
}
