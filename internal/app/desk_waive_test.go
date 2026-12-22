package app_test

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/wire"
)

// "No reply needed" is the user's to say, in the TUI: an agent (or the CLI) cannot take its
// own question, or another's, off the list (Issue #326).
func TestWaiveReplyOnlyInTheTUI(t *testing.T) {
	e := newDeskEnv(t)
	_, err := e.st.DeskAddComment(e.ctx, "a1", "どちらにしますか？", desk.ByMCPClient("claude-code"), e.now)
	e.must(err)
	aw, err := e.st.DeskAwaitingReplies(e.ctx)
	e.must(err)
	if len(aw) != 1 {
		t.Fatalf("awaiting %+v", aw)
	}
	for _, by := range []string{desk.ByMCP, desk.ByMCPClient("claude-code"), desk.ByMCPClient("tui"), desk.ByCLI, desk.ByCLIAgent, "", "TUI", " tui"} {
		d := wire.UseCases(e.st).WithDesk(by, e.backup).Desk(e.clock)
		if _, changed, err := d.WaiveReply(e.ctx, aw[0], true); err == nil || changed || by != "" && !errors.Is(err, desk.ErrOnlyTUI) {
			t.Errorf("%q: changed %v, %v", by, changed, err)
		}
	}
	if left, err := e.st.DeskAwaitingReplies(e.ctx); err != nil || len(left) != 1 {
		t.Errorf("awaiting after the refusals: %+v, %v", left, err)
	}
	if _, changed, err := wire.UseCases(e.st).WithDesk(desk.ByTUI, e.backup).Desk(e.clock).WaiveReply(e.ctx, aw[0], true); err != nil || changed {
		t.Errorf("the TUI: %v, %v", changed, err)
	}
	if left, err := e.st.DeskAwaitingReplies(e.ctx); err != nil || len(left) != 0 {
		t.Errorf("awaiting after the TUI's: %+v, %v", left, err)
	}
}
