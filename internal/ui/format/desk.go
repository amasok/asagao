package format

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// deskActions say in a few words what a row of the local-only data's activity
// (desk_activity) did, before the name of what it did it to.
var deskActions = map[desk.Action]i18n.Text{
	desk.ActionCreateTask:      tDeskCreateTask,
	desk.ActionUpdateTask:      tDeskUpdateTask,
	desk.ActionCompleteTask:    tDeskCompleteTask,
	desk.ActionReopenTask:      tDeskReopenTask,
	desk.ActionMoveTask:        tDeskMoveTask,
	desk.ActionSetParent:       tDeskSetParent,
	desk.ActionDeleteTask:      tDeskDeleteTask,
	desk.ActionAddComment:      tDeskAddComment,
	desk.ActionEditComment:     tDeskEditComment,
	desk.ActionDeleteComment:   tDeskDeleteComment,
	desk.ActionDeleteAnchored:  tDeskDeleteAnchored,
	desk.ActionCreateProject:   tDeskCreateProject,
	desk.ActionUpdateProject:   tDeskUpdateProject,
	desk.ActionDeleteProject:   tDeskDeleteProject,
	desk.ActionCreateSection:   tDeskCreateSection,
	desk.ActionRenameSection:   tDeskRenameSection,
	desk.ActionMoveSection:     tDeskMoveSection,
	desk.ActionDeleteSection:   tDeskDeleteSection,
	desk.ActionRestore:         tDeskRestore,
	desk.ActionLinkTask:        tDeskLinkTask,
	desk.ActionUnlinkTask:      tDeskUnlinkTask,
	desk.ActionMoveLink:        tDeskMoveLink,
	desk.ActionSend:            tDeskSend,
	desk.ActionSent:            tDeskSent,
	desk.ActionSentEarliest:    tDeskSentEarliest,
	desk.ActionSendProject:     tDeskSendProject,
	desk.ActionCopy:            tDeskCopy,
	desk.ActionMoveIn:          tDeskMoveIn,
	desk.ActionReturn:          tDeskReturn,
	desk.ActionReturnReset:     tDeskReturnReset,
	desk.ActionReturnRejected:  tDeskReturnRejected,
	desk.ActionReturnLost:      tDeskReturn,
	desk.ActionMaybeCleared:    tDeskMaybeCleared,
	desk.ActionSendComment:     tDeskSendComment,
	desk.ActionSendCommentAuto: tDeskSendCommentAuto,
	// an approval's outcome (Issue #292)
	desk.ActionApprovalSent:     tDeskApprovalSent,
	desk.ActionApprovalRejected: tDeskApprovalRejected,
	desk.ActionApprovalFailed:   tDeskApprovalFailed,
	desk.ActionApprovalHeld:     tDeskApprovalHeld,
}

// DescribeDeskActivity says what activity row a did, in l: "ローカルのタスクを作る: 手順".
func DescribeDeskActivity(l i18n.Lang, a readmodel.DeskActivity) string {
	what := tDeskUnknown.F(l, a.Action)
	if t, ok := deskActions[desk.Action(a.Action)]; ok {
		what = t.In(l)
	}
	if a.Name == "" {
		return what
	}
	return tOpOn.F(l, what, a.Name)
}

// noNote is a deskVerbs' note that says nothing.
var noNote i18n.Text

// deskVerbs are the short words of the TUI's ローカルの動き for each activity row (the list
// shows who, then this, then the name): a note after the name says more when it helps.
var deskVerbs = map[desk.Action]struct{ verb, note i18n.Text }{
	desk.ActionCreateTask:      {tVerbAdd, noNote},
	desk.ActionUpdateTask:      {tVerbChange, noNote},
	desk.ActionCompleteTask:    {tVerbComplete, noNote},
	desk.ActionReopenTask:      {tVerbReopen, noNote},
	desk.ActionMoveTask:        {tVerbMove, noNote},
	desk.ActionSetParent:       {tVerbParent, noNote},
	desk.ActionDeleteTask:      {tVerbDelete, noNote},
	desk.ActionAddComment:      {tVerbComment, noNote},
	desk.ActionEditComment:     {tVerbEditComment, noNote},
	desk.ActionDeleteComment:   {tVerbDelComment, noNote},
	desk.ActionDeleteAnchored:  {tVerbDeleteAll, tNoteSubsAndChats},
	desk.ActionCreateProject:   {tVerbCreate, tNoteProject},
	desk.ActionUpdateProject:   {tVerbChange, tNoteProject},
	desk.ActionDeleteProject:   {tVerbDelete, tNoteProject},
	desk.ActionCreateSection:   {tVerbAdd, tNoteSection},
	desk.ActionRenameSection:   {tVerbRename, tNoteSection},
	desk.ActionMoveSection:     {tVerbReorder, tNoteSection},
	desk.ActionDeleteSection:   {tVerbDelete, tNoteSection},
	desk.ActionRestore:         {tVerbRestore, noNote},
	desk.ActionLinkTask:        {tVerbLink, tNoteReference},
	desk.ActionUnlinkTask:      {tVerbUnlink, tNoteReference},
	desk.ActionMoveLink:        {tVerbMove, tNoteReference},
	desk.ActionSend:            {tVerbSend, noNote},
	desk.ActionSent:            {tVerbSent, noNote},
	desk.ActionSentEarliest:    {tVerbSent, tNoteEarliest},
	desk.ActionSendProject:     {tVerbSend, tNoteProject},
	desk.ActionCopy:            {tVerbCopy, tNoteFromAsana},
	desk.ActionMoveIn:          {tVerbMoveIn, tNoteFromAsana},
	desk.ActionReturn:          {tVerbReturn, tNoteUnsent},
	desk.ActionReturnReset:     {tVerbReturn, tNoteReset},
	desk.ActionReturnRejected:  {tVerbReturn, tNoteRefused},
	desk.ActionReturnLost:      {tVerbReturn, tNoteLost},
	desk.ActionMaybeCleared:    {tVerbChecked, tNoteNotInAsana},
	desk.ActionSendComment:     {tVerbSendComment, tNoteAsComment},
	desk.ActionSendCommentAuto: {tVerbSendAuto, tNoteAsComment},
	// an approval's outcome (Issue #292, design 3.3)
	desk.ActionApprovalSent:     {tVerbApprovalSent, noNote},
	desk.ActionApprovalRejected: {tVerbApprovalRejected, noNote},
	desk.ActionApprovalFailed:   {tVerbApprovalFailed, noNote},
	desk.ActionApprovalHeld:     {tVerbApprovalHeld, noNote},
}

// DeskActivityVerb says in a word or two, in l, what an activity row did (its action), for
// the TUI's ローカルの動き, and a note to show after the name ("" for none).
func DeskActivityVerb(l i18n.Lang, action string) (verb, note string) {
	if v, ok := deskVerbs[desk.Action(action)]; ok {
		return v.verb.In(l), v.note.In(l)
	}
	return action, ""
}

// deskClientRunes is how much of an MCP client's name DeskActor keeps.
const deskClientRunes = 10

// DeskActorChrome is how the screens name the Chrome extension (desk.ByChrome).
const DeskActorChrome = "Chrome"

// DeskActor names who wrote something local-only (created_by, changed_by, the activity's
// by) on the screen: あなた (the TUI), CLI, AI with the agent's client shortened
// ("AI claude" for mcp:claude-code, "AI CLI" for the CLI run by an agent), システム.
func DeskActor(l i18n.Lang, by string) string {
	switch {
	case by == desk.ByTUI:
		return tActorYou.In(l)
	case by == desk.ByCLI:
		return "CLI"
	case by == desk.ByCLIAgent:
		return "AI CLI"
	case by == desk.BySystem:
		return tActorSystem.In(l)
	case by == desk.ByWeb: // (an approval approved in the web page, Issue #292)
		return "Web"
	case by == desk.ByChrome: // (the user, in the Chrome extension: Issue #436)
		return DeskActorChrome
	case by == desk.ByMCP:
		return "AI"
	case desk.IsAI(by):
		return "AI " + shortClient(strings.TrimPrefix(by, "mcp:"))
	case by == "":
		return "?"
	}
	return termsafe.String(by)
}

// WatcherName is who a watching agent says it is (Issue #361): always "AI" and the whole
// name on one line, so that one that calls itself "tui" is not taken for the user.
func WatcherName(by string) string {
	name, isMCP := strings.CutPrefix(by, desk.ByMCP+":")
	if !isMCP {
		name = "CLI"
		if by == desk.ByMCP {
			name = ""
		}
	}
	return strings.TrimSpace("AI " + desk.OneLine(name))
}

// shortClient shortens an MCP client's name: its first word ("claude" of "claude-code" or
// "Claude Desktop"), at most deskClientRunes characters.
func shortClient(name string) string {
	name = termsafe.String(strings.TrimSpace(name))
	if i := strings.IndexAny(name, "-_ /."); i > 0 {
		name = name[:i]
	}
	if r := []rune(name); len(r) > deskClientRunes {
		name = string(r[:deskClientRunes])
	}
	return name
}
