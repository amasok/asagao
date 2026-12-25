package chromehost

import (
	"context"
	"errors"
	"io/fs"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Code is why a command was not answered (design.md 3.5): all the extension is told. What
// the error says (a path, SQL) goes nowhere; the extension words it itself.
type Code string

const (
	CodeProtocol       Code = "protocol"        // a version of the messages the host does not know
	CodeBadRequest     Code = "bad_request"     // not a message of the form agreed on
	CodeUnknownCommand Code = "unknown_command" // not in commands
	CodeTooLarge       Code = "too_large"       // the message, or the answer
	CodeNotFound       Code = "not_found"
	CodeBadConfig      Code = "bad_config" // the settings cannot be read
	CodeNoStore        Code = "no_store"   // there is no local store yet
	CodeOldStore       Code = "old_store"  // the store is older than this asagao
	CodeNewStore       Code = "new_store"  // the store is newer than this asagao
	CodeBusy           Code = "busy"       // the store is locked, or it took too long
	CodeInternal       Code = "internal"

	// Of pull_task only (design-pull.md 10.6).
	CodeOffline         Code = "offline"          // Asana was not reached
	CodeLoginNeeded     Code = "login_needed"     // no login, or Asana does not take it
	CodeLoginUnreadable Code = "login_unreadable" // the login could not be read, or saved again
	CodeNoAccess        Code = "no_access"        // Asana has no such task, or does not show it to this login
	CodeTimeout         Code = "timeout"
	CodePendingDelete   Code = "pending_delete" // a delete of the task waits to be sent
	CodePullFailed      Code = "pull_failed"    // anything else

	// Of add_comment only (Issue #436, chrome-inline design-write.md 2 章). Nothing was
	// written with any of them.
	CodeMoved          Code = "moved"           // the tab's URL is not of the task the frame showed
	CodeLimit          Code = "limit"           // too many comments from Chrome in a minute, or an hour
	CodeFull           Code = "full"            // the conversation, or all of them, is full
	CodeCommentChanged Code = "comment_changed" // the user's comments are not as they were, and the newest is another text
	CodeAgent          Code = "agent"           // the host runs in an agent's environment
)

// Error makes a Code the error of a command.
func (c Code) Error() string { return string(c) }

// codeOf is the Code of err; busy tells the store's lock (Options.Busy).
func codeOf(err error, busy func(error) bool) Code {
	var c Code
	switch {
	case errors.As(err, &c):
		return c
	case errors.Is(err, readmodel.ErrNewerSchema):
		return CodeNewStore
	case errors.Is(err, readmodel.ErrOlderSchema):
		return CodeOldStore
	case errors.Is(err, readmodel.ErrNotFound):
		return CodeNotFound
	case errors.Is(err, desk.ErrChromeRate):
		return CodeLimit
	case errors.Is(err, readmodel.ErrDeskFull):
		return CodeFull
	case errors.Is(err, readmodel.ErrCommentChanged):
		return CodeCommentChanged
	case errors.Is(err, fs.ErrNotExist): // (only opening the store touches a file)
		return CodeNoStore
	case errors.Is(err, context.DeadlineExceeded), busy != nil && busy(err):
		return CodeBusy
	}
	return CodeInternal
}
