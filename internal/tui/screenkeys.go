package tui

import (
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
)

// The keys that work only on one screen (not actions: they have no name in [keys]; Issue
// #326, design.md 2). Each screen's handler turns the key pressed into a command first
// (commandFor) and tells its cases apart by the command. The keys that move (j k ↑ ↓ g G
// ctrl+d …), enter and esc are not here: commandFor gives them back as they are.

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
	cmdDiscard     = ":discard"
	cmdGoOn        = ":go_on"
	cmdSendAll     = ":send_all"
	cmdOtherTab    = ":other_tab"
	cmdPrevTab     = ":prev_tab"
	cmdWaive       = ":waive"
	cmdAsk         = ":ask"
	cmdOut         = ":out"
	cmdSet         = ":set"
	cmdLane        = ":lane"
	cmdPick        = ":pick"
	cmdPickAll     = ":pick_all"
	cmdApprove     = ":approve"
	cmdEdit        = ":edit"
	cmdMore        = ":more_here"
	cmdComment     = ":comment"
	cmdComplete    = ":complete"
	cmdMove        = ":move"
	cmdCloseScreen = ":close_screen"
	cmdPrevious    = ":previous"
	cmdNext        = ":next"
	cmdPutLocal    = ":put_local"
	cmdProposals   = ":proposals"
	cmdAskOn       = ":ask_on"
	cmdChats       = ":chats"
	cmdNarrower    = ":narrower"
	cmdWider       = ":wider"
	cmdFirstColumn = ":first_column"
	cmdLastColumn  = ":last_column"
	cmdToday       = ":today"
	cmdFull        = ":full"
	cmdFind        = ":find"
)

// screenKey is one command of a screen: its name (for the help) and its keys. A line
// without a command is only told in the help: an operation reached another way now, or one
// whose key is an action's (the ⌂ tab's).
type screenKey struct {
	command string
	label   i18n.Text
	keys    []string
	// setting is the name in [keys] that chooses its keys (screenSettings; "": none does).
	// Its keys are read with screenKeysOf, never from keys.
	setting string
	// before are the keys it had in a version before, where they are not these: the help
	// tells them, and pressing one says where it went. moved is that: a key, or a command of
	// the same screen (":…"), told by the key it has now.
	before []string
	moved  string
}

// The names in [keys] of the keys that send and that discard what waits. They are not
// actions (ActionIDs): the space window does not find them.
const (
	settingSend    = "waiting_send"
	settingDiscard = "waiting_discard"
)

// ScreenSetting is a name in [keys] that chooses the keys of a command of the screens: its
// default key, and the only keys it takes (none of them is another command's where it works,
// so that no conflict has to be looked for).
type ScreenSetting struct {
	ID, Key string
	Usable  []string
}

// ScreenSettings are all of them.
func ScreenSettings() []ScreenSetting {
	return []ScreenSetting{
		{ID: settingSend, Key: "y", Usable: []string{"y", "a"}},
		{ID: settingDiscard, Key: "x", Usable: []string{"x", "d"}},
	}
}

// ScreenKeyNotices says, in l, which keys the user's [keys] (bindings) give to one of the
// ScreenSettings that it does not take: those are left out.
func ScreenKeyNotices(l i18n.Lang, bindings map[string][]string) []string {
	var out []string
	for _, s := range ScreenSettings() {
		for _, k := range bindings[s.ID] {
			if !slices.Contains(s.Usable, k) {
				out = append(out, tScreenKeyUnusable.F(l, s.ID, k, strings.Join(s.Usable, tScreenKeyOr.In(l))))
			}
		}
	}
	return out
}

// screenKeysOf are the keys of k: those the user's [keys] give it, of the ones it takes, or
// else its own.
func (m *Model) screenKeysOf(k screenKey) []string {
	if k.setting == "" {
		return k.keys
	}
	var out []string
	for _, s := range ScreenSettings() {
		if s.ID != k.setting {
			continue
		}
		for _, key := range m.deps.KeyBindings[s.ID] {
			if slices.Contains(s.Usable, key) && !slices.Contains(out, key) {
				out = append(out, key)
			}
		}
	}
	if len(out) == 0 {
		return k.keys
	}
	return out
}

// beforeOf are the keys k had before, but for those it has now.
func (m *Model) beforeOf(k screenKey) []string {
	now := m.screenKeysOf(k)
	return slices.DeleteFunc(slices.Clone(k.before), func(key string) bool { return slices.Contains(now, key) })
}

// screenKeys are the commands of each screen.
var screenKeys = map[screenID][]screenKey{
	screenOutbox: {
		{command: cmdGoOn, label: tCmdGoOn, keys: []string{"y"}, setting: settingSend, before: []string{"a"}, moved: cmdGoOn},
		{command: cmdSendAll, label: tCmdSendAll, keys: []string{"r"}},
		{command: cmdEdit, label: tCmdRewrite, keys: []string{"e"}},
		{label: tCmdKeepMine, before: []string{"l"}, moved: cmdGoOn},
		{label: tCmdTakeAsana, before: []string{"s"}, moved: cmdDiscard},
		{command: cmdDiscard, label: tCmdUndoChange, keys: []string{"x"}, setting: settingDiscard, before: []string{"d"}, moved: cmdDiscard},
		{label: tCmdRetry, before: []string{"R"}, moved: cmdGoOn},
		{command: cmdPick, label: tCmdPickUnsent, keys: []string{"V"}},
		{command: cmdPickAll, label: tCmdPickEvery, keys: []string{"*"}},
		{command: cmdOtherTab, label: tCmdOtherTab, keys: []string{"tab"}},
		{command: cmdPrevTab, label: tCmdPrevTab, keys: []string{"shift+tab"}},
		{command: cmdChats, label: tCmdChats, keys: []string{"A"}},
		{label: tActPasskeys, before: []string{"P"}, moved: "space w"},
		{command: cmdCloseScreen, label: tCmdCloseScreen, keys: []string{"!"}},
	},
	screenReplies: {
		{command: cmdComment, label: tCmdReply, keys: []string{"r", "c"}},
		{command: cmdWaive, label: tCmdWaive, keys: []string{"x"}},
		{command: cmdAsk, label: tCmdAskIt, keys: []string{"@"}},
		{command: cmdOut, label: tCmdOut, keys: []string{"o"}},
		{command: cmdOtherTab, label: tCmdOtherTab, keys: []string{"tab"}},
		{command: cmdChats, label: tCmdChats, keys: []string{"A"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, keys: []string{"!"}},
	},
	screenAgents: {
		{command: cmdComplete, label: tCmdComplete, keys: []string{"x"}},
		{command: cmdEdit, label: tCmdEditTask, keys: []string{"e"}},
		{command: cmdComment, label: tCmdCommentIt, keys: []string{"c"}},
		{command: cmdSet, label: tCmdSet, keys: []string{"s"}},
		{command: cmdMove, label: tCmdMoveIt, keys: []string{"m"}},
		{command: cmdDiscard, label: tCmdDeleteIt, keys: []string{"d"}},
		{command: cmdAsk, label: tCmdAskIt, keys: []string{"@"}},
		{command: cmdOut, label: tCmdOut, keys: []string{"o"}},
		{command: cmdOtherTab, label: tCmdOtherTab, keys: []string{"tab"}},
		{command: cmdChats, label: tCmdChats, keys: []string{"A"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, keys: []string{"!"}},
	},
	screenApprovals: {
		{command: cmdApprove, label: tCmdApprove, keys: []string{"y"}, setting: settingSend, before: []string{"a"}, moved: cmdApprove},
		{command: cmdDiscard, label: tCmdDrop, keys: []string{"x"}, setting: settingDiscard, before: []string{"d"}, moved: cmdDiscard},
		{command: cmdEdit, label: tCmdEditApproval, keys: []string{"e"}},
		{command: cmdPick, label: tCmdPick, keys: []string{"V"}, before: []string{"space"}},
		{command: cmdPickAll, label: tCmdPickAll, keys: []string{"*"}},
		{command: cmdLane, label: tCmdLane, keys: []string{"f"}, before: []string{"n"}, moved: "f"},
		{label: tCmdPreview, before: []string{"J"}, moved: "ctrl+d"},
		{label: tCmdPreview, before: []string{"K"}, moved: "ctrl+u"},
		{command: cmdOtherTab, label: tCmdOtherTab, keys: []string{"tab"}},
		{command: cmdChats, label: tCmdChats, keys: []string{"A"}}, // (on the list, not on one shown whole)
		{command: cmdCloseScreen, label: tCmdCloseScreen, keys: []string{"!"}},
	},
	screenApprovalEdit: { // (handleTableKey; ! closes it too, as on the list under it)
		{label: tCmdFixValue, keys: []string{"enter"}},
		{label: tCmdAddField, keys: []string{"enter"}, before: []string{"+"}},
		{command: cmdEdit, label: tCmdEditAll, keys: []string{"e"}, before: []string{"E"}},
		{command: cmdDiscard, label: tCmdDropField, keys: []string{"x"}, setting: settingDiscard, before: []string{"d"}, moved: cmdDiscard},
		{command: cmdDiscard, label: tCmdUndoField, keys: []string{"x"}, setting: settingDiscard, before: []string{"u", "d"}, moved: cmdDiscard},
		{command: cmdApprove, label: tCmdApproveSent, keys: []string{"y"}, setting: settingSend, before: []string{"a"}, moved: cmdApprove},
		{label: tCmdToApprovals, keys: []string{"esc"}},
	},
	screenAnchor: { // (but for esc, the actions' keys: localVerb)
		{label: tCmdAddLocal, keys: []string{"a"}},
		{label: tCmdCommentLocal, keys: []string{"c"}},
		{label: tCmdCommentEditor, keys: []string{"c ctrl+e"}, before: []string{"C"}},
		{label: tCmdComplete, keys: []string{"x"}},
		{label: tCmdEditLocal, keys: []string{"e"}},
		{label: tCmdMoveLocal, keys: []string{"m"}},
		{label: tCmdSendNote, keys: []string{"m l"}, before: []string{"~"}},
		{label: tSideDelete, keys: []string{"d"}, before: []string{"space Z"}},
		{label: tCmdMoreHere, keys: []string{"space"}},
		{command: cmdCloseScreen, label: tCmdCloseScreen, keys: []string{"esc"}, before: []string{";"}},
	},
	screenAsk: {
		{label: tCmdPageDown, before: []string{"space"}, moved: "ctrl+f"},
		{command: cmdProposals, label: tCmdProposals, keys: []string{"enter"}, before: []string{"p"}, moved: "enter"},
		{command: cmdAskOn, label: tCmdAskOn, keys: []string{"@"}, before: []string{"a"}, moved: "@"},
		{label: tCmdNewChat, before: []string{"n"}, moved: "@"},
		{command: cmdPrevious, label: tCmdTurns, keys: []string{"["}},
		{command: cmdNext, label: tCmdTurns, keys: []string{"]"}},
		{command: cmdOut, label: tCmdCopyAnswer, keys: []string{"o"}},
		{command: cmdPutLocal, label: tCmdPutLocal, keys: []string{"m"}, before: []string{"d"}, moved: "m"},
		{command: cmdChats, label: tCmdChats, keys: []string{"tab", "A"}, before: []string{"l"}, moved: "tab"},
		{command: cmdMore, label: tCmdMoreHere, keys: []string{"space"}},
	},
	screenAskWait: {
		{command: cmdDiscard, label: tCmdCancelAsk, keys: []string{"d"}},
		{command: cmdAskOn, label: tCmdAskOther, keys: []string{"@"}},
	},
	screenProposals: {
		{command: cmdApprove, label: tCmdAccept, keys: []string{"a"}, before: []string{"enter"}, moved: "a"},
		{command: cmdEdit, label: tCmdFixProposal, keys: []string{"e"}},
		{command: cmdDiscard, label: tCmdDropProp, keys: []string{"x"}, setting: settingDiscard, before: []string{"d"}, moved: cmdDiscard},
		{command: cmdPick, label: tCmdMarkProp, keys: []string{"V"}, before: []string{"space"}, moved: "V"},
		{command: cmdPickAll, label: tCmdMarkProps, keys: []string{"*"}, before: []string{"A"}, moved: "*"},
		{command: cmdFull, label: tCmdFullProp, keys: []string{"enter"}, before: []string{"v"}, moved: "enter"},
	},
	screenChatList: {
		{command: cmdFind, label: tCmdFindChat, keys: []string{"/"}},
		{command: cmdDiscard, label: tCmdDropChat, keys: []string{"d"}, before: []string{"x"}, moved: "d"},
		{command: cmdOtherTab, label: tCmdChatTabs, keys: []string{"tab"}},
	},
	screenActivity: {
		{command: cmdComment, label: tCmdReplyHere, keys: []string{"c"}},
		{command: cmdEdit, label: tCmdPutBack, keys: []string{"e"}},
		{command: cmdWaive, label: tCmdSeen, keys: []string{"x"}},
		{command: cmdOut, label: tCmdOut, keys: []string{"o"}},
	},
	screenBoard: {
		{command: cmdNarrower, label: tCmdColumnWidth, keys: []string{"{"}},
		{command: cmdWider, label: tCmdColumnWidth, keys: []string{"}"}},
		{command: cmdFirstColumn, label: tCmdEndColumn, keys: []string{"0"}},
		{command: cmdLastColumn, label: tCmdEndColumn, keys: []string{"$"}},
		{label: tCmdMoveCard, before: []string{"H"}, moved: "m m"},
		{label: tCmdMoveCard, before: []string{"L"}, moved: "m m"},
		{command: cmdPrevious, label: tCmdColumn, keys: []string{"["}},
		{command: cmdNext, label: tCmdColumn, keys: []string{"]"}},
	},
	screenTimeline: {
		{label: tCmdWeek, before: []string{"["}, moved: "["},
		{label: tCmdWeek, before: []string{"]"}, moved: "]"},
		{command: cmdPrevious, label: tCmdPeriod, keys: []string{"["}},
		{command: cmdNext, label: tCmdPeriod, keys: []string{"]"}},
		{command: cmdNarrower, label: tCmdDayWidth, keys: []string{"{"}},
		{command: cmdWider, label: tCmdDayWidth, keys: []string{"}"}},
		{command: cmdToday, label: tCmdToday, keys: []string{"."}},
	},
	screenCalendar: {
		{command: cmdPrevious, label: tCmdMonth, keys: []string{"["}, before: []string{"p", "["}, moved: "["},
		{command: cmdNext, label: tCmdMonth, keys: []string{"]"}, before: []string{"n", "]"}, moved: "]"},
		{command: cmdToday, label: tCmdToday, keys: []string{"."}},
	},
}

// movedScreenKey is what to say for key when it was a key of screen s and is not any more
// ("" when it was not, or is one of another command now).
func (m *Model) movedScreenKey(s screenID, key string) string {
	said := ""
	for _, k := range screenKeys[s] {
		if slices.Contains(m.screenKeysOf(k), key) {
			return ""
		}
		if said == "" && k.moved != "" && slices.Contains(k.before, key) {
			to := k.moved
			if strings.HasPrefix(to, ":") {
				to = m.screenKeyOf(s, to)
			}
			said = tKeyMoved.F(m.lang, key, to)
		}
	}
	return said
}

// commandFor is the command key gives on screen s, or key itself when it gives none (the
// keys that move, enter, esc).
func (m *Model) commandFor(s screenID, key string) string {
	for _, k := range screenKeys[s] {
		if k.command != "" && slices.Contains(m.screenKeysOf(k), key) {
			return k.command
		}
	}
	return key
}
