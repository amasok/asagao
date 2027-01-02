package tui

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// What the user would lose (holds.go; openspec tui-quit design-state.md 1 章): every field
// of the Model is sorted into it, or said not to matter.

// heldField is a field that holds something: only it set (over the screen over) puts row
// what of holds on, and nothing that the row does not say.
type heldField struct {
	field string // as modelFields names it
	over  overlayKind
	what  string
	want  string // "me": both moving and ending lose it; "m": moving only; "e": ending only
	set   func(m *Model)
}

var heldFields = []heldField{
	{"act", 0, layerAct, "me", func(m *Model) { m.act = &actWindow{} }},
	{"act", 0, layerFrame, "me", func(m *Model) { m.act = &actWindow{show: &showState{frame: &viewFrame{}}} }},
	{"picker", 0, layerPicker, "me", func(m *Model) { m.picker = &picker{} }},
	{"askWin", 0, layerAskWindow, "me", func(m *Model) { m.askWin = &askWindow{} }},
	{"askWin", 0, layerAskTo, "me", func(m *Model) { m.askWin, m.picker = &askWindow{}, &picker{remade: askToChooser} }},
	{"prompt", 0, layerPrompt, "me", func(m *Model) { m.prompt.mode = promptDue }},
	{"search.active", 0, layerSearch, "me", func(m *Model) { m.search.active = true }},
	{"bulkAsk", 0, layerBulkAsk, "me", func(m *Model) { m.bulkAsk = &bulkPlan{} }},
	{"secMove", 0, layerSectionMove, "me", func(m *Model) { m.secMove = &sectionMove{} }},
	{"taskMove", 0, layerTaskMove, "me", func(m *Model) { m.taskMove = &taskMove{} }},
	{"sendAfterEdit", 0, holdSendAfter, "me", func(m *Model) { m.sendAfterEdit = &deskChoice{} }},
	{"arrive.askFor", 0, holdAskMove, "me", func(m *Model) { m.arrive.askFor = &arrival{} }},
	{"arrive.held", 0, holdArrived, "e", func(m *Model) { m.arrive.held = &arrival{at: m.deps.Now()} }},
	{"editorOpen", 0, holdEditor, "me", func(m *Model) { m.editorOpen = true }},
	{"wk", 0, holdPasskeys, "me", func(m *Model) { m.wk = &webKeys{} }},
	{"win.search", overlayMenu, holdMenuTyping, "me", func(m *Model) { m.win.search.typing = true }},
	{"chatList.finding", overlayChatList, holdChatList, "me", func(m *Model) { m.chatList.finding = true }},
	{"waiting.ask", overlayChatList, layerWaitAsk, "me", func(m *Model) { m.waiting.ask = &waitAsk{} }},
	{"waiting.ask", overlayWaiting, layerWaitAsk, "me", func(m *Model) { m.waiting.ask = &waitAsk{} }},
	{"waiting.ask", 0, holdUnsent, "e", func(m *Model) { m.waiting.ask = &waitAsk{} }},
	{"waiting.edit", overlayWaiting, holdUnsentShown, "me", func(m *Model) { m.waiting.edit = &unsentEdit{} }},
	{"waiting.edit", 0, holdUnsent, "e", func(m *Model) { m.waiting.edit = &unsentEdit{} }},
	{"waiting.picked", overlayWaiting, holdUnsentMarks, "me", func(m *Model) { m.waiting.picked = map[int64]bool{1: true} }},
	{"helpFrom", overlayHelp, holdUnsentMarksOff, "e", func(m *Model) {
		m.helpFrom, m.waiting.picked = overlayWaiting, map[int64]bool{1: true}
	}},
	{"list.marked", 0, holdMarks, "me", func(m *Model) { m.list.marked = map[string]bool{"501": true} }},
	{"asanaState.inboxMarks", 0, holdMarks, "me", func(m *Model) { m.inboxMarks = map[string]bool{"1": true} }},
	{"apv.asking", 0, holdDiscard, "me", func(m *Model) { m.apv.asking = true }},
	{"waiting.asking", 0, holdDiscard, "me", func(m *Model) { m.waiting.asking = true }},
	{"apv.picked", 0, holdApprovalMarks, "me", func(m *Model) { m.apv.picked = map[string]bool{tuiApvID: true} }},
	{"apv.queue", overlayWaiting, holdQueue, "e", func(m *Model) { m.apv.queue = []string{tuiApvID} }},
	{"apv.screen", overlayHelp, holdApprovalOff, "e", func(m *Model) {
		m.helpFrom, m.apv.screen = overlayWaiting, &approvalView{edit: &apvEdit{}}
	}},
	{"approvalView.edit", overlayWaiting, holdApproval, "me", func(m *Model) { m.apv.screen = &approvalView{edit: &apvEdit{}} }},
	{"approvalView.phase", overlayWaiting, holdApprovalSend, "m", func(m *Model) { m.apv.screen = &approvalView{phase: apvApproving} }},
	{"approvalView.phase", overlayWaiting, holdApprovalSend, "m", func(m *Model) { m.apv.screen = &approvalView{phase: apvWriting} }},
	{"approvalView.leftAt", overlayWaiting, holdQueue, "e", func(m *Model) { m.apv.screen = &approvalView{leftAt: "/x"} }},
	{"overlay", 0, holdAskShown, "m", func(m *Model) { m.overlay = overlayAsk }},
	{"helpFrom", overlayHelp, holdAskShown, "m", func(m *Model) { m.helpFrom = overlayAsk }},
	{"helpFrom", overlayHelp, holdProposals, "m", func(m *Model) { m.helpFrom = overlayProposals }},
	{"keysWin", 0, layerKeysNotice, "m", func(m *Model) { m.keysWin = true }},
	{"overlay", overlayNone, holdProposals, "m", func(m *Model) { m.overlay = overlayProposals }},
	{"proposals.picked", overlayNone, holdProposalMarks, "me", func(m *Model) { m.overlay, m.proposals.picked = overlayProposals, map[int]bool{1: true} }},
	{"proposals.dropped", overlayNone, holdProposalMarks, "me", func(m *Model) { m.overlay, m.proposals.dropped = overlayProposals, map[int]bool{1: true} }},
	{"rewritten", 0, holdRewritten, "e", func(m *Model) {
		m.rewritten = map[proposalTurn]rewritten{{"c", 1}: {names: map[int]string{1: "n"}}}
	}},
	{"askView.draft", 0, holdConversation, "e", func(m *Model) { m.askView.draft = "q" }},
	{"askView.turns", 0, holdConversation, "e", func(m *Model) { m.askView.turns = []askTurn{{}, {notKept: errors.New("x")}} }},
	{"askTurn.err", 0, holdConversation, "e", func(m *Model) { m.askView.turns = []askTurn{{err: errors.New("x")}} }},
	{"askTurn.notKept", 0, holdConversation, "e", func(m *Model) { m.askView.turns = []askTurn{{notKept: errors.New("x")}} }},
	{"askView.back", 0, holdConversation, "e", func(m *Model) { m.askView.back = &askScreen{draft: "q"} }},
	{"chatList.fromAsk", overlayChatList, holdUnderList, "me", func(m *Model) {
		m.chatList.fromAsk, m.askView.draft = true, "q"
	}},
	{"helpFrom", overlayHelp, holdUnderList, "me", func(m *Model) {
		m.helpFrom, m.chatList.fromAsk, m.askView.draft = overlayChatList, true, "q"
	}},
	{"teams", 0, holdTeams, "e", func(m *Model) { m.teams = []teamChoiceMsg{{name: "n"}} }},
	{"leftSaid", 0, holdLeftSaid, "me", func(m *Model) { m.leftSaid = true }},
}

// wholeFields are the pointers (and prompt) of which only being open matters: what is in
// them is lost with them, so their own fields are not listed.
var wholeFields = []string{"act", "picker", "askWin", "prompt", "bulkAsk", "secMove", "taskMove", "sendAfterEdit", "wk"}

// busyFields are looked at while something is written or sent (busyNow, closing.go).
var busyFields = strings.Fields(`
	askView.phase askView.req askView.placing asks.running
	approvalView.phase apv.previews
	outboxView.send githubPush.running proposals.applying
	asanaState.fieldSaving asanaState.fieldQueued cardFieldsState.cardFieldsSaving cardFieldsState.cardFieldsQueued
`)

// viewFields may go when asagao ends: how things are shown, what was read from the store,
// what is counted, and what the program is made of.
var viewFields = map[string]string{
	// (status: what it says that is nowhere else is told by leftSaid, sayLeft)
	// (explaining: the user's own command lives on when asagao ends, explain.go)
	"": `actSeq bulkDeskSkipped confirmAt copySeq ctx dark detailRatio explaining focus ghView githubLoginSaid
		height hideDetail hideSidebar keysTold lang listZoom mode noColor opening rowLostAt scopeCursor scopes
		scopesSeq selectProjectAfter status width windowSeq zoom`,
	"acts":       "asks onlyNew read rows side who",
	"agents":     "closed last mine now seq shown", // (the requests themselves are in the store)
	"anchorView": "back cursor data err follow found full gid loaded name off top want",
	"apv": `all armed chosen cursor filter items listTop openPending pos previewAgain previewLoadSeq
		previewLoading previewSeq results section settleUntil total tracked want wantPending`,
	// (table: its values are the store's, but the one in edit)
	"approvalView": `changes cut id kind lines linesKey listFP listState loadSeq loadedAt local err names now
		outside people preview readAt refs results review sc showAgent table top`,
	// (backAt, imagesOpen, lastInput: recent_input, whyNot)
	"asked":      "at fresh out seq",
	"arrive":     "askAt backAt imagesOpen lastInput movedAt notice readSeq scopesRead settleUntil",
	"asanaState": "inbox inboxUnread outbox planOff planSeq syncState tmpl",
	"askTurn":    "answer answeredBy at question seq took truncated",
	// (waitFetch: with phase and req)
	"askView": `asker cancel chatAgent chatID jump nAll nTarget offset open question replaces seq stale started
		target to waitFetch win`,
	"asks":            "cancels wg",
	"auditNotes":      "mu now pending told",
	"board":           "col colOffset colW lines row",
	"cache":           "cellH cellW inline inlineDirty loads md nextImageID texts",
	"cal":             "day month tasks",
	"cardFieldsState": "cardFields cardFieldsGen cardFieldsKnown cardFieldsLocal cardFieldsProject",
	"chatList":        "all asks cursor err items nAll nTarget query target top",
	"choosing":        "sectionProject", // (with the picker open)
	"deps": `Accent Agent App Audit AuthScopes BackupDir CacheDir ConfigFile CopyText DeskPoll Explain InlineImages
		KeyBindings Keymap Lane Lang LastInput Now OpenLoopback OpenURL PrepareApprovalKey Remote RemoteNotice
		RemoteSession RunEditor Searches Start SyncInterval Theme ViewImages Views WebApproval
		WebApprovalOthersCanWrite WebCredentials WebRegistrar WebSettle`,
	"desk": `acts anchors asanaRev asanaRevKnown awaiting defaultName notice noticeUntil notified notifiedKnown on
		rev revKnown seen waitingAgents`,
	"detail": `anchored backGID backTab bare cursor drawnFields fetchingFor follow gh ghAsked ghFailed ghFetching gone
		items me meGID pinned pulls pullsAsked queuedDrawn renderedActive returnTo rows sentNote sentTo seq stack
		startOffered tab task view`,
	"githubHeld": "held until",
	"githubPush": "again tries", // (the changes are in the outbox)
	"goals":      "current cursor extra fetched goal list note offset pf pfs pfsFetched portfolios seq stack",
	"help":       "search settings tab top",
	"lastEnter":  "at wait",
	"list": `all anchors assigneeFilters collapsed collapsedScope colsCache cursor deskAssignee deskDeps dest expanded
		fieldFilters filter grouping lines localWhere offset pulls rows saved scope selectAfter seq tagFilters
		tagsAll top viewCols where`,
	"outboxView":   "acted cursor discards ops top who",
	"ov":           "data project read seq shown waiting why",
	"overviewView": "back data offset",
	// (bodies, names: rewritten has them)
	"proposals": "bodies names cursor full fullOffset seq settledAt top tp",
	"pullView":  "err id lines offset title",
	"search":    "input query remote",
	"st": `accent approval approvalColor bar border chipAsk chipAsked chipFg chipFix chipGray chipMark chipText
		chipUnsent danger diffAddWord diffDelWord dim done due errorText footer footerKey githubText
		header headerFilter headerScope hintText itemBar
		itemBg itemBlurBg itemSelBg keyCap label line lineFocus local localHead localText markBar markBg milestone
		muted ok overdue paneTitle sectionHeader selected selectedBlur tag tlEven tlOdd tlSel today warn who
		windowBg windowSel`,
	"start": `busy detailOnly final lead listSeq notes opened other prefix read readDone readErr readSeq scopesOK
		scopesSeq stage syncFailed target viewLeft viewName waitFetch waitSync waitText want`,
	"statusView": "offset updates",
	"tl":         "dayW follow start",
	"vw":         "chosen err loading me project views",
	"waiting":    "agentCursor agents choose lastSend loaded replies replyCursor seq settleAt settleDraw top",
	"win":        "cursor group kind top",
	"work":       "mu n said shut",
}

// modelFields are the fields of Model, and of the structs of this package it has directly
// (embedded, by value or by pointer), as "field" or "field.inner"; and of the approval's
// screen and the turns of a conversation, by their type's name.
func modelFields() []string {
	model := reflect.TypeFor[Model]()
	var out []string
	inner := func(name string, t reflect.Type) {
		for f := range t.Fields() {
			out = append(out, name+"."+f.Name)
		}
	}
	for f := range model.Fields() {
		t := f.Type
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t.Name() != "" && t.PkgPath() != model.PkgPath() || slices.Contains(wholeFields, f.Name) {
			out = append(out, f.Name)
			continue
		}
		inner(f.Name, t)
	}
	inner("approvalView", reflect.TypeFor[approvalView]())
	inner("askTurn", reflect.TypeFor[askTurn]())
	return out
}

func TestHoldsSortEveryField(t *testing.T) {
	t.Parallel()
	sorted := map[string]bool{}
	for _, f := range heldFields {
		sorted[f.field] = true
	}
	for _, f := range busyFields {
		sorted[f] = true
	}
	for of, names := range viewFields {
		for _, name := range strings.Fields(names) {
			if of != "" {
				name = of + "." + name
			}
			if sorted[name] {
				t.Errorf("%s is said to hold something, and not to matter", name)
			}
			sorted[name] = true
		}
	}
	fields := modelFields()
	for _, f := range fields {
		if !sorted[f] {
			t.Errorf("Model's %s is not sorted: if closing asagao loses what the user wrote or chose in it, add it to holds (holds.go) and heldFields; if something is being written, to busyNow; else to viewFields", f)
		}
		delete(sorted, f)
	}
	for f := range sorted {
		t.Errorf("%s is sorted, but Model has it no more", f)
	}
}

// Every row of holds, and every layer that is lost, is put on by a field, and says what moving and ending lose.
func TestHoldsRows(t *testing.T) {
	t.Parallel()
	rows, used := map[string]hold{}, map[string]bool{}
	for _, r := range holds {
		if _, twice := rows[r.what]; twice {
			t.Errorf("two rows are %q", r.what)
		}
		rows[r.what] = r
	}
	for i := range layers { // (the layers that say it themselves: layers.go)
		if l := &layers[i]; l.loses == loseByMoving || l.loses == loseByBoth {
			rows[l.what] = hold{what: l.what, on: l.open}
		}
	}
	h, _ := arriveHarness(t, viewsStore(t))
	clean := *h.m
	for _, f := range heldFields {
		m := clean
		m.overlay = f.over
		r, ok := rows[f.what]
		if !ok {
			t.Errorf("%s: no row %q", f.field, f.what)
			continue
		}
		used[f.what] = true
		if m.composing() || m.unsaved() {
			t.Errorf("%s: something is held before", f.field)
		}
		f.set(&m)
		if !r.on(&m) {
			t.Errorf("%s: %q does not see it", f.field, f.what)
		}
		if move, end := strings.Contains(f.want, "m"), strings.Contains(f.want, "e"); m.composing() != move || m.unsaved() != end {
			t.Errorf("%s (%s): composing %v unsaved %v", f.field, f.what, m.composing(), m.unsaved())
		}
	}
	for what := range rows {
		if !used[what] {
			t.Errorf("no field puts %q on", what)
		}
	}
}

// What was held is not for ever: a place to open is forgotten by itself.
func TestHoldsArrivedForgotten(t *testing.T) {
	t.Parallel()
	h, c := arriveHarness(t, viewsStore(t))
	h.m.arrive.held = &arrival{at: c.now()}
	c.add(arriveKeep + time.Second)
	if h.m.unsaved() {
		t.Error("a place forgotten is still held")
	}
}

// --- the code itself ---

// tuiFiles are the package's files, but the tests.
func tuiFiles(t *testing.T) (*token.FileSet, []*ast.File) {
	t.Helper()
	names, err := fs.Glob(os.DirFS("."), "*.go")
	if err != nil {
		t.Fatal(err)
	}
	set := token.NewFileSet()
	var files []*ast.File
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(set, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return set, files
}

// walkFuncs calls see with every node of every function, what it is in (outermost first).
func walkFuncs(files []*ast.File, see func(fn string, in []ast.Node, n ast.Node)) {
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			var in []ast.Node
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if n == nil {
					in = in[:len(in)-1]
					return true
				}
				see(fd.Name.Name, in, n)
				in = append(in, n)
				return true
			})
		}
	}
}

// calls is the name of the function or method n calls ("" when it is no call).
func calls(n ast.Node) string {
	c, ok := n.(*ast.CallExpr)
	if !ok {
		return ""
	}
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// What says where the text the user wrote was left goes through sayLeft, or marks the
// message or the error that brings it to Update: else asagao would end over it.
func TestLeftFilesAreSaidByLeft(t *testing.T) {
	t.Parallel()
	texts := []string{"tEditKept", "tProjectEditKept", "tDeskNotSavedKept", "tDeskSectionNotKept", "tUnsentKept",
		"tPropBodyKept", "tEditEditorLeft", "tApvKeptTable", "tEditUnreadable", "tDocUnreadable"}
	// These put it in a variable, or in the open window, first.
	otherwise := map[string]string{
		"applyWriteEditor/tEditKept":    "the notice of the window, open again (leftSaid is set too)",
		"createFromDoc/tEditKept":       "in the leftError of what could not be created",
		"onApvEditorDone/tApvKeptTable": "said by sayLeft right after",
		"errWords/tDeskNotSavedKept":    "only the words of a DeskNotSavedError, which sayErr looks for (leaves)",
	}
	set, files := tuiFiles(t)
	seen, unused := map[string]bool{}, maps.Clone(otherwise)
	walkFuncs(files, func(fn string, in []ast.Node, n ast.Node) {
		id, ok := n.(*ast.Ident)
		if !ok || !slices.Contains(texts, id.Name) {
			return
		}
		seen[id.Name] = true
		if otherwise[fn+"/"+id.Name] != "" {
			delete(unused, fn+"/"+id.Name)
			return
		}
		for _, p := range in {
			if name := calls(p); name == "sayLeft" || name == "sayErr" {
				return
			}
			lit, ok := p.(*ast.CompositeLit)
			if !ok {
				continue
			}
			if name, ok := lit.Type.(*ast.Ident); ok && name.Name == "leftError" {
				return
			}
			for _, e := range lit.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "left" {
						return
					}
				}
			}
		}
		t.Errorf("%s: %s says %s without sayLeft", set.Position(id.Pos()), fn, id.Name)
	})
	for _, name := range texts {
		if !seen[name] {
			t.Errorf("%s is said nowhere: remove it from the list", name)
		}
	}
	for name := range unused {
		t.Errorf("%s is no more: remove it from the list", name)
	}
}
