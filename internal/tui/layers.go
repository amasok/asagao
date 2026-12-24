package tui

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
	shown := func(k overlayKind) func(*Model) bool { return func(m *Model) bool { return m.showing(k) } }
	layers = []layer{
		{what: layerKeysNotice, open: func(m *Model) bool { return m.keysWin }},
		{what: layerBulkAsk, open: func(m *Model) bool { return m.bulkAsk != nil }},
		{what: layerPrompt, open: func(m *Model) bool { return m.prompt.mode != promptNone }},
		{what: layerAskTo, open: (*Model).askToOpen}, // (over the window it is chosen for)
		{what: layerAskWindow, open: func(m *Model) bool { return m.askWin != nil }},
		{what: layerWaitAsk, open: func(m *Model) bool {
			return m.waiting.ask != nil && (m.showing(overlayWaiting) || m.chatScreen())
		}},
		{what: layerFrame, open: func(m *Model) bool { // (of the window of v, beside the items shown)
			return m.act != nil && m.act.show != nil && m.act.show.frame != nil && (m.picker == nil || m.cardFieldsWindow())
		}},
		{what: layerPicker, open: func(m *Model) bool { return m.picker != nil }},
		{what: layerAct, open: func(m *Model) bool { return m.act != nil }},

		// the screens, one at a time (overlay.go)
		{what: layerWaiting, open: shown(overlayWaiting)},
		{what: layerStatuses, open: shown(overlayStatuses)},
		{what: layerPullReviews, open: shown(overlayPullReviews)},
		{what: layerAsk, open: shown(overlayAsk)},
		{what: layerChatList, open: shown(overlayChatList)},
		{what: layerProposals, open: shown(overlayProposals)},
		{what: layerOverview, open: shown(overlayOverview)},
		{what: layerGoals, open: shown(overlayGoals)},
		{what: layerHelp, open: shown(overlayHelp)},
		{what: layerMenu, open: shown(overlayMenu)},

		// in the panes
		{what: layerSectionMove, open: func(m *Model) bool { return m.secMove != nil }},
		{what: layerTaskMove, open: func(m *Model) bool { return m.taskMove != nil }},
		{what: layerSearch, open: func(m *Model) bool { return m.search.active }},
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
