package chromehost

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/commitref"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// maxURL is the longest URL add_comment takes.
const maxURL = 2048

// mine is how many comments of a task's local conversation the extension's user wrote from
// Chrome, and the last one's gid ("" for none). "page" gives it, and add_comment gives it
// back as it was when the user saw the conversation.
type mine struct {
	Count int    `json:"count"`
	Last  string `json:"last"`
}

// addComment adds one comment to the local conversation of the Asana task the user looks at
// (Issue #436, chrome-inline design-write.md 2 章): the only command that writes what the
// user typed. It writes through the one function the cli gives (Options.AddComment), as who
// the cli says (never an argument), and to nothing but this computer.
//
//   - url is the tab's, which the extension's service worker read; gid is the task the
//     frame showed. Unless the URL is that task's, nothing is written (CodeMoved).
//   - mine is the state the comment is added to: when it is no longer so, the cli decides
//     whether the same text was written already (then it worked) or not
//     (CodeCommentChanged). A message sent twice adds one comment.
//
// Neither the answer nor the log has anything of the text. Once started it is not stopped by
// the end of the input: whether it was written could not be told then.
func addComment(ctx context.Context, h *host, r request) (any, error) {
	var args struct {
		URL  *string `json:"url"`
		GID  *string `json:"gid"`
		Text *string `json:"text"`
		Mine *mine   `json:"mine"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return nil, err
	}
	if args.URL == nil || args.GID == nil || args.Text == nil || args.Mine == nil {
		return nil, CodeBadRequest
	}
	text, ok := commentText(*args.Text)
	if len(*args.URL) > maxURL || !isAsanaGID(*args.GID) || !ok || !args.Mine.valid() {
		return nil, CodeBadRequest
	}
	if g, ok := commitref.TaskGIDFromURL(*args.URL); !ok || g != *args.GID {
		return nil, CodeMoved
	}
	if h.opt.AddComment == nil {
		return nil, CodeInternal
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandTimeout)
	defer cancel()
	err := h.opt.AddComment(ctx, *args.GID, text, readmodel.CommentsMine{Count: args.Mine.Count, Last: args.Mine.Last})
	if err != nil {
		if c := Code(""); !errors.As(err, &c) && ctx.Err() != nil {
			return nil, CodeTimeout // (whatever SQLite says of a write that was stopped)
		}
		return nil, err
	}
	return struct{}{}, nil
}

// commentText is s as it is written as a comment of the extension, without the characters
// that have no width (oneline.Seen), and whether it may be one: not only spaces, at most
// desk.ChromeCommentMax characters, and nothing else the store's reads would take out of it
// (control characters, the line separators U+2028 and U+2029, what changes the direction of
// text; broken UTF-8), so that what is written is what is read back and compared.
func commentText(s string) (string, bool) {
	s = oneline.Seen(s)
	return s, strings.TrimSpace(s) != "" && utf8.ValidString(s) && termsafe.Safe(s) &&
		utf8.RuneCountInString(s) <= desk.ChromeCommentMax
}

func (m mine) valid() bool {
	if m.Count < 0 || m.Count > desk.MaxThreadComments {
		return false
	}
	if m.Count == 0 {
		return m.Last == ""
	}
	return isDeskGID(m.Last)
}
