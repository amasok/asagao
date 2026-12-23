package tui

import (
	"slices"

	"github.com/amasok/asagao/internal/i18n"
)

// The keys that work only on one screen (not actions: they have no name in [keys]), in
// both sets of keys (Issue #326, design.md 2). Each screen's handler turns the key pressed
// into a command first (commandFor) and tells its cases apart by the command, so a change
// of keys never needs a second handler. The keys that move (j k ↑ ↓ g G ctrl+d …), enter
// and esc are the same in both sets and are not here: commandFor gives them back as they
// are.

type screenID int

const (
	screenOutbox       screenID = iota // the changes waiting to be sent (write.go)
	screenApprovals                    // the agents' changes awaiting approval (approval.go)
	screenReplies                      // the conversations awaiting a reply (waiting.go)
	screenAgents                       // the tasks agents wait for (waiting.go)
	screenApprovalEdit                 // the fields of one of them (approval_edit.go)
	screenAnchor                       // what hangs on an Asana task (anchor.go)
	screenAsk                          // a conversation with the agent (ask.go)
	screenBoard                        // the board (board.go)
	screenTimeline                     // the timeline (timeline.go)
	screenCalendar                     // the calendar (calendar.go)
	screenProposals                    // the proposals of an answer (proposals.go)
	screenChatList                     // the conversations with the agent (chatlist.go)
	screenActivity                     // ローカルの動き (activityverbs.go)
	screenAskWait                      // waiting for a watching agent's answer (askwatch.go)

	screenEnd // (how many)
)

// The commands of the screens. They start with ":", which no key does.
const (
	cmdKeepMine      = ":keep_mine"
	cmdTakeAsana     = ":take_asana"
	cmdDiscard       = ":discard"
	cmdRetry         = ":retry"
	cmdGoOn          = ":go_on"
	cmdSendAll       = ":send_all"
	cmdOtherTab      = ":other_tab"
	cmdPrevTab       = ":prev_tab"
	cmdWaive         = ":waive"
	cmdAsk           = ":ask"
	cmdOut           = ":out"
	cmdSet           = ":set"
	cmdPasskeys      = ":passkeys"
	cmdLane          = ":lane"
	cmdPreviewDown   = ":preview_down"
	cmdPreviewUp     = ":preview_up"
	cmdPick          = ":pick"
	cmdPickAll       = ":pick_all"
	cmdApprove       = ":approve"
	cmdEdit          = ":edit"
	cmdExclude       = ":exclude"
	cmdEditAll       = ":edit_all"
	cmdDropField     = ":drop_field"
	cmdUndoField     = ":undo_field"
	cmdAddField      = ":add_field"
	cmdSave          = ":save"
	cmdMore          = ":more_here"
	cmdAddSubtask    = ":add_subtask"
	cmdComment       = ":comment"
	cmdCommentEditor = ":comment_editor"
	cmdComplete      = ":complete"
	cmdMove          = ":move"
	cmdSendToAsana   = ":send_to_asana"
	cmdDeleteLocal   = ":delete_local"
	cmdCloseScreen   = ":close_screen"
	cmdPageDown      = ":page_down"
	cmdPrevious      = ":previous"
	cmdNext          = ":next"
	cmdPutLocal      = ":put_local"
	cmdProposals     = ":proposals"
	cmdAskOn         = ":ask_on"
	cmdNewChat       = ":new_chat"
	cmdChats         = ":chats"
	cmdNarrower      = ":narrower"
	cmdWider         = ":wider"
	cmdFirstColumn   = ":first_column"
	cmdLastColumn    = ":last_column"
	cmdCardLeft      = ":card_left"
	cmdCardRight     = ":card_right"
	cmdToday         = ":today"
	cmdFull          = ":full"
	cmdFind          = ":find"
)

// screenKey is one command of a screen: its name (for the help) and its keys in classic,
// and in verbs (nil: those of classic). moved is where a key that verbs does not have went.
type screenKey struct {
	command        string
	label          i18n.Text
	classic, verbs []string
	moved          string
	// inVerbs is the name in verbs, where the key does more there (the zero Text: label).
	inVerbs i18n.Text
}

// name is k's name in the key set.
func (k screenKey) name(l i18n.Lang, verbs bool) string {
	if s := k.inVerbs.In(l); verbs && s != "" {
		return s
	}
	return k.label.In(l)
}

// screenKeys are the commands of each screen. Most keys of verbs do not differ yet: the
// screens take them stage by stage (openspec tui-verbs tasks.md).
var screenKeys = map[screenID][]screenKey{
	screenOutbox: {
		{command: cmdGoOn, label: tCmdGoOn, verbs: []string{"a"}},
		{command: cmdSendAll, label: tCmdSendAll, verbs: []string{"r"}},
		{command: cmdEdit, label: tCmdRewrite, verbs: []string{"e"}},
		{command: cmdKeepMine, label: tCmdKeepMine, classic: []string{"l"}, verbs: []string{}, moved: "a"},
		{command: cmdTakeAsana, label: tCmdTakeAsana, classic: []string{"s"}, verbs: []string{}, moved: "d"},
		{command: cmdDiscard, label: tCmdUndoChange, classic: []string{"d"}},
		{command: cmdRetry, label: tCmdRetry, classic: []string{"R"}, verbs: []string{}, moved: "a"},
		{command: cmdPick, label: tCmdPickUnsent, verbs: []string{"V"}},
		{command: cmdPickAll, label: tCmdPickEvery, verbs: []string{"*"}},
		{command: cmdOtherTab, label: tCmdOtherTab, classic: []string{"tab"}},
		{command: cmdPrevTab, label: tCmdPrevTab, classic: []string{"shift+tab"}},
		{command: cmdPasskeys, label: tActPasskeys, classic: []string{"P"}, verbs: []string{}, moved: "space w"},
		{command: cmdCloseScreen, label: tCmdCloseScreen, classic: []string{"!"}},
	},
	screenReplies: {
		{command: cmdComment, label: tCmdReply, classic: []string{"c"}},
		{command: cmdWaive, label: tCmdWaive, classic: []string{"x"}},
		{command: cmdAsk, label: tCmdAskIt, verbs: []string{"@"}},
		{command: cmdOut, label: tCmdOut, verbs: []string{"o"}},
		{command: cmdOtherTab, label: tCmdOtherTab, classic: []string{"tab"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, classic: []string{"!"}},
	},
	screenAgents: {
		{command: cmdComplete, label: tCmdComplete, classic: []string{"x"}},
		{command: cmdEdit, label: tCmdEditTask, classic: []string{"e"}},
		{command: cmdComment, label: tCmdCommentIt, classic: []string{"c"}},
		{command: cmdSet, label: tCmdSet, verbs: []string{"s"}},
		{command: cmdMove, label: tCmdMoveIt, verbs: []string{"m"}},
		{command: cmdDiscard, label: tCmdDeleteIt, verbs: []string{"d"}},
		{command: cmdAsk, label: tCmdAskIt, verbs: []string{"@"}},
		{command: cmdOut, label: tCmdOut, verbs: []string{"o"}},
		{command: cmdOtherTab, label: tCmdOtherTab, classic: []string{"tab"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, classic: []string{"!"}},
	},
	screenApprovals: {
		{command: cmdApprove, label: tCmdApprove, classic: []string{"a"}},
		{command: cmdDiscard, label: tCmdDrop, classic: []string{"d"}},
		{command: cmdEdit, label: tCmdEditApproval, classic: []string{"e"}},
		{command: cmdExclude, label: tCmdExclude, classic: []string{"x"}, verbs: []string{}, moved: "e d"},
		{command: cmdPick, label: tCmdPick, classic: []string{"space"}, verbs: []string{"V"}},
		{command: cmdPickAll, label: tCmdPickAll, verbs: []string{"*"}},
		{command: cmdLane, label: tCmdLane, classic: []string{"n"}, verbs: []string{"f"}, moved: "f"},
		{command: cmdPreviewDown, label: tCmdPreview, classic: []string{"J"}, verbs: []string{}, moved: "ctrl+d"},
		{command: cmdPreviewUp, label: tCmdPreview, classic: []string{"K"}, verbs: []string{}, moved: "ctrl+u"},
		{command: cmdOtherTab, label: tCmdOtherTab, classic: []string{"tab"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, classic: []string{"!"}},
	},
	screenApprovalEdit: {
		{command: cmdEditAll, label: tCmdEditAll, classic: []string{"E"}},
		{command: cmdDropField, label: tCmdDropField, classic: []string{"d"}},
		{command: cmdUndoField, label: tCmdUndoField, classic: []string{"u"}},
		{command: cmdAddField, label: tCmdAddField, classic: []string{"+"}},
		{command: cmdSave, label: tCmdSave, classic: []string{"s"}},
	},
	screenAnchor: {
		{command: cmdAddSubtask, label: tCmdAddLocal, classic: []string{"a"}},
		{command: cmdComment, label: tCmdCommentLocal, classic: []string{"c"}},
		{command: cmdCommentEditor, label: tCmdCommentEditor, classic: []string{"C"}, verbs: []string{"c ctrl+e"}},
		{command: cmdComplete, label: tCmdComplete, classic: []string{"x"}},
		{command: cmdEdit, label: tCmdEditLocal, classic: []string{"e"}},
		{command: cmdMove, label: tCmdMoveLocal, classic: []string{"m"}},
		{command: cmdSendToAsana, label: tCmdSendNote, classic: []string{"~"}, verbs: []string{"m l"}},
		{command: cmdDeleteLocal, label: tSideDelete, classic: []string{"space Z"}, verbs: []string{"d"}},
		{command: cmdMore, label: tCmdMoreHere, classic: []string{"space"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, classic: []string{";"}, verbs: []string{"esc"}},
	},
	screenAsk: {
		{command: cmdPageDown, label: tCmdPageDown, classic: []string{"space"}, verbs: []string{}, moved: "ctrl+f"},
		{command: cmdProposals, label: tCmdProposals, classic: []string{"p"}, verbs: []string{"enter"}, moved: "enter"},
		{command: cmdAskOn, label: tCmdAskOn, classic: []string{"a"}, verbs: []string{"@"}, moved: "@"},
		{command: cmdNewChat, label: tCmdNewChat, classic: []string{"n"}, verbs: []string{}, moved: "@"},
		{command: cmdPrevious, label: tCmdTurns, classic: []string{"["}},
		{command: cmdNext, label: tCmdTurns, classic: []string{"]"}},
		{command: cmdOut, label: tCmdCopyAnswer, verbs: []string{"o"}},
		{command: cmdPutLocal, label: tCmdPutLocal, classic: []string{"d"}, verbs: []string{"m"}, moved: "m"},
		{command: cmdChats, label: tCmdChats, classic: []string{"l"}, verbs: []string{"tab"}, moved: "tab"},
		{command: cmdMore, label: tCmdMoreHere, verbs: []string{"space"}},
	},
	screenAskWait: {
		{command: cmdDiscard, label: tCmdCancelAsk, verbs: []string{"d"}},
		{command: cmdAskOn, label: tCmdAskOther, verbs: []string{"@"}},
	},
	screenProposals: {
		{command: cmdApprove, label: tCmdAccept, classic: []string{"enter"}, verbs: []string{"a"}, moved: "a"},
		{command: cmdEdit, label: tCmdFixProposal, classic: []string{"e"}},
		{command: cmdDiscard, label: tCmdDropProp, verbs: []string{"d"}},
		{command: cmdPick, label: tCmdMarkProp, classic: []string{"space"}, verbs: []string{"V"}, moved: "V"},
		{command: cmdPickAll, label: tCmdMarkProps, classic: []string{"A"}, verbs: []string{"*"}, moved: "*"},
		{command: cmdFull, label: tCmdFullProp, classic: []string{"v"}, verbs: []string{"enter"}, moved: "enter"},
	},
	screenChatList: {
		{command: cmdFind, label: tCmdFindChat, verbs: []string{"/"}},
		{command: cmdDiscard, label: tCmdDeleteChat, inVerbs: tCmdDropChat, classic: []string{"x"}, verbs: []string{"d"}, moved: "d"},
		{command: cmdOtherTab, label: tCmdChatTabs, classic: []string{"tab"}},
	},
	screenActivity: { // (classic has enter alone)
		{command: cmdComment, label: tCmdReplyHere, verbs: []string{"c"}},
		{command: cmdEdit, label: tCmdPutBack, verbs: []string{"e"}},
		{command: cmdWaive, label: tCmdSeen, verbs: []string{"x"}},
		{command: cmdOut, label: tCmdOut, verbs: []string{"o"}},
	},
	screenBoard: {
		{command: cmdNarrower, label: tCmdColumnWidth, classic: []string{"{"}},
		{command: cmdWider, label: tCmdColumnWidth, classic: []string{"}"}},
		{command: cmdFirstColumn, label: tCmdEndColumn, classic: []string{"0"}},
		{command: cmdLastColumn, label: tCmdEndColumn, classic: []string{"$"}},
		{command: cmdCardLeft, label: tCmdMoveCard, classic: []string{"H"}, verbs: []string{}, moved: "m m"},
		{command: cmdCardRight, label: tCmdMoveCard, classic: []string{"L"}, verbs: []string{}, moved: "m m"},
		{command: cmdPrevious, label: tCmdColumn, verbs: []string{"["}},
		{command: cmdNext, label: tCmdColumn, verbs: []string{"]"}},
	},
	screenTimeline: {
		{command: cmdPrevious, label: tCmdWeek, classic: []string{"["}, verbs: []string{}, moved: "["},
		{command: cmdNext, label: tCmdWeek, classic: []string{"]"}, verbs: []string{}, moved: "]"},
		{command: cmdPrevious, label: tCmdPeriod, verbs: []string{"["}},
		{command: cmdNext, label: tCmdPeriod, verbs: []string{"]"}},
		{command: cmdNarrower, label: tCmdDayWidth, classic: []string{"{"}},
		{command: cmdWider, label: tCmdDayWidth, classic: []string{"}"}},
		{command: cmdToday, label: tCmdToday, classic: []string{"."}},
	},
	screenCalendar: {
		{command: cmdPrevious, label: tCmdMonth, classic: []string{"p", "["}, verbs: []string{"["}, moved: "["},
		{command: cmdNext, label: tCmdMonth, classic: []string{"n", "]"}, verbs: []string{"]"}, moved: "]"},
		{command: cmdToday, label: tCmdToday, classic: []string{"."}},
	},
}

// keysIn are k's keys in verbs or classic.
func (k screenKey) keysIn(verbs bool) []string {
	if verbs && k.verbs != nil {
		return k.verbs
	}
	return k.classic
}

// movedScreenKey is what to say for key when it was a key of screen s that is another in
// verbs ("" when it was not).
func (m *Model) movedScreenKey(s screenID, key string) string {
	if !m.verbs() {
		return ""
	}
	for _, k := range screenKeys[s] {
		if k.moved != "" && slices.Contains(k.classic, key) && !slices.Contains(k.verbs, key) {
			return tKeyMoved.F(m.lang, key, k.moved)
		}
	}
	return ""
}

// commandFor is the command key gives on screen s, or key itself when it gives none (the
// keys that move, enter, esc).
func (m *Model) commandFor(s screenID, key string) string {
	for _, k := range screenKeys[s] {
		if slices.Contains(k.keysIn(m.verbs()), key) {
			return k.command
		}
	}
	return key
}
