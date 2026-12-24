package tui

import "slices"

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
	shown := func(k overlayKind) func(*Model) bool { return func(m *Model) bool { return m.showing(k) } }
	layers = []layer{
		{
			what: layerKeysNotice, open: func(m *Model) bool { return m.keysWin },
			window: (*Model).renderKeysNotice, shows: true,
		},
		{
			what: layerBulkAsk, open: func(m *Model) bool { return m.bulkAsk != nil },
			window: (*Model).renderBulkAsk,
		},
		{
			what: layerPrompt, open: func(m *Model) bool { return m.prompt.mode != promptNone },
			window: (*Model).renderPrompt,
		},
		{
			what: layerAskTo, open: (*Model).askToOpen, // (in the place of the window it is chosen for)
			window: func(m *Model, back string, h int) string {
				return m.renderPickerOver(back, m.windowSize(askWinWidth, h), h)
			},
		},
		{
			what: layerAskWindow, open: func(m *Model) bool { return m.askWin != nil },
			window: (*Model).renderAskWindow,
		},
		{
			what:   layerWaitAsk,
			open:   func(m *Model) bool { return m.waiting.ask != nil && (m.showing(overlayWaiting) || m.chatScreen()) },
			window: (*Model).renderWaitAsk,
		},
		{ // (of the window of v, beside the items shown: viewwindow.go)
			what: layerFrame, open: (*Model).frameFocused,
			window: (*Model).renderAct,
		},
		{
			what: layerPicker, open: func(m *Model) bool { return m.picker != nil },
			window: (*Model).renderChooser,
		},
		{
			what: layerAct, open: func(m *Model) bool { return m.act != nil },
			window: (*Model).renderAct,
		},

		// the screens, one at a time (overlay.go)
		{
			what: layerWaiting, open: shown(overlayWaiting),
			screen: (*Model).renderWaiting,
		},
		{
			what: layerStatuses, open: shown(overlayStatuses),
			screen: (*Model).renderStatuses,
		},
		{
			what: layerPullReviews, open: shown(overlayPullReviews),
			screen: (*Model).renderPullReviews,
		},
		{
			what: layerAsk, open: shown(overlayAsk),
			screen: (*Model).renderAsk,
		},
		{
			what: layerChatList, open: shown(overlayChatList),
			screen: (*Model).renderChatList,
		},
		{
			what: layerProposals, open: shown(overlayProposals),
			screen: (*Model).renderProposals,
		},
		{
			what: layerOverview, open: shown(overlayOverview),
			screen: (*Model).renderOverview,
		},
		{
			what: layerGoals, open: shown(overlayGoals),
			screen: (*Model).renderGoals,
		},
		{
			what: layerHelp, open: shown(overlayHelp),
			screen: (*Model).renderHelp,
		},
		{
			what: layerMenu, open: shown(overlayMenu),
			screen: func(m *Model, _, h int) string { return m.renderMore(m.renderBody(h), h) },
		},

		// in the panes
		{
			what: layerSectionMove, open: func(m *Model) bool { return m.secMove != nil },
			inPanes: true,
		},
		{
			what: layerTaskMove, open: func(m *Model) bool { return m.taskMove != nil },
			inPanes: true,
		},
		{ // (typed in the footer)
			what: layerSearch, open: func(m *Model) bool { return m.search.active },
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

// --- drawing ---

// renderLayers is what is shown between the header and the footer, h high: the uppermost
// layer over the screen open, or over the panes.
func (m *Model) renderLayers(h int) string {
	var windows []*layer
	for i := range layers {
		l := &layers[i]
		if !l.open(m) {
			continue
		}
		if l.window == nil {
			break
		}
		windows = append(windows, l)
		if !l.shows {
			break
		}
	}
	body := m.renderScreen(h)
	for _, l := range slices.Backward(windows) {
		body = l.window(m, body, h)
	}
	return body
}

// renderScreen is the screen open, or the panes, without the windows over it.
func (m *Model) renderScreen(h int) string {
	for i := range layers {
		if l := &layers[i]; l.screen != nil && l.open(m) {
			return l.screen(m, m.width, h)
		}
	}
	return m.renderBody(h)
}

// renderPrompt draws the window that is typed in over back; the other inputs are in the
// footer, under the chooser they were opened from.
func (m *Model) renderPrompt(back string, h int) string {
	switch {
	case m.writing(): // (writewindow.go)
		return m.renderWrite(back, h)
	case m.questionTyped(): // (in its row: askverbs.go)
		return m.renderAskWindow(back, h)
	case m.picker != nil && m.act == nil && m.askWin == nil: // (the time entries)
		return m.renderChooser(back, h)
	}
	return back
}

// questionTyped reports whether what is typed is the question of the window that asks the
// agent.
func (m *Model) questionTyped() bool { return m.askWin != nil && m.prompt.mode == promptAsk }

// renderChooser draws the chooser open over back: beside the window of the verb it is of, in
// a window of its own, or in the place of the panes.
func (m *Model) renderChooser(back string, h int) string {
	switch {
	case m.act != nil:
		return m.renderAct(back, h)
	case !m.pickerAsWindow():
		body := m.renderPicker(m.width, h)
		m.picker.area.top += headerHeight // (the rows above the body)
		return body
	case m.picker.confirm:
		return m.renderPickerOver(back, m.windowSize(confirmWidth, h), h)
	}
	return m.renderPickerOver(back, m.windowSize(actWidth, h), h)
}
