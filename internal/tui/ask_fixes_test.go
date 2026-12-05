package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/agentask"
)

// A question refused when Enter is pressed (too long) opens the prompt again with what
// was typed: it is not lost.
func TestAskRefusedQuestionStaysTyped(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.openAsk("ソファを買う")
	long := strings.Repeat("あ", 2001)
	h.typeText(long)
	h.m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.m.prompt.mode != promptAsk || h.m.prompt.input.Value() != long {
		t.Fatalf("the prompt did not open again with the question (mode %v, status %q)", h.m.prompt.mode, h.m.status)
	}
	if h.m.askView.phase != 0 {
		t.Errorf("asked anyway: %+v", h.m.askView)
	}
}

// While the answer is being put, Esc does not close the screen: how it went is told.
func TestAskPlacingTakesNoKeys(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "THE ANSWER"})
	h.m.askView.placing = true
	h.key("esc")
	if !h.m.showing(overlayAsk) || h.m.askView.phase != askAnswered {
		t.Fatalf("Esc closed the screen while placing")
	}
}

// An answer asked with the cache's details says so on its screen.
func TestAskStaleIsShown(t *testing.T) {
	f := newFakeAsker()
	h, _ := agentHarness(t, askerOf(f))
	h.askAndAnswer(f, "ソファを買う", agentask.Answer{Text: "THE ANSWER"})
	h.m.askView.stale = true
	if !strings.Contains(h.screen(), "キャッシュの内容で聞きました") {
		t.Errorf("the screen does not say the cache's details were used:\n%s", h.screen())
	}
	// and the stops of returned questions are not kept
	if n := len(h.m.asks.cancels); n != 0 {
		t.Errorf("%d stops kept after the question returned", n)
	}
}
