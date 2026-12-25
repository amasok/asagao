package cli

import (
	"context"
	"errors"
	"time"

	"github.com/amasok/asagao/internal/chromehost"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Adding a comment the Chrome extension's user typed to the local conversation of the Asana
// task they look at (Issue #436, design-write.md 2 章 of
// openspec/changes/archive/2026-12-25-chrome-inline): as
// asagao comment add --local would, but as desk.ByChrome, over a store opened as it is
// (neither made nor migrated), and without Asana, GitHub or a token.

// chromeAddComment adds text to the conversation of Asana task g
// (chromehost.Options.AddComment), while the comments written there from Chrome are still
// mine.
//
// A host run by an agent refuses (chromehost.CodeAgent): a Chrome an agent started is not
// to write as the user's reply. Like who the CLI writes as, this keeps the two apart and is
// no guard: an agent can clear its variables.
//
// When mine is no longer so, the message may be one sent again after its answer was lost:
// it has worked if the newest comment from Chrome since mine.Last is the same text, and is
// readmodel.ErrCommentChanged otherwise (also when mine.Last is gone, and which came first
// cannot be told).
func (a *app) chromeAddComment(ctx context.Context, g, text string, mine readmodel.CommentsMine) error {
	if a.actor() == desk.ByCLIAgent {
		return chromehost.CodeAgent
	}
	st, err := a.wiring.OpenStoreCurrent(ctx, a.storePath())
	if err != nil {
		return err
	}
	defer st.Close() // (no call is set on it: closing it seals no approval)
	uc := st.App.WithDesk(desk.ByChrome, backupDir())
	_, err = uc.Desk(time.Now).AddCommentExpect(ctx, g, text, readmodel.CommentsMine{Count: mine.Count, Last: mine.Last})
	if !errors.Is(err, readmodel.ErrCommentChanged) {
		return err
	}
	written, ok, rerr := uc.Query().CommentAfter(ctx, g, desk.ByChrome, mine.Last)
	if rerr != nil {
		return rerr
	}
	if ok && written == text {
		return nil
	}
	return err
}
