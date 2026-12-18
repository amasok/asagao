package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/termsafe"
)

// Where the TUI starts (asagao --project, --view, --task; Issue #281, design.md 2 章).
// The project is looked for in the sidebar's scopes once they are read; what is not
// found while the first sync runs is looked for again once it ends. A key or a click
// before it is decided drops it: the screen does not jump after the user moved.

// StartAt is where the TUI starts: a project (a gid, a name or a part of it, a GitHub
// Project's owner/number), a named view of it, a task (a gid). The CLI checked their form.
type StartAt struct {
	Project, View, Task string
}

func (s StartAt) empty() bool { return s == StartAt{} }

// The checks of where the TUI starts or is asked to open (Issue #281 design.md 1.3, #297
// design-socket.md 2.4): the value given is never put in the error, only which flag it is.
var (
	tStartEmpty   = i18n.New("--%s が空です", "--%s is empty")
	tStartLong    = i18n.New("--%s が長すぎます (%d バイトまで)", "--%s is too long (%d bytes at most)")
	tStartChars   = i18n.New("--%s に使えない文字があります", "--%s has characters that cannot be used")
	tStartTaskArg = i18n.New("--task には gid か desk:… か gh:PVTI_… か Asana のタスクの URL を書いてください (名前で探すには、開いてから / で検索します)",
		"--task takes a gid, desk:…, gh:PVTI_… or the URL of an Asana task (to find one by its name, search with / once it is open)")
	tStartTaskLocal = i18n.New("--task の local:…・gh:new:… は送ると変わる仮の gid です。送ったあとの gid を書いてください",
		"--task's local:… or gh:new:… is a temporary gid that changes once it is sent: give the gid it has after it was sent")
	tStartViewAlone = i18n.New("--view には --project か --task を付けてください (ビューはプロジェクトごとにあります)",
		"--view needs --project or --task (views belong to a project)")
)

// StartArgMax is the most bytes --project, --view and --task take.
const StartArgMax = 256

// CheckStart checks the form of where to start (or open): what it names is looked for in
// the TUI. A value of only spaces is empty; each is at most StartArgMax bytes, with no
// control characters, line breaks nor tabs; the task is a gid, desk:… or gh:PVTI_… (an
// Asana URL is made a gid by the caller), not a temporary local:… or gh:new:…; a view
// needs a project or a task. The TUI checks what another process sends with it again
// (the socket is written by other processes too). Values are checked as they are, not
// trimmed: the caller trims (TrimStart).
func CheckStart(s StartAt) error {
	for _, f := range []struct{ name, v string }{{"project", s.Project}, {"view", s.View}, {"task", s.Task}} {
		switch {
		case f.v == "":
		case strings.TrimSpace(f.v) == "":
			return i18n.Errorf(tStartEmpty, f.name)
		case len(f.v) > StartArgMax:
			return i18n.Errorf(tStartLong, f.name, StartArgMax)
		case !termsafe.Safe(f.v) || strings.ContainsAny(f.v, "\n\r\t"):
			return i18n.Errorf(tStartChars, f.name)
		}
	}
	task := strings.TrimSpace(s.Task)
	switch {
	case task == "":
	case gid.IsLocal(task) || gid.IsGitHubNew(task):
		return i18n.Errorf(tStartTaskLocal)
	case !gid.IsServer(task) && !app.LocalOnly(task) && !app.IsGitHubItemID(task):
		return i18n.Errorf(tStartTaskArg)
	}
	if strings.TrimSpace(s.View) != "" && strings.TrimSpace(s.Project) == "" && task == "" {
		return i18n.Errorf(tStartViewAlone)
	}
	return nil
}

// TrimStart is s with the spaces around its values taken off (after CheckStart).
func TrimStart(s StartAt) StartAt {
	return StartAt{Project: strings.TrimSpace(s.Project), View: strings.TrimSpace(s.View), Task: strings.TrimSpace(s.Task)}
}

// The texts of the status line once the start is decided (design.md 4 章).
var (
	tStartOpened     = i18n.New("%s を開きました", "Opened %s")
	tStartOpenedView = i18n.New("%s を開き、ビュー「%s」を当てました", "Opened %s with view “%s”")
	tStartViewLeft   = i18n.New("（見つからないものを外しました: %s）", " (left out what is not found: %s)")
	tStartWaiting    = i18n.New("「%s」が見つかりません。同期のあとにもう一度探します", "“%s” is not found: it is looked for again after the sync")
	tStartNoProject  = i18n.New("プロジェクト「%s」が見つかりません。%s で開きました", "Project “%s” is not found: opened %s")
	tStartCacheOnly  = i18n.New("（同期できなかったため、キャッシュにあるものだけを探しました）", " (the sync failed: only the cache was looked in)")
	tStartAmbiguous  = i18n.New("「%s」に当たるプロジェクトが %d つあります: %s。gid で書いてください (asagao project list --all)",
		"%[2]d projects match “%[1]s”: %[3]s. Give its gid (asagao project list --all)")
	tStartMore          = i18n.New("ほか %d 件", "%d more")
	tStartNoView        = i18n.New("%s にビュー「%s」はありません。ビューなしで開きました (%s で一覧)", "%s has no view “%s”: opened without a view (%s lists them)")
	tStartViewGitHub    = i18n.New("%s は GitHub の Project なので、名前付きビューを当てられません。ビューなしで開きました", "%s is a GitHub Project, which has no named views: opened without a view")
	tStartViewFailed    = i18n.New("ビューを読み込めませんでした: %s。ビューなしで開きました", "Could not read the views: %s. Opened without a view")
	tStartViewNoProject = i18n.New("ビュー「%s」を当てるプロジェクトを開けなかったため、ビューなしで開きました", "No project was opened to apply view “%s” in: opened without a view")
	tStartNoTask        = i18n.New("タスク %s がキャッシュにありません。%s で開きました", "Task %s is not in the cache: opened %s")
	tStartJoinNotes     = i18n.New(" ", " ")
	tStartAfterStatus   = i18n.New(" · ", " · ")
)

// The widths a name is cut to in the status line (design.md 4 章).
const (
	startArgWidth  = 24 // a name the user gave (--project, --view)
	startNameWidth = 16 // a name of a scope (Asana's, GitHub's, a local project's)
	startShown     = 2  // the candidates shown when a name matches more than one
)

type startStage int

const (
	startFind startStage = iota // looking for the project and the task
	startView                   // the project is open; its views are being read
	startTask                   // the list is being read, to select the task in it
)

// startRun is the start not decided yet (Model.start; nil once decided or dropped).
type startRun struct {
	want   StartAt
	prefix string // the status line before (the keys in conflict): kept in front
	lead   string // before the start's own words: 外から開きました:  (a place another process asked to open, arrive.go)
	// other is what the status line said meanwhile (a sync's login help, a fetch that
	// failed): kept after; waitText is the start's own while it waits (not kept)
	other, waitText string
	stage           startStage

	scopesOK  bool // the scopes were read (at or after scopesSeq)
	scopesSeq int
	readSeq   int  // the task's read now (an older one is dropped)
	readDone  bool // the task was read (or there is none to read)
	read      app.TaskRead
	readErr   error

	waitSync   bool // not found while the sync runs: decided again when it ends
	final      bool // the next decision is the last one
	syncFailed bool
	busy       int // syncs in a row that found another asagao syncing

	opened     string // the scope opened ("" for none), as the status line names it
	notes      []string
	viewName   string // the view applied
	viewLeft   string // what it has that is not found
	target     string // the task to select
	detailOnly bool   // the task is shown full screen, not selected in the list
	waitFetch  string // the project whose tasks are being fetched before the task is looked for
	listSeq    int    // the list's read that decides the task
}

// startTaskReadMsg is the task of --task as read from the cache.
type startTaskReadMsg struct {
	seq  int
	read app.TaskRead
	err  error
}

// newStart is the start of deps (nil for none).
func newStart(s StartAt, status string) *startRun {
	if s.empty() {
		return nil
	}
	return &startRun{want: s, prefix: status, readDone: s.Task == ""}
}

// newStartArrived starts moving to want, which another process asked to open (arrive.go,
// design.md 2.3), in place of a start not decided yet (the one asked later is opened):
// the task of --task is read, and once the sidebar was first read the start is tried at
// once (before that, startOnScopes tries it). Its words begin with lead.
func (m *Model) newStartArrived(want StartAt, lead string) tea.Cmd {
	if t := m.start; t != nil && t.target != "" && m.list.selectAfter == t.target {
		m.list.selectAfter = ""
	}
	m.start = &startRun{want: want, lead: lead, readDone: want.Task == ""}
	var cmds []tea.Cmd
	if want.Task != "" {
		cmds = append(cmds, m.startReadTask())
	}
	if m.arrive.scopesRead {
		m.start.scopesOK, m.start.scopesSeq = true, m.scopesSeq
		cmds = append(cmds, m.startTry())
	}
	return tea.Batch(cmds...)
}

// startInit reads the task of --task (Init).
func (m *Model) startInit() tea.Cmd {
	if m.start == nil || m.start.want.Task == "" {
		return nil
	}
	return m.startReadTask()
}

func (m *Model) startReadTask() tea.Cmd {
	s := m.start
	m.arrive.readSeq++ // (counted across the starts: one that replaced another takes no read of the other's)
	s.readSeq = m.arrive.readSeq
	s.readDone = false
	seq, task, st := s.readSeq, s.want.Task, m.deps.App
	if gid.IsGitHub(task) { // an item of a GitHub Project is not read as a task (ReadTask)
		s.read, s.readErr, s.readDone = app.TaskRead{MovedTo: task}, nil, true
		return nil
	}
	return func() tea.Msg {
		r, err := st.Query().ReadTask(m.ctx, task)
		return startTaskReadMsg{seq: seq, read: r, err: err}
	}
}

func (m *Model) onStartTaskRead(msg startTaskReadMsg) tea.Cmd {
	s := m.start
	if s == nil || msg.seq != s.readSeq || s.stage != startFind {
		return nil
	}
	s.read, s.readErr, s.readDone = msg.read, msg.err, true
	return m.startTry()
}

// startStop drops the start (a key or a click came first).
func (m *Model) startStop(msg tea.Msg) {
	if m.start == nil {
		return
	}
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
		if t := m.start.target; t != "" && m.list.selectAfter == t {
			m.list.selectAfter = ""
		}
		m.start = nil
	}
}

// startOnScopes decides the start once the scopes are read (onScopesLoaded): the first
// read, or the one after the sync it waited for.
func (m *Model) startOnScopes(seq int) tea.Cmd {
	s := m.start
	if s == nil || s.stage != startFind || s.waitSync || seq < s.scopesSeq {
		return nil
	}
	s.scopesOK = true
	return m.startTry()
}

// taskPlace is where a task read is opened (design.md 2.3; desk.go's 手元の動き too):
// the task to show, the project to select it in ("" for none) and whether it is shown
// full screen instead (a subtask, a task in no project). target "" when it is not known.
func taskPlace(r app.TaskRead) (target, project string, detailOnly bool) {
	switch {
	case r.Task != nil && r.Task.ParentGID == "" && len(r.Task.Memberships) > 0:
		return r.Task.GID, r.Task.Memberships[0].ProjectGID, false
	case r.Task != nil:
		return r.Task.GID, "", true
	case gid.IsGitHub(r.MovedTo): // an item of a GitHub Project: selected where it is listed
		return r.MovedTo, "", false
	case r.MovedTo != "": // sent to Asana, not cached yet
		return r.MovedTo, "", true
	}
	return "", "", false
}

// startTry decides the start when the scopes and the task are read.
func (m *Model) startTry() tea.Cmd {
	s := m.start
	if s == nil || !s.scopesOK || !s.readDone {
		return nil
	}
	waiting := m.syncState.running && !s.final
	idx := -1
	var notes []string
	if p := s.want.Project; p != "" {
		i, cands := findStartScope(m.scopes, p)
		switch {
		case i >= 0:
			idx = i
		case len(cands) > 1:
			notes = append(notes, tStartAmbiguous.F(m.lang, startArg(p), len(cands), m.startCandidates(cands)))
		case waiting:
			return m.startWait(p)
		default:
			notes = append(notes, "") // (named once where it was opened is known)
		}
	}
	var project string
	if t := s.want.Task; t != "" {
		if s.readErr != nil || (s.read.Task == nil && s.read.MovedTo == "") {
			if waiting {
				return m.startWait(t)
			}
		} else {
			s.target, project, s.detailOnly = taskPlace(s.read)
		}
	}
	if idx < 0 && project != "" {
		if idx = m.scopeOf(project); idx < 0 {
			s.detailOnly = true // its project is not in the sidebar (archived)
		}
	}
	var cmds []tea.Cmd
	if idx >= 0 {
		cmds = append(cmds, m.startOpenScope(idx))
	}
	where := m.currentScope()
	s.opened = startName(where)
	// the notes that need where it was opened
	for i, n := range notes {
		if n == "" {
			n = tStartNoProject.F(m.lang, startArg(s.want.Project), s.opened)
			if s.syncFailed {
				n += tStartCacheOnly.In(m.lang)
			}
			notes[i] = n
		}
	}
	if s.want.Task != "" && s.target == "" {
		notes = append(notes, tStartNoTask.F(m.lang, startGID(s.want.Task), s.opened))
	}
	s.notes = notes
	if idx < 0 && s.want.View != "" { // no project opened to apply it in
		s.notes = append(s.notes, tStartViewNoProject.F(m.lang, startArg(s.want.View)))
	}
	if idx >= 0 && s.want.View != "" {
		switch {
		case where.gh != nil:
			s.notes = append(s.notes, tStartViewGitHub.F(m.lang, s.opened))
		case m.viewsProject() == "":
			s.notes = append(s.notes, tStartNoView.F(m.lang, s.opened, startArg(s.want.View), m.actionKey("views")))
		default:
			s.stage = startView
			cmds = append(cmds, m.loadViews(viewsThenName, 0), m.loadTasks())
			m.status = m.startStatus("")
			return tea.Batch(cmds...)
		}
	}
	return tea.Batch(append(cmds, m.startTaskStage())...)
}

// startWait waits for the sync running, saying so.
func (m *Model) startWait(what string) tea.Cmd {
	m.start.waitSync = true
	m.status = m.startStatus(tStartWaiting.F(m.lang, startArg(what)))
	m.start.waitText = m.status
	return nil
}

// startKeepStatus keeps what the status line says now when it is not the start's own
// (the sync's or the fetch's, set just before), to put it after the start's.
func (m *Model) startKeepStatus() {
	s := m.start
	if st := m.status; st != "" && st != s.prefix && st != s.waitText {
		s.other = st
	}
}

// scopeOf is the place of project's scope in the sidebar (-1: not there).
func (m *Model) scopeOf(project string) int {
	for i, s := range m.scopes {
		if s.kind == scopeProject && s.project == project {
			return i
		}
	}
	return -1
}

// startOpenScope moves to the scope i (as moveScope does), fetching an Asana project's
// tasks at once when they are not cached. The list is read by the caller.
func (m *Model) startOpenScope(i int) tea.Cmd {
	m.scopeCursor = i
	m.focus = paneList
	m.list.saved = nil
	m.list.cursor, m.list.offset = 0, 0
	m.board.col, m.board.row, m.board.colOffset = 0, 0, 0
	cmds := []tea.Cmd{m.markDeskSeen()}
	if sc := m.scopes[i]; !sc.fetched && sc.project != "" && m.opening != sc.project {
		if m.start.target != "" {
			m.start.waitFetch = sc.project
		}
		cmds = append(cmds, m.openProject(sc.project, false))
	}
	return tea.Batch(cmds...)
}

// startOnViews applies the view of --view once the open project's views are read.
func (m *Model) startOnViews(msg viewsLoadedMsg) tea.Cmd {
	s := m.start
	if s == nil || s.stage != startView {
		return nil
	}
	var cmd tea.Cmd
	switch {
	case msg.project != m.viewsProject():
	case msg.err != nil:
		s.notes = append(s.notes, tStartViewFailed.F(m.lang, termsafe.String(i18n.Message(m.lang, msg.err))))
	default:
		found := false
		for _, v := range m.vw.views {
			if v.saved.Name == s.want.View {
				cmd, found = m.applyView(v), true
				s.viewName = v.saved.Name
				if v.missing.count() > 0 {
					s.viewLeft = missingSummary(m.lang, v.missing)
				}
				break
			}
		}
		if !found {
			s.notes = append(s.notes, tStartNoView.F(m.lang, s.opened, startArg(s.want.View), m.actionKey("views")))
		}
	}
	return tea.Batch(cmd, m.startTaskStage())
}

// startTaskStage reads the list again to select the task in it (or decides the start when
// there is none).
func (m *Model) startTaskStage() tea.Cmd {
	s := m.start
	if s.target == "" {
		m.startDone()
		return m.loadTasks()
	}
	s.stage = startTask
	if !s.detailOnly {
		m.list.selectAfter = s.target
	}
	cmd := m.loadTasks()
	s.listSeq = m.list.seq
	return cmd
}

// startOnTasks selects the task once the list is read (onTasksLoaded, after its rows are
// placed): in the list, its detail focused; full screen when it is not listed.
func (m *Model) startOnTasks(seq int) tea.Cmd {
	s := m.start
	if s == nil || s.stage != startTask || s.waitFetch != "" || seq < s.listSeq {
		return nil
	}
	var cmd tea.Cmd
	switch {
	case !s.detailOnly && !m.calendarActive() && !m.timelineActive() && m.selectedTask() != nil && m.selectedTask().GID == s.target:
		m.focus = paneDetail
		m.fixDetailFocus()
	default:
		cmd = m.openTaskDetail(s.target)
	}
	m.startDone()
	return cmd
}

// startFetched looks for the task once the project's tasks were fetched (or could not be).
func (m *Model) startFetched() tea.Cmd {
	s := m.start
	s.waitFetch = ""
	if s.stage != startTask {
		return nil
	}
	if !s.detailOnly {
		m.list.selectAfter = s.target
	}
	cmd := m.loadTasks()
	s.listSeq = m.list.seq
	return cmd
}

// startOnOpened follows the fetch of the project opened (projectOpenedMsg): one only
// recorded for the sync running (or busy) waits for the sync's end.
func (m *Model) startOnOpened(msg projectOpenedMsg) tea.Cmd {
	s := m.start
	if s == nil || s.waitFetch != msg.gid {
		return nil
	}
	m.startKeepStatus()
	if msg.err == nil && msg.res.State == "" && (m.syncState.running || m.syncState.again) {
		return nil
	}
	if m.start.stage != startTask { // (the view is being read: the task stage reads the list)
		s.waitFetch = ""
		return nil
	}
	return m.startFetched()
}

// startOnSync follows the end of a sync the start waits for (onSyncDone): after a success
// the scopes read then decide, after a failure the cache does now; another asagao
// syncing is waited for 3 times.
func (m *Model) startOnSync(err error, busy bool) tea.Cmd {
	s := m.start
	if s == nil || (!s.waitSync && s.waitFetch == "") {
		return nil
	}
	m.startKeepStatus()
	if busy {
		if s.busy++; s.busy < 3 {
			return nil
		}
	} else if err != nil {
		s.syncFailed = true
	}
	if s.waitFetch != "" {
		if !busy && err == nil && m.syncState.running { // the project is fetched by the sync run again
			return nil
		}
		return m.startFetched()
	}
	s.waitSync, s.final = false, true
	if busy || err != nil {
		return m.startTry()
	}
	s.scopesOK, s.scopesSeq = false, m.scopesSeq // (onSyncDone read them again)
	if s.want.Task != "" && (s.readErr != nil || s.read.Task == nil && s.read.MovedTo == "") {
		return m.startReadTask()
	}
	return nil
}

// startDone says where it started, once, and forgets the start.
func (m *Model) startDone() {
	s := m.start
	m.start = nil
	var parts []string
	if s.viewName != "" {
		t := tStartOpenedView.F(m.lang, s.opened, startArg(s.viewName))
		if s.viewLeft != "" {
			t += tStartViewLeft.F(m.lang, s.viewLeft)
		}
		parts = append(parts, t)
	}
	parts = append(parts, s.notes...)
	if len(parts) == 0 {
		parts = []string{tStartOpened.F(m.lang, s.opened)}
	}
	text := strings.Join(parts, tStartJoinNotes.In(m.lang))
	if s.other != "" { // (the sync's or the fetch's, said just before)
		text += tStartAfterStatus.In(m.lang) + s.other
	}
	m.status = s.join(text, m.lang)
}

// startStatus is text after what the status line said first (the keys in conflict).
func (m *Model) startStatus(text string) string {
	if m.start == nil {
		return text
	}
	return m.start.join(text, m.lang)
}

func (s *startRun) join(text string, l i18n.Lang) string {
	if text != "" {
		text = s.lead + text
	}
	switch {
	case s.prefix == "":
		return text
	case text == "":
		return s.prefix
	}
	return s.prefix + tStartAfterStatus.In(l) + text
}

// startCandidates names the scopes of cands (a name and its gid), the first startShown.
func (m *Model) startCandidates(cands []int) string {
	var parts []string
	for _, i := range cands[:min(len(cands), startShown)] {
		sc := m.scopes[i]
		id := sc.project
		if id == "" {
			id = githubSpec(sc)
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", startName(sc), termsafe.String(id)))
	}
	if k := len(cands) - startShown; k > 0 {
		parts = append(parts, tStartMore.F(m.lang, k))
	}
	return strings.Join(parts, ", ")
}

// startArg is a name the user gave, as the status line shows it.
func startArg(s string) string {
	return ansi.Truncate(termsafe.String(desk.OneLine(s)), startArgWidth, "…")
}

// startGID is a gid the user gave, as the status line shows it: on one line, without
// control characters, whole as long as a gid is (desk: 31, gh: up to 103).
func startGID(s string) string {
	return ansi.Truncate(termsafe.String(desk.OneLine(s)), 104, "…")
}

// startName is a scope's name as the status line shows it ("⌂ " before a local project's).
func startName(sc scope) string {
	name := ansi.Truncate(termsafe.String(desk.OneLine(sc.name)), startNameWidth, "…")
	if sc.local {
		return markLocal + " " + name
	}
	return name
}

// findStartScope finds the project arg names among scopes (design.md 2.1): by its gid, a
// GitHub Project's owner/number, its whole name, its whole name in any case, a part of
// its name in any case. The first that matches one decides; one that matches more gives
// them (cands, i -1). i -1 and no cands: not found.
func findStartScope(scopes []scope, arg string) (i int, cands []int) {
	projects := func(match func(scope) bool) []int {
		var out []int
		for i, s := range scopes {
			if s.kind == scopeProject && match(s) {
				out = append(out, i)
			}
		}
		return out
	}
	if arg == "" {
		return -1, nil
	}
	if c := projects(func(s scope) bool { return s.project != "" && s.project == arg }); len(c) > 0 {
		return c[0], nil
	}
	if spec := settings.NormalizeGitHubProject(arg); spec != "" {
		if c := projects(func(s scope) bool { return s.gh != nil && s.gh.Spec == spec }); len(c) > 0 {
			return c[0], nil
		}
	}
	lower := strings.ToLower(arg)
	for _, match := range []func(scope) bool{
		func(s scope) bool { return s.name == arg },
		func(s scope) bool { return strings.EqualFold(s.name, arg) },
		func(s scope) bool { return strings.Contains(strings.ToLower(s.name), lower) },
	} {
		switch c := projects(match); len(c) {
		case 0:
		case 1:
			return c[0], nil
		default:
			return -1, c
		}
	}
	return -1, nil
}
