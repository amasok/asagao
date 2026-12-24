package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// What can be open over the panes, the uppermost first, in one table (Issue #386): the one
// that takes the keys is the one drawn and the one the footer is of. Several can be open at
// once, as what was read or written may come back while another is open: those under the
// uppermost wait, as they are, until it closes.
//
// Not in it: the question whether to move to a place another process asked for (arrive.go),
// which takes the end of whatever footer is shown, and y before anything else does.

// layer is something that can be open over the panes. A new one says all of these but those
// said to be optional (TestLayersAreWhole).
type layer struct {
	what string // its name (layer*)
	open func(*Model) bool

	// keys is a key pressed while it is the uppermost. keepsSaid (optional): the key leaves
	// what the bottom line says.
	keys      func(m *Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd)
	keepsSaid bool

	// How it is drawn: a window over back, what is between the header and the footer h high;
	// a screen, w wide, in the place of the panes; or in the panes or the footer themselves.
	window  func(m *Model, back string, h int) string
	screen  func(m *Model, w, h int) string
	inPanes bool
	// shows (optional): the window under it stays seen too
	shows bool

	// The footer: its hints, in whose place what the last key did is said; or all of it.
	// few (optional): as few hints as the panes have on a narrow terminal.
	hints func(*Model) [][2]string
	few   bool
	foot  func(*Model) string

	// confirm (optional) is the question it is, to tell a new one from it (nil: none now):
	// a key pressed too early does not answer it (window.go). fits (optional) reports
	// whether it can be read whole in a window at r: else it closes (askwindow.go).
	confirm func(*Model) any
	fits    func(m *Model, r windowRect) bool

	// loses is what is lost of it by moving to another place, or by ending asagao (holds.go)
	loses loss
}

// loss is what loses what is open: moving to another place (asagao open), ending asagao.
type loss int

const (
	_            loss = iota // (not said)
	loseNothing              // it is only read, and opened again
	loseByMoving             // moving closes it
	loseByBoth
	loseByState // what is in it decides: rows of holds
)

// The names of the layers.
const (
	layerKeysNotice  = "the notice that the keys changed"
	layerBulkAsk     = "the question of a change to several tasks"
	layerPrompt      = "a text input"
	layerAskTo       = "the chooser of whom to ask"
	layerAskWindow   = "the window that asks the agent"
	layerWaitAsk     = "a question over what waits, or over an agent's screen"
	layerFrame       = "the views' frame"
	layerPicker      = "a chooser"
	layerAct         = "the window of a verb"
	layerWaiting     = "what waits"
	layerStatuses    = "the status updates"
	layerPullReviews = "a pull request's reviews"
	layerAsk         = "the conversation with the agent"
	layerChatList    = "the conversations"
	layerProposals   = "the proposals"
	layerOverview    = "the project's overview"
	layerGoals       = "the goals"
	layerHelp        = "the help"
	layerMenu        = "the space window"
	layerSectionMove = "a section being moved"
	layerTaskMove    = "a task being moved"
	layerSearch      = "the search being typed"
)

// layers are all of them, the uppermost first. (Filled in init: what they do looks at the
// table again.)
var layers []layer

func init() {
	type (
		press = tea.KeyPressMsg
		takes = func(*Model, press) (tea.Model, tea.Cmd)
	)
	shown := func(k overlayKind) func(*Model) bool { return func(m *Model) bool { return m.showing(k) } }
	// what takes the key by its name, and what gives only the command
	named := func(f func(*Model, string) (tea.Model, tea.Cmd)) takes {
		return func(m *Model, msg press) (tea.Model, tea.Cmd) { return f(m, msg.String()) }
	}
	namedCmd := func(f func(*Model, string) tea.Cmd) takes {
		return func(m *Model, msg press) (tea.Model, tea.Cmd) { return m, f(m, msg.String()) }
	}
	cmd := func(f func(*Model, press) tea.Cmd) takes {
		return func(m *Model, msg press) (tea.Model, tea.Cmd) { return m, f(m, msg) }
	}
	layers = []layer{
		{
			what:      layerKeysNotice,
			open:      func(m *Model) bool { return m.keysWin },
			keys:      namedCmd((*Model).handleKeysNotice),
			keepsSaid: true,
			window:    (*Model).renderKeysNotice,
			shows:     true,
			hints:     func(m *Model) [][2]string { return [][2]string{{"esc", tFootClose.In(m.lang)}} },
			loses:     loseByMoving, // (nothing written, but it is read first)
		},
		{
			what:    layerBulkAsk,
			open:    func(m *Model) bool { return m.bulkAsk != nil },
			keys:    named((*Model).handleBulkKey),
			window:  (*Model).renderBulkAsk,
			hints:   (*Model).bulkAskFooter,
			confirm: func(m *Model) any { return m.bulkAsk },
			fits:    (*Model).bulkAskFits,
			loses:   loseByBoth,
		},
		{
			what:   layerPrompt,
			open:   func(m *Model) bool { return m.prompt.mode != promptNone },
			keys:   (*Model).typeInPrompt,
			window: (*Model).renderPrompt,
			foot:   (*Model).promptFoot,
			loses:  loseByBoth,
		},
		{ // (in the place of the window it is chosen for)
			what: layerAskTo,
			open: (*Model).askToOpen,
			keys: (*Model).handlePickerKey,
			window: func(m *Model, back string, h int) string {
				return m.renderPickerOver(back, m.windowSize(askWinWidth, h), h)
			},
			foot:  (*Model).askWindowFoot,
			loses: loseByBoth,
		},
		{
			what:   layerAskWindow,
			open:   func(m *Model) bool { return m.askWin != nil },
			keys:   namedCmd((*Model).handleAskWindowKey),
			window: (*Model).renderAskWindow,
			foot:   (*Model).askWindowFoot,
			loses:  loseByBoth,
		},
		{
			what:    layerWaitAsk,
			open:    func(m *Model) bool { return m.waiting.ask != nil && (m.showing(overlayWaiting) || m.chatScreen()) },
			keys:    namedCmd((*Model).handleWaitAsk),
			window:  (*Model).renderWaitAsk,
			hints:   (*Model).waitAskFooter,
			confirm: func(m *Model) any { return m.waiting.ask },
			fits:    (*Model).waitAskFits,
			loses:   loseByBoth,
		},
		{ // (of the window of v, beside the items shown: viewwindow.go)
			what:    layerFrame,
			open:    (*Model).frameFocused,
			keys:    cmd((*Model).handleFrameKey),
			window:  (*Model).renderAct,
			hints:   (*Model).showFooter,
			confirm: func(m *Model) any { return m.act.show.frame.question() },
			fits:    func(m *Model, r windowRect) bool { return m.picker == nil || m.pickerFits(r) }, // (beside it)
			loses:   loseByBoth,
		},
		{
			what:    layerPicker,
			open:    func(m *Model) bool { return m.picker != nil },
			keys:    (*Model).handleChooserKey,
			window:  (*Model).renderChooser,
			hints:   (*Model).pickerFooter,
			confirm: (*Model).pickerQuestion,
			fits:    (*Model).pickerFits,
			loses:   loseByBoth,
		},
		{
			what:   layerAct,
			open:   func(m *Model) bool { return m.act != nil },
			keys:   (*Model).handleActKey,
			window: (*Model).renderAct,
			hints:  (*Model).actFooter,
			loses:  loseByBoth,
		},

		// the screens, one at a time (overlay.go)
		{
			what:   layerWaiting,
			open:   shown(overlayWaiting),
			keys:   named((*Model).handleWaitingKey),
			screen: (*Model).renderWaiting,
			hints:  (*Model).waitingFooter, few: true,
			confirm: (*Model).webKeysQuestion,
			fits:    func(*Model, windowRect) bool { return true }, // (a line of the screen, not a window)
			loses:   loseByState,
		},
		{
			what:   layerStatuses,
			open:   shown(overlayStatuses),
			keys:   named((*Model).handleStatusKey),
			screen: (*Model).renderStatuses, // (tells its keys itself)
			hints:  (*Model).footerHints, few: true,
			loses: loseNothing,
		},
		{
			what:   layerPullReviews,
			open:   shown(overlayPullReviews),
			keys:   named((*Model).handlePullReviewsKey),
			screen: (*Model).renderPullReviews, // (tells its keys itself)
			hints:  (*Model).footerHints, few: true,
			loses: loseNothing,
		},
		{
			what:   layerAsk,
			open:   shown(overlayAsk),
			keys:   named((*Model).handleAskKey),
			screen: (*Model).renderAsk,
			hints:  (*Model).askFooter, few: true,
			loses: loseByState,
		},
		{
			what:   layerChatList,
			open:   shown(overlayChatList),
			keys:   cmd((*Model).handleChatListKey),
			screen: (*Model).renderChatList,
			hints:  (*Model).chatListFooter, few: true,
			loses: loseByState,
		},
		{
			what:   layerProposals,
			open:   shown(overlayProposals),
			keys:   namedCmd((*Model).handleProposalsKey),
			screen: (*Model).renderProposals,
			hints:  (*Model).proposalsFooter, few: true,
			loses: loseByState,
		},
		{
			what:   layerOverview,
			open:   shown(overlayOverview),
			keys:   (*Model).handleOverviewKey,
			screen: (*Model).renderOverview,
			hints:  (*Model).overviewHints, few: true,
			loses: loseNothing,
		},
		{
			what:   layerGoals,
			open:   shown(overlayGoals),
			keys:   named((*Model).handleGoalKey),
			screen: (*Model).renderGoals,
			hints:  (*Model).goalHints, few: true,
			loses: loseNothing,
		},
		{
			what:   layerHelp,
			open:   shown(overlayHelp),
			keys:   (*Model).handleHelpKey,
			screen: (*Model).renderHelp,
			hints:  (*Model).helpFooter,
			loses:  loseByState, // (what the screen it is over holds)
		},
		{
			what:   layerMenu,
			open:   shown(overlayMenu),
			keys:   (*Model).handleMoreKey,
			screen: func(m *Model, _, h int) string { return m.renderMore(m.renderBody(h), h) },
			hints:  (*Model).moreFooter,
			loses:  loseByState,
		},

		// in the panes
		{
			what:    layerSectionMove,
			open:    func(m *Model) bool { return m.secMove != nil },
			keys:    namedCmd((*Model).handleSectionMove),
			inPanes: true,
			hints:   (*Model).sectionMoveFooter,
			loses:   loseByBoth,
		},
		{
			what:    layerTaskMove,
			open:    func(m *Model) bool { return m.taskMove != nil },
			keys:    namedCmd((*Model).handleTaskMove),
			inPanes: true,
			hints:   (*Model).taskMoveFooter,
			loses:   loseByBoth,
		},
		{ // (typed in the footer)
			what:    layerSearch,
			open:    func(m *Model) bool { return m.search.active },
			keys:    (*Model).handleSearchKey,
			inPanes: true,
			foot:    (*Model).searchFoot,
			loses:   loseByBoth,
		},
	}
}

// top is the uppermost layer open (nil: only the panes are shown).
func (m *Model) top() *layer {
	for i := range layers {
		if layers[i].open(m) {
			return &layers[i]
		}
	}
	return nil
}

// layerOpen reports whether a layer of those that are is open, maybe under another.
func (m *Model) layerOpen(are func(*layer) bool) bool {
	for i := range layers {
		if l := &layers[i]; are(l) && l.open(m) {
			return true
		}
	}
	return false
}

// coversChoosers reports whether something is open that a chooser opened now would be under.
func (m *Model) coversChoosers() bool {
	for i := range layers {
		switch l := &layers[i]; {
		case l.what == layerFrame: // (gives way to a chooser: frameFocused)
		case l.what == layerPicker:
			return false
		case l.open(m):
			return true
		}
	}
	return false
}

// layerOf is the layer named what (layer*).
func layerOf(what string) *layer {
	return &layers[slices.IndexFunc(layers, func(l layer) bool { return l.what == what })]
}

// topIs reports whether the uppermost layer open is what (layer*).
func (m *Model) topIs(what string) bool {
	l := m.top()
	return l != nil && l.what == what
}
