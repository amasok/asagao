package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What is open over the panes (layers.go): the uppermost is the one drawn, the one the
// footer is of and the one that takes the keys, whatever is under it (Issue #386).

// layerCase opens a layer, whatever else is open.
type layerCase struct {
	what string
	name string // when there are several of what
	open func(h *harness)
	mark string // what is seen of it, and of nothing else ("": a screen, or in the panes)
}

const (
	inWindow    = ", in a window"
	ofApprovals = ", the approvals"
)

func (c layerCase) id() string { return c.what + c.name }

func layerCases() []layerCase {
	task := readmodel.TaskSummary{GID: "t1", Name: "ソファを買う"}
	screen := func(k overlayKind) func(h *harness) { return func(h *harness) { h.m.openOverlay(k) } }
	askWin := func(h *harness) {
		h.m.askWin = &askWindow{target: askTarget{task: "t1", taskName: "ソファを買う"}, last: map[app.AskScope]readmodel.AgentChat{},
			gives: map[app.AskScope]string{}, projects: map[app.AskScope][]string{}}
	}
	return []layerCase{
		{what: layerKeysNotice, open: func(h *harness) { h.m.keysWin = true }, mark: tKeysNoticeTitle.In(i18n.Ja)},
		{what: layerBulkAsk, mark: "まとめて変えますか", open: func(h *harness) {
			h.m.bulkAsk = &bulkPlan{title: "まとめて変えますか", tasks: []readmodel.TaskSummary{task}, all: []readmodel.TaskSummary{task}}
		}},
		{what: layerPrompt, mark: "名前を入れる: ", open: func(h *harness) {
			h.m.openPrompt(promptState{mode: promptViewName, title: "名前を入れる: "})
		}},
		{what: layerPrompt, name: inWindow, mark: tAddTitle.In(i18n.Ja), open: func(h *harness) { h.m.openCreate() }},
		{what: layerAskTo, mark: "だれに頼むか", open: func(h *harness) {
			askWin(h)
			h.m.picker = &picker{remade: askToChooser, title: "だれに頼むか", items: []pickerItem{{label: "x"}}}
		}},
		{what: layerAskWindow, open: askWin, mark: tAskWin.In(i18n.Ja)},
		{what: layerWaitAsk, mark: "捨てますか", open: func(h *harness) {
			if h.m.overlay == overlayNone {
				h.m.openOverlay(overlayWaiting)
			}
			h.m.waiting.ask = &waitAsk{title: "捨てますか", do: func(*Model) tea.Cmd { return nil }}
		}},
		{what: layerFrame, open: func(h *harness) {
			h.m.openShow("")
			h.m.act.show.frame = &viewFrame{}
		}},
		{what: layerPicker, mark: "どれにするか", open: func(h *harness) {
			h.m.picker = &picker{title: "どれにするか", items: []pickerItem{{label: "x"}}}
		}},
		{what: layerAct, open: func(h *harness) { h.m.openShow("") }, mark: tShowTitle.In(i18n.Ja)},
		{what: layerWaiting, open: screen(overlayWaiting)},
		{what: layerWaiting, name: ofApprovals, open: func(h *harness) {
			h.m.openOverlay(overlayWaiting)
			h.m.apv.section = sectionApprovals
		}},
		{what: layerStatuses, open: screen(overlayStatuses)},
		{what: layerPullReviews, open: screen(overlayPullReviews)},
		{what: layerAsk, open: func(h *harness) {
			h.m.openOverlay(overlayAsk)
			h.m.askView = askScreen{phase: askAnswered, question: "q", turns: []askTurn{{question: "q", answer: "a"}}}
		}},
		{what: layerChatList, open: screen(overlayChatList)},
		{what: layerProposals, open: screen(overlayProposals)},
		{what: layerOverview, open: screen(overlayOverview)},
		{what: layerGoals, open: screen(overlayGoals)},
		{what: layerHelp, open: func(h *harness) { h.m.openHelp() }},
		{what: layerMenu, open: func(h *harness) { h.m.openMore() }},
		{what: layerSectionMove, open: func(h *harness) {
			secs := h.m.currentScope().sections
			h.m.secMove = &sectionMove{project: "p1", section: "s1", name: "家具", orig: secs, order: []string{"s1", "s2"}}
		}},
		{what: layerTaskMove, open: func(h *harness) {
			h.m.taskMove = &taskMove{project: "p1", section: "s2", gid: "t2", name: "転居届を出す", order: []string{"t2"}, from: []string{"t2"}}
		}},
		{what: layerSearch, open: func(h *harness) { h.m.search.active = true }},
	}
}

func layerNamed(what string) int {
	return slices.IndexFunc(layers, func(l layer) bool { return l.what == what })
}

// layerScreens are the screens, of which one is open at a time.
var layerScreens = []string{layerWaiting, layerStatuses, layerPullReviews, layerAsk, layerChatList, layerProposals, layerOverview,
	layerGoals, layerHelp, layerMenu}

// apart reports whether up can be open over low as two things: not two screens, nor what is
// a part of the other.
func apart(up, low string) bool {
	screen := func(what string) bool { return slices.Contains(layerScreens, what) }
	switch {
	case up == low, screen(up) && screen(low):
		return false
	case up == layerAskTo:
		return low != layerAskWindow && low != layerPicker && low != layerFrame
	case up == layerFrame:
		return low != layerPicker && low != layerAct
	case up == layerWaitAsk && screen(low):
		return slices.Contains([]string{layerWaiting, layerAsk, layerChatList, layerProposals}, low)
	}
	return true
}

// layerWrongs opens up over low and tells what does not go to up.
func layerWrongs(t *testing.T, clean *Model, up, low layerCase) []string {
	open := func(cases ...layerCase) *harness {
		m := *clean
		h := &harness{t: t, m: &m}
		for _, c := range cases {
			c.open(h)
		}
		return h
	}
	alone, h := open(up), open(low, up)
	var out []string
	wrong := func(why string) { out = append(out, why) }
	if top := h.m.top(); top == nil || top.what != up.what {
		t.Fatalf("%s over %s: the uppermost is %+v", up.what, low.what, top)
	}
	// (over the window of a verb a chooser is of it, drawn beside it; esc goes back to the
	// window, which the footer of a chooser and of the question says)
	verb := low.what == layerAct || low.what == layerFrame
	of := up.what == layerPicker && verb
	if foot, want := h.m.renderFooter(), alone.m.renderFooter(); foot != want && !of && !(up.what == layerBulkAsk && verb) {
		wrong("the footer is " + ansi.Strip(foot) + ", not " + ansi.Strip(want))
	}
	seen := h.screen()
	if !strings.Contains(seen, up.mark) {
		wrong(up.mark + " is not seen")
	}
	stays := of || up.what == layerKeysNotice || up.id() == layerPrompt && low.what == layerPicker // (typed in the footer)
	if low.mark != "" && !stays && strings.Contains(seen, low.mark) {
		wrong(low.mark + " is seen")
	}
	h.key("esc")
	if layers[layerNamed(up.what)].open(h.m) {
		wrong("esc did not close it")
	}
	if !layers[layerNamed(low.what)].open(h.m) {
		wrong("esc closed what is under it")
	}
	return out
}

// layerOrder is the order of the layers, written again: a row moved in the table changes
// who takes the keys. asks: it can be a question, whose answer waits until it was read.
var layerOrder = []struct {
	what string
	asks bool
}{
	{layerKeysNotice, false}, {layerBulkAsk, true}, {layerPrompt, false}, {layerAskTo, false}, {layerAskWindow, false},
	{layerWaitAsk, true}, {layerFrame, true}, {layerPicker, true}, {layerAct, false},
	{layerWaiting, false}, {layerStatuses, false}, {layerPullReviews, false}, {layerAsk, false}, {layerChatList, false},
	{layerProposals, false}, {layerOverview, false}, {layerGoals, false}, {layerHelp, false}, {layerMenu, false},
	{layerSectionMove, false}, {layerTaskMove, false}, {layerSearch, false},
}

// Every layer says all that is asked of it, and every screen (overlayKind) is one.
func TestLayersAreWhole(t *testing.T) {
	t.Parallel()
	if len(layers) != len(layerOrder) {
		t.Fatalf("%d layers, %d in layerOrder", len(layers), len(layerOrder))
	}
	for i, want := range layerOrder {
		l := layers[i]
		if l.what != want.what {
			t.Errorf("layer %d is %q, not %q", i, l.what, want.what)
		}
		if (l.confirm != nil) != want.asks || (l.fits != nil) != want.asks {
			t.Errorf("%s: a question %v, but confirm %v and fits %v", l.what, want.asks, l.confirm != nil, l.fits != nil)
		}
	}
	seen, opened := map[string]bool{}, map[string]bool{}
	for _, c := range layerCases() {
		opened[c.what] = true
	}
	for _, l := range layers {
		if seen[l.what] {
			t.Errorf("two layers are %q", l.what)
		}
		seen[l.what] = true
		ways := 0
		for _, has := range []bool{l.window != nil, l.screen != nil, l.inPanes} {
			if has {
				ways++
			}
		}
		if ways != 1 {
			t.Errorf("%s: drawn in %d ways", l.what, ways)
		}
		if l.open == nil || l.keys == nil || (l.hints == nil) == (l.foot == nil) || l.loses == 0 {
			t.Errorf("%s: whether it is open, its keys, its footer (one way) or what is lost of it is not said", l.what)
		}
		if !opened[l.what] {
			t.Errorf("%s: not in layerCases", l.what)
		}
	}
	for k := overlayNone + 1; k < overlayEnd; k++ {
		m := Model{overlay: k}
		if l := m.top(); l == nil || l.screen == nil {
			t.Errorf("screen %d is not in layers", k)
		}
	}
}

func TestUppermostLayerIsSeenAndTakesTheKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	cases := layerCases()
	for _, up := range cases {
		for _, low := range cases {
			if layerNamed(up.what) >= layerNamed(low.what) || !apart(up.what, low.what) {
				continue
			}
			for _, wrong := range layerWrongs(t, h.m, up, low) {
				t.Errorf("%s over %s: %s", up.id(), low.id(), wrong)
			}
		}
	}
}

// A view that could not be saved asks its name again, maybe under a question that was opened
// meanwhile: the footer is of the question, which the keys answer.
func TestNameAskedAgainUnderAQuestion(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	task := readmodel.TaskSummary{GID: "t1", Name: "ソファを買う"}
	h.m.bulkAsk = &bulkPlan{title: "まとめて変えますか", tasks: []readmodel.TaskSummary{task}, all: []readmodel.TaskSummary{task}}
	h.send(viewSavedMsg{project: h.m.viewsProject(), name: "今週", kind: viewSaveNew, err: errors.New("x")})
	if h.m.prompt.mode != promptViewName {
		t.Fatalf("not asked again: %v", h.m.prompt.mode)
	}
	if s := h.screen(); !strings.Contains(s, "まとめて変えますか") || strings.Contains(s, one(tPromptViewName.In(i18n.Ja))) {
		t.Errorf("not only the question is seen:\n%s", s)
	}
	h.key("esc")
	if s := h.screen(); h.m.bulkAsk != nil || !strings.Contains(s, one(tPromptViewName.In(i18n.Ja))) || h.m.prompt.input.Value() != "今週" {
		t.Errorf("the name is not asked after:\n%s", s)
	}
}

// The notice of the keys is read at the start, maybe after the user began to search.
func TestKeysNoticeOverTheSearch(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.key("/")
	h.typeText("牛")
	h.send(keysUsedMsg{before: true})
	if foot := ansi.Strip(h.m.renderFooter()); !h.m.keysWin || strings.Contains(foot, "牛") || !strings.Contains(foot, "esc") {
		t.Errorf("the footer is not the notice's: %q", foot)
	}
	h.key("esc")
	h.typeText("乳")
	if h.m.keysWin || h.m.search.input.Value() != "牛乳" {
		t.Errorf("the search did not go on: %q", h.m.search.input.Value())
	}
}

// A question under what is typed takes none of its keys, and is only just opened when it is
// seen: what was typed last does not answer it.
func TestQuestionUnderWhatIsTyped(t *testing.T) {
	t.Parallel()
	now := boardNow
	h := newHarness(t, 160, 40)
	h.m.deps.Now = func() time.Time { return now }
	h.openScopeOf("p1")
	h.m.openCreate()
	h.typeText("a")
	done := false
	h.m.picker = newConfirm(i18n.Ja, "消しますか", nil, pickerItem{label: "消す", act: func(*Model) tea.Cmd { done = true; return nil }})
	h.m.confirmAt = now
	h.typeText("y b")
	if v := h.m.prompt.input.Value(); v != "ay b" {
		t.Errorf("typed %q", v)
	}
	now = now.Add(time.Hour)
	h.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	h.m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.prompt.mode != promptNone || h.m.confirming() == nil {
		t.Fatalf("the question is not seen: prompt %v", h.m.prompt.mode)
	}
	h.m.Update(keyEnter())
	if h.m.picker == nil || done {
		t.Error("enter answered it at once")
	}
}

// teamsArrive are the teams read to put a new project in one: they come wherever the user
// is by then (forhere.go whenLeft).
func (h *harness) teamsArrive() {
	h.t.Helper()
	h.send(teamChoiceMsg{name: "新しい計画", teams: []readmodel.TeamView{{GID: "team1", Name: "家"}, {GID: "team2", Name: "仕事"}}})
	if h.m.picker == nil && len(h.m.teams) == 0 {
		h.t.Fatal("no chooser, nor one that waits")
	}
}

// choosesTeam reports whether the chooser of the team is the one open.
func (h *harness) choosesTeam() bool { return h.titled(tTeamChoice) }

// The choice of a team that comes late takes the place of no chooser: it waits for the one
// open, for one asked for by what was chosen there, and for another choice of a team.
func TestTeamsWaitForTheChooserOpen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	var reads tea.Cmd
	open := &picker{title: "先に開いた", items: []pickerItem{{label: "x", act: func(m *Model) tea.Cmd {
		m.picker = nil
		reads = m.forHere(func() tea.Msg { return savedSearchesLoadedMsg{searches: []readmodel.SavedSearch{{Name: "今週"}}} })
		return nil
	}}}}
	h.m.picker = open
	h.teamsArrive()
	h.teamsArrive()
	if h.m.picker != open {
		t.Fatalf("the chooser open was replaced: %+v", h.m.picker)
	}
	if !h.m.unsaved() {
		t.Error("the names typed are not held")
	}
	h.key("enter")
	if h.m.picker != nil {
		t.Fatalf("it did not wait for what was asked: %+v", h.m.picker)
	}
	h.run(reads)
	if !h.choosing("今週") {
		t.Fatalf("what was asked did not open: %+v", h.m.picker)
	}
	for i := range 2 {
		h.key("esc")
		if !h.choosesTeam() {
			t.Fatalf("the choice of a team %d did not come: %+v", i, h.m.picker)
		}
	}
	h.key("esc")
	if h.m.picker != nil || len(h.m.teams) != 0 {
		t.Errorf("left: %+v, %d", h.m.picker, len(h.m.teams))
	}
}

// A choice of a team that opened while something was still being read or written waits again
// when what comes of it opens a question in its place.
func TestTeamsWaitAgainWhenReplaced(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.m.picker = &picker{title: "先に開いた", items: []pickerItem{{label: "x", act: func(m *Model) tea.Cmd {
		m.picker = nil
		return func() tea.Msg { return resetDoneMsg{err: readmodel.ErrUnsentChanges} } // (asked again)
	}}}}
	h.teamsArrive()
	h.key("enter")
	if !h.titled(tResetAsk) || len(h.m.teams) != 1 {
		t.Fatalf("the question did not come, or the name is gone: %+v, %d", h.m.picker, len(h.m.teams))
	}
	h.key("esc")
	if !h.choosesTeam() || len(h.m.teams) != 0 {
		t.Fatalf("the choice of a team did not come back: %+v, %d", h.m.picker, len(h.m.teams))
	}
	h.key("esc")
	if h.m.picker != nil || len(h.m.teams) != 0 {
		t.Errorf("closed by the user, it came again: %+v, %d", h.m.picker, len(h.m.teams))
	}
}

// A key pressed twice on what was open neither chooses the team nor closes the choice of it.
func TestTeamsDropEarlyKeys(t *testing.T) {
	t.Parallel()
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyEscape}, {Code: 'q', Text: "q"}} {
		h := newHarness(t, 160, 40)
		now := testNow
		h.m.deps.Now = func() time.Time { return now }
		h.m.picker = &picker{title: "先に開いた", items: []pickerItem{{label: "x", act: func(m *Model) tea.Cmd {
			m.picker = nil
			return nil
		}}}}
		h.teamsArrive()
		h.send(k)
		h.send(k)
		if !h.choosesTeam() {
			t.Errorf("%s twice answered the choice of a team", k)
		}
		now = now.Add(confirmSettle)
		h.send(tea.KeyPressMsg{Code: tea.KeyEscape})
		if h.m.picker != nil {
			t.Errorf("%s: the choice of a team does not close", k)
		}
	}
}

// What was asked for and never comes keeps the choice of a team no longer than the user
// stays there.
func TestTeamsDoNotWaitForEver(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.m.forHere(func() tea.Msg { return nil })
	h.send(statusMsg(""))
	h.teamsArrive()
	if h.m.picker != nil {
		t.Fatal("it did not wait")
	}
	h.key("l")
	if !h.choosesTeam() {
		t.Errorf("it still waits: %+v", h.m.picker)
	}
}

// A chooser that comes over a screen takes the keys, as it is what is seen: the approvals
// under it are neither chosen nor approved.
func TestChooserThatComesTakesTheKeysOfTheScreen(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.m.openOverlay(overlayWaiting)
	h.m.apv.section = sectionApprovals
	h.teamsArrive()
	h.key("j")
	if h.m.picker == nil || h.m.picker.cursor != 1 {
		t.Fatalf("j did not go to the chooser: %+v", h.m.picker)
	}
	h.key("esc")
	if h.m.picker != nil || !h.m.showing(overlayWaiting) {
		t.Errorf("esc: chooser %v, the screen %v", h.m.picker != nil, h.m.showing(overlayWaiting))
	}
}

// What is being typed stays seen and typed when a chooser comes, and the chooser is there
// once it closes.
func TestChooserThatComesLeavesWhatIsTyped(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	h.m.openCreate()
	h.typeText("牛乳")
	h.teamsArrive()
	h.typeText("を買う")
	if s := h.screen(); !strings.Contains(s, "牛乳を買う") || strings.Contains(s, "新しい計画") {
		t.Fatalf("not what is typed is seen:\n%s", s)
	}
	h.key("esc", "esc") // (typed: asked again)
	if h.m.prompt.mode != promptNone || h.m.picker == nil || !strings.Contains(h.screen(), "新しい計画") {
		t.Errorf("the chooser is not there after: %+v\n%s", h.m.picker, h.screen())
	}
}

// The name of a view being typed in the frame stays when a chooser that came over it closes,
// whichever key closes it.
func TestChooserThatComesLeavesTheNameOfAView(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "q", "esc"} {
		h := newHarness(t, 160, 40)
		h.openScopeOf("p1")
		h.m.openShow("")
		h.m.act.show.frame = &viewFrame{naming: true}
		h.typeText("今週")
		h.teamsArrive()
		if !h.choosesTeam() {
			t.Fatal("no chooser over it")
		}
		h.key(key)
		if w := h.m.act; w == nil || w.show == nil || w.show.frame == nil || !w.show.frame.naming || w.show.frame.name != "今週" {
			t.Errorf("%s: the name is gone: %+v", key, w)
		}
	}
}

// A press on the items shown, under the notice of the keys, takes none of them.
func TestPressUnderTheKeysNotice(t *testing.T) {
	h, _ := cardFieldHarness(t)
	h.key("v", "p")
	h.screen()
	x, y := h.cellOf("担当者")
	h.m.picker.cursor = 1
	h.send(keysUsedMsg{before: true})
	h.press(x, y)
	if p := h.m.picker; !h.m.keysWin || p.drag != nil || p.cursor != 1 {
		t.Errorf("the press went under the notice: %+v", p)
	}
}

// What is pasted goes to the uppermost only: not to what is typed under a question.
func TestPasteGoesToTheUppermost(t *testing.T) {
	t.Parallel()
	h := newHarness(t, 160, 40)
	h.openScopeOf("p1")
	h.m.openCreate()
	h.typeText("牛乳")
	h.send(tea.PasteMsg{Content: "と卵"})
	h.m.bulkAsk = &bulkPlan{title: "まとめて変えますか"}
	h.send(tea.PasteMsg{Content: "とパン"})
	if v := h.m.prompt.input.Value(); v != "牛乳と卵" {
		t.Errorf("typed: %q", v)
	}
}
