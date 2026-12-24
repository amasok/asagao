package tui

import tea "charm.land/bubbletea/v2"

// What can be open over the panes, the uppermost first, in one table (Issue #386): the one
// that takes the keys is the one drawn and the one the footer is of. Several can be open at
// once, as what was read or written may come back while another is open: those under the
// uppermost wait, as they are, until it closes.
//
// Not in it: the question whether to move to a place another process asked for (arrive.go),
// which takes the end of whatever footer is shown, and y before anything else does.

// layer is something that can be open over the panes.
type layer struct {
	what string // its name (layer*)
	open func(*Model) bool

	// keys is a key pressed while it is the uppermost. keepsSaid: the key leaves what the
	// bottom line says.
	keys      func(m *Model, msg tea.KeyPressMsg) (tea.Model, tea.Cmd)
	keepsSaid bool

	// How it is drawn: a window over back, what is between the header and the footer h high;
	// a screen, w wide, in the place of the panes; or in the panes or the footer themselves.
	window  func(m *Model, back string, h int) string
	screen  func(m *Model, w, h int) string
	inPanes bool
	// shows: the window under it stays seen too
	shows bool
}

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
		keyMsg = tea.KeyPressMsg
		takes  = func(*Model, keyMsg) (tea.Model, tea.Cmd)
	)
	shown := func(k overlayKind) func(*Model) bool { return func(m *Model) bool { return m.showing(k) } }
	// what takes the key by its name, and what gives only the command
	named := func(f func(*Model, string) (tea.Model, tea.Cmd)) takes {
		return func(m *Model, msg keyMsg) (tea.Model, tea.Cmd) { return f(m, msg.String()) }
	}
	namedCmd := func(f func(*Model, string) tea.Cmd) takes {
		return func(m *Model, msg keyMsg) (tea.Model, tea.Cmd) { return m, f(m, msg.String()) }
	}
	cmd := func(f func(*Model, keyMsg) tea.Cmd) takes {
		return func(m *Model, msg keyMsg) (tea.Model, tea.Cmd) { return m, f(m, msg) }
	}
	layers = []layer{
		{
			what:   layerKeysNotice,
			open:   func(m *Model) bool { return m.keysWin },
			keys:   namedCmd((*Model).handleKeysNotice),
			window: (*Model).renderKeysNotice, shows: true, keepsSaid: true,
		},
		{
			what:   layerBulkAsk,
			open:   func(m *Model) bool { return m.bulkAsk != nil },
			keys:   named((*Model).handleBulkKey),
			window: (*Model).renderBulkAsk,
		},
		{
			what:   layerPrompt,
			open:   func(m *Model) bool { return m.prompt.mode != promptNone },
			keys:   (*Model).typeInPrompt,
			window: (*Model).renderPrompt,
		},
		{ // (in the place of the window it is chosen for)
			what: layerAskTo,
			open: (*Model).askToOpen,
			keys: (*Model).handlePickerKey,
			window: func(m *Model, back string, h int) string {
				return m.renderPickerOver(back, m.windowSize(askWinWidth, h), h)
			},
		},
		{
			what:   layerAskWindow,
			open:   func(m *Model) bool { return m.askWin != nil },
			keys:   namedCmd((*Model).handleAskWindowKey),
			window: (*Model).renderAskWindow,
		},
		{
			what:   layerWaitAsk,
			open:   func(m *Model) bool { return m.waiting.ask != nil && (m.showing(overlayWaiting) || m.chatScreen()) },
			keys:   namedCmd((*Model).handleWaitAsk),
			window: (*Model).renderWaitAsk,
		},
		{ // (of the window of v, beside the items shown: viewwindow.go)
			what:   layerFrame,
			open:   (*Model).frameFocused,
			keys:   cmd((*Model).handleFrameKey),
			window: (*Model).renderAct,
		},
		{
			what:   layerPicker,
			open:   func(m *Model) bool { return m.picker != nil },
			keys:   (*Model).handleChooserKey,
			window: (*Model).renderChooser,
		},
		{
			what:   layerAct,
			open:   func(m *Model) bool { return m.act != nil },
			keys:   (*Model).handleActKey,
			window: (*Model).renderAct,
		},

		// the screens, one at a time (overlay.go)
		{
			what:   layerWaiting,
			open:   shown(overlayWaiting),
			keys:   named((*Model).handleWaitingKey),
			screen: (*Model).renderWaiting,
		},
		{
			what:   layerStatuses,
			open:   shown(overlayStatuses),
			keys:   named((*Model).handleStatusKey),
			screen: (*Model).renderStatuses,
		},
		{
			what:   layerPullReviews,
			open:   shown(overlayPullReviews),
			keys:   named((*Model).handlePullReviewsKey),
			screen: (*Model).renderPullReviews,
		},
		{
			what:   layerAsk,
			open:   shown(overlayAsk),
			keys:   named((*Model).handleAskKey),
			screen: (*Model).renderAsk,
		},
		{
			what:   layerChatList,
			open:   shown(overlayChatList),
			keys:   cmd((*Model).handleChatListKey),
			screen: (*Model).renderChatList,
		},
		{
			what:   layerProposals,
			open:   shown(overlayProposals),
			keys:   namedCmd((*Model).handleProposalsKey),
			screen: (*Model).renderProposals,
		},
		{
			what:   layerOverview,
			open:   shown(overlayOverview),
			keys:   (*Model).handleOverviewKey,
			screen: (*Model).renderOverview,
		},
		{
			what:   layerGoals,
			open:   shown(overlayGoals),
			keys:   named((*Model).handleGoalKey),
			screen: (*Model).renderGoals,
		},
		{
			what:   layerHelp,
			open:   shown(overlayHelp),
			keys:   (*Model).handleHelpKey,
			screen: (*Model).renderHelp,
		},
		{
			what:   layerMenu,
			open:   shown(overlayMenu),
			keys:   (*Model).handleMoreKey,
			screen: func(m *Model, _, h int) string { return m.renderMore(m.renderBody(h), h) },
		},

		// in the panes
		{
			what:    layerSectionMove,
			open:    func(m *Model) bool { return m.secMove != nil },
			keys:    namedCmd((*Model).handleSectionMove),
			inPanes: true,
		},
		{
			what:    layerTaskMove,
			open:    func(m *Model) bool { return m.taskMove != nil },
			keys:    namedCmd((*Model).handleTaskMove),
			inPanes: true,
		},
		{ // (typed in the footer)
			what:    layerSearch,
			open:    func(m *Model) bool { return m.search.active },
			keys:    (*Model).handleSearchKey,
			inPanes: true,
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

// topIs reports whether the uppermost layer open is what (layer*).
func (m *Model) topIs(what string) bool {
	l := m.top()
	return l != nil && l.what == what
}
