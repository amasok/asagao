package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Changing the fields of GitHub's items (Issue #106, design 3 章「TUI」): enter on a field of
// an item's detail, H / L on the board and m in the list while the items are grouped by a
// field, $ (フィールドを編集) on an item or on the marked items of one Project. The change is
// queued (app.GitHubFields: the cache shows it at once) and sent to GitHub in the
// background; the status line says what became of it. A project the viewer may not change
// is refused by the use case (読み取りだけです).

// githubClear is the value of the item of a field's chooser that clears it.
const githubClear = "\x00clear"

// githubBulkMax is the most items changed at once (the use case's limit, design 6 章).
const githubBulkMax = app.MaxGitHubFieldChanges

type (
	// githubFieldsQueuedMsg: changes of GitHub's fields were queued (said: what, as said;
	// queued: how many entries wait to be sent), or refused (err: nothing queued).
	githubFieldsQueuedMsg struct {
		said   string
		queued int
		err    error
	}
	// githubPushedMsg: GitHub's queued changes were sent (rep: what became of them).
	githubPushedMsg struct {
		said string
		rep  app.PushReport
	}
	// githubFieldsMsg: the fields of the items $ changes (fields of the first: every item is
	// of its project), or why not.
	githubFieldsMsg struct {
		items   []readmodel.TaskSummary
		bulk    bool
		skipped int
		fields  []readmodel.GitHubFieldValue
		can     bool
		err     error
	}
)

// githubCanUpdate reports whether item d's fields can be changed (its project's
// can_update, as last read).
func githubCanUpdate(d *readmodel.TaskDetail) bool {
	return d != nil && d.GitHub != nil && d.GitHub.GitHubItemDetails != nil && d.GitHub.CanUpdate != nil && *d.GitHub.CanUpdate
}

// githubWritable reports whether the GitHub Project chosen in the sidebar can be changed
// (its can_update, as last read).
func (m *Model) githubWritable() bool {
	return m.onGitHubScope() && m.currentScope().gh.CanUpdate
}

// githubMarkable reports whether GitHub's items in the list can be marked (isMarkable).
func (m *Model) githubMarkable() bool {
	return len(m.scopes) > 0 && m.inGitHubProject() && m.githubWritable()
}

// githubPendingFields are the fields of item id with a change not sent to GitHub yet.
func (m *Model) githubPendingFields(id string) map[string]bool {
	out := map[string]bool{}
	for _, op := range m.outboxView.ops {
		if op.Kind != outbox.KindGitHubSetField || op.TaskGID != id {
			continue
		}
		if op.State != outbox.StatePending && op.State != outbox.StateSending {
			continue
		}
		if f, _ := op.Payload["field"].(string); f != "" {
			out[f] = true
		}
	}
	return out
}

// splitGitHub are GitHub's items of tasks, and how many others (Asana's) there are.
func splitGitHub(tasks []readmodel.TaskSummary) ([]readmodel.TaskSummary, int) {
	var gh []readmodel.TaskSummary
	for _, t := range tasks {
		if t.GitHub != nil || app.OnGitHub(t.GID) {
			gh = append(gh, t)
		}
	}
	return gh, len(tasks) - len(gh)
}

// githubBulkRefusal is why the marked items cannot be changed together ("" they can).
func githubBulkRefusal(items []readmodel.TaskSummary) string {
	if len(items) > githubBulkMax {
		return fmt.Sprintf("GitHub の Item は %d 件までです", githubBulkMax)
	}
	for _, t := range items {
		if t.GitHub == nil || t.GitHub.Project.ID != items[0].GitHub.Project.ID {
			return "印の付いた Item が 1 つの Project にそろっていません"
		}
	}
	return ""
}

// --- $ ---

// githubEditFields is $ on GitHub's items: the field to change, then its value. Asana's
// tasks marked with them are left out (said).
func (m *Model) githubEditFields(tasks []readmodel.TaskSummary, bulk bool) tea.Cmd {
	items, skipped := splitGitHub(tasks)
	if len(items) == 0 {
		return nil
	}
	if bulk {
		if why := githubBulkRefusal(items); why != "" {
			m.status = why
			return nil
		}
	}
	st, ctx, first := m.deps.App, m.ctx, items[0].GID
	return func() tea.Msg {
		t, err := st.Query().GitHubItem(ctx, first)
		if err != nil {
			return githubFieldsMsg{err: err}
		}
		d := &readmodel.TaskDetail{TaskSummary: t}
		return githubFieldsMsg{items: items, bulk: bulk, skipped: skipped, fields: t.GitHub.Fields, can: githubCanUpdate(d)}
	}
}

// showGitHubFields opens the chooser of the field $ changes.
func (m *Model) showGitHubFields(msg githubFieldsMsg) {
	if !msg.can {
		m.status = app.ErrGitHubReadOnly.Error()
		return
	}
	var fields []readmodel.GitHubFieldValue
	for _, f := range msg.fields {
		if f.ID != "" {
			fields = append(fields, f)
		}
	}
	if len(fields) == 0 {
		m.status = "この Project には変えられるフィールドがありません"
		return
	}
	first := msg.items[0]
	title := "フィールドを編集（" + truncateRunes(oneLine(first.Name), 30) + "）"
	if msg.bulk {
		title = fmt.Sprintf("フィールドを編集 (印 %d 件)", len(msg.items))
	}
	p := &picker{kind: pickGitHubFields, title: title, ghFields: fields, ghSkipped: msg.skipped}
	if msg.bulk {
		p.bulk = msg.items
		p.note = markGitHub + " " + oneLine(first.GitHub.Project.Spec) + " の Item " + fmt.Sprintf("%d 件", len(msg.items))
		if msg.skipped > 0 {
			p.note += fmt.Sprintf("（Asana の %d 件は飛ばします）", msg.skipped)
		}
	} else {
		p.task = first
	}
	for _, f := range fields {
		hint := ""
		if !msg.bulk {
			if hint = githubFieldValue(f); hint == "" {
				hint = "—"
			}
		}
		p.items = append(p.items, pickerItem{label: oneLine(f.Name), value: f.ID, hint: hint})
	}
	m.picker = p
}

// --- a field's value ---

// editGitHubField starts changing field f of items (one, or the marked ones: bulk; skipped
// is how many of Asana's were left out): a chooser for a single select or an iteration, a
// prompt for the others (empty clears).
func (m *Model) editGitHubField(items []readmodel.TaskSummary, f readmodel.GitHubFieldValue, bulk bool, skipped int) tea.Cmd {
	if len(items) == 0 {
		return nil
	}
	switch f.Type {
	case ghmodel.FieldSingleSelect, ghmodel.FieldIteration:
		m.picker = m.githubValuePicker(items, f, bulk, skipped)
		return nil
	}
	m.openPrompt(promptGitHubField)
	m.prompt.ghItems, m.prompt.ghField, m.prompt.ghBulk, m.prompt.ghSkipped = items, f, bulk, skipped
	m.prompt.input.Prompt = oneLine(f.Name) + ": "
	switch f.Type {
	case ghmodel.FieldDate:
		m.prompt.input.Placeholder = "2026-12-01 / 明日 / +3d（空欄で消す）"
	case ghmodel.FieldNumber:
		m.prompt.input.Placeholder = "数値（空欄で消す）"
	default:
		m.prompt.input.Placeholder = "テキスト 1 行（空欄で消す）"
	}
	if !bulk {
		m.prompt.input.SetValue(oneLine(f.Value))
		m.prompt.input.CursorEnd()
	}
	return m.prompt.input.Focus()
}

// submitGitHubField is enter in the prompt of editGitHubField.
func (m *Model) submitGitHubField(input string) tea.Cmd {
	items, f, bulk, skipped := m.prompt.ghItems, m.prompt.ghField, m.prompt.ghBulk, m.prompt.ghSkipped
	m.prompt.ghItems = nil
	return m.changeGitHubField(items, f, input, input, bulk, skipped)
}

// githubValuePicker is the chooser of single select or iteration field f (design 3 章): its
// options in the project's order, or its iterations (the current and the next first, then
// the others, the completed last), then 値を消す.
func (m *Model) githubValuePicker(items []readmodel.TaskSummary, f readmodel.GitHubFieldValue, bulk bool, skipped int) *picker {
	title := oneLine(f.Name) + " を選ぶ"
	if bulk {
		title = fmt.Sprintf("%d 件の%s", len(items), oneLine(f.Name))
	} else if g := items[0].GitHub; g != nil && g.Project.Spec != "" {
		title += " (" + oneLine(g.Project.Spec) + " " + oneLine(g.Project.Title) + ")"
	}
	p := &picker{kind: pickGitHubField, title: title, ghField: f, ghSkipped: skipped}
	if bulk {
		p.bulk = items
	} else {
		p.task = items[0]
	}
	current := ""
	if !bulk {
		current = f.OptionID
		if current == "" && f.Value != "" { // read without the option's id: by its name
			current = "\x00name:" + f.Value
		}
	}
	add := func(label, value, name, hint string) {
		it := pickerItem{label: label, value: value, hint: hint}
		if !bulk && (value == current || "\x00name:"+name == current) {
			it.hint = "いま"
			p.cursor = len(p.items)
		}
		p.items = append(p.items, it)
	}
	switch f.Type {
	case ghmodel.FieldSingleSelect:
		for _, o := range f.Options {
			add("● "+oneLine(o.Name), o.ID, o.Name, "")
		}
	case ghmodel.FieldIteration:
		for _, it := range githubIterationOrder(f.Iterations, m.deps.Now()) {
			hint := ""
			if it.Completed {
				hint = "終わった"
			}
			add(oneLine(it.Title)+githubDays(it.Start, it.End), it.ID, it.Title, hint)
		}
	}
	if len(p.items) > 0 {
		p.items = append(p.items, pickerItem{label: "─────────", header: true})
	}
	clear := pickerItem{label: "  値を消す", value: githubClear}
	if !bulk && f.Value == "" {
		clear.hint = "いま"
		p.cursor = len(p.items)
	}
	p.items = append(p.items, clear)
	p.note = "enter 決める · esc やめる"
	return p
}

// githubIterationOrder are its iterations as the chooser lists them: the current and the
// ones to come (by start) first, then those past but not completed, then the completed.
func githubIterationOrder(its []readmodel.GitHubIterationChoice, now time.Time) []readmodel.GitHubIterationChoice {
	today := now.Format(time.DateOnly)
	rank := func(it readmodel.GitHubIterationChoice) int {
		switch {
		case it.Completed:
			return 2
		case it.End != "" && it.End < today:
			return 1
		}
		return 0
	}
	out := slices.Clone(its)
	slices.SortStableFunc(out, func(a, b readmodel.GitHubIterationChoice) int { return rank(a) - rank(b) })
	return out
}

// githubDays is " (12/01〜12/14)" of an iteration from start to end ("" without a start).
func githubDays(start, end string) string {
	day := func(s string) string {
		if t, err := time.Parse(time.DateOnly, s); err == nil {
			return t.Format("01/02")
		}
		return oneLine(s)
	}
	if start == "" {
		return ""
	}
	s := " (" + day(start)
	if end != "" {
		s += "〜" + day(end)
	}
	return s + ")"
}

// handleGitHubPicker handles enter in the choosers of this file.
func (m *Model) handleGitHubPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	items := p.bulk
	if items == nil {
		items = []readmodel.TaskSummary{p.task}
	}
	switch p.kind {
	case pickGitHubFields:
		i := slices.IndexFunc(p.ghFields, func(f readmodel.GitHubFieldValue) bool { return f.ID == item.value })
		if i < 0 {
			return nil, true
		}
		return m.editGitHubField(items, p.ghFields[i], p.bulk != nil, p.ghSkipped), true
	case pickGitHubField:
		value, said := item.value, strings.TrimSpace(strings.TrimPrefix(item.label, "● "))
		if value == githubClear {
			value, said = "", ""
		}
		return m.changeGitHubField(items, p.ghField, value, said, p.bulk != nil, p.ghSkipped), true
	}
	return nil, false
}

// --- the change ---

// moveGitHubCard is H / L (or m) moving item t to group g of the field the items are
// grouped by: its value becomes g's (未設定 clears it).
func (m *Model) moveGitHubCard(t readmodel.TaskSummary, g taskGroup) tea.Cmd {
	gr := m.list.grouping
	if gr.Kind != app.GroupByGitHubField || !m.githubWritable() {
		m.status = githubReadOnly
		return nil
	}
	m.list.selectAfter = t.GID // the cursor follows the card to its new column
	f := readmodel.GitHubFieldValue{ID: gr.Field.GID, Name: gr.Field.Name}
	return m.changeGitHubField([]readmodel.TaskSummary{t}, f, g.Value, g.Name, false, 0)
}

// changeGitHubField sets field f of items to value ("" clears; said is it in words): at
// once for one item, after the y/n confirmation for the marked ones (one Project, up to
// githubBulkMax; Asana's tasks among them are left out, said with skipped before).
func (m *Model) changeGitHubField(items []readmodel.TaskSummary, f readmodel.GitHubFieldValue, value, said string, bulk bool, skipped int) tea.Cmd {
	items, asana := splitGitHub(items)
	skipped += asana
	if len(items) == 0 {
		return nil
	}
	clear := strings.TrimSpace(value) == ""
	changes := func(items []readmodel.TaskSummary) []app.GitHubFieldChange {
		out := make([]app.GitHubFieldChange, 0, len(items))
		for _, t := range items {
			out = append(out, app.GitHubFieldChange{Item: t.GID, Field: f.ID, Value: value, Clear: clear})
		}
		return out
	}
	if !bulk {
		return m.setGitHubFields(changes(items))
	}
	if why := githubBulkRefusal(items); why != "" {
		m.status = why
		return nil
	}
	what := "を消します"
	if !clear {
		what = "を " + oneLine(said) + " にします"
	}
	question := func(n int) string {
		// TODO(#184 段 9): a pair with the count (bulkPlan's question says it whole)
		q := fmt.Sprintf("%d 件の %s %s。GitHub に %d 件の変更を送ります (約 %d 秒)", n, oneLine(f.Name), what, n, (n+9)/10)
		if skipped > 0 {
			q += fmt.Sprintf("（Asana の %d 件は飛ばします）", skipped)
		}
		return q
	}
	m.bulkAsk = &bulkPlan{question: question, tasks: items,
		whole: func(m *Model, tasks []readmodel.TaskSummary) tea.Cmd { return m.setGitHubFields(changes(tasks)) }}
	return nil
}

// setGitHubFields queues changes (all or none) by the TUI.
func (m *Model) setGitHubFields(changes []app.GitHubFieldChange) tea.Cmd {
	now := m.deps.Now()
	uc := m.deps.App.GitHubFields(func() time.Time { return now }, desk.ByTUI)
	ctx := m.ctx
	return func() tea.Msg {
		q, err := uc.Set(ctx, changes)
		if err != nil {
			return githubFieldsQueuedMsg{err: err}
		}
		n := 0
		for _, e := range q {
			if e.ID != 0 && !e.Cancelled {
				n++
			}
		}
		return githubFieldsQueuedMsg{said: githubFieldsSaid(q), queued: n}
	}
}

// githubFieldsSaid is what was asked, in words: "Status を Done にしました" (for several
// items: "12 件の Status を…"), "… を消しました", "… はもう Done です".
func githubFieldsSaid(q []readmodel.GitHubFieldQueued) string {
	if len(q) == 0 {
		return ""
	}
	field, value := oneLine(q[0].Field), oneLine(q[0].Value)
	prefix := ""
	if len(q) > 1 {
		prefix = fmt.Sprintf("%d 件の ", len(q))
	}
	unchanged := 0
	for _, e := range q {
		if e.Unchanged {
			unchanged++
		}
	}
	switch {
	case unchanged == len(q) && value == "":
		return prefix + field + " はもう空です"
	case unchanged == len(q):
		return prefix + field + " はもう " + value + " です"
	case value == "":
		return prefix + field + " を消しました"
	}
	return prefix + field + " を " + value + " にしました"
}

// githubPushTries is how many times in a row the TUI sends again what one send left (changes
// queued while it ran, or another asagao sending), before leaving them to the next sync.
const githubPushTries = 3

// githubPushAgainAfter is how long the TUI waits before sending again what a send left.
var githubPushAgainAfter = 2 * time.Second

// githubPushAgainMsg: the wait before sending again is over.
type githubPushAgainMsg struct{ said string }

// pushGitHub sends GitHub's queued changes now, in the background (nil when the TUI never
// connects: the next sync sends them). One send runs at a time: a change queued while one
// runs is sent when it ends (githubPushed).
func (m *Model) pushGitHub(said string) tea.Cmd {
	m.githubPush.tries = 0
	return m.startGitHubPush(said)
}

// startGitHubPush is pushGitHub without counting the tries afresh.
func (m *Model) startGitHubPush(said string) tea.Cmd {
	remote := m.deps.Remote
	if remote == nil || remote.NeverConnects() {
		return nil
	}
	if m.githubPush.running {
		m.githubPush.again = said
		return nil
	}
	m.githubPush.running = true
	push, ctx := m.deps.App.PushNow(remote.Help), m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		rep := push.Run(ctx, func(ctx context.Context) (app.Pusher, error) {
			return remote.Pusher(ctx, gid.PlaceGitHub)
		}, app.PushTarget{})
		return githubPushedMsg{said: said, rep: rep}
	}
}

// githubHeldLine is why GitHub's changes are not being sent, for the outbox's heading
// ("" when they are).
func (m *Model) githubHeldLine() string {
	return readmodel.GitHubHeldMessage(m.lang, m.githubHeld.held, m.githubHeld.until, m.deps.App.GitHubViaGH())
}

// githubHeldShown is githubHeldLine while the outbox has GitHub's changes ("" otherwise).
func (m *Model) githubHeldShown() string {
	if !slices.ContainsFunc(m.outboxView.ops, func(op outbox.Op) bool { return op.Place == outbox.PlaceGitHub }) {
		return ""
	}
	return oneLine(m.githubHeldLine())
}

// noteGitHubPush keeps what a GitHub push said about why it held the changes back (nothing
// when it did not run, or another asagao was sending: that one knows).
func (m *Model) noteGitHubPush(res *readmodel.PushResult) {
	if res != nil && !res.Busy {
		m.githubHeld.held, m.githubHeld.until = res.Held, res.HeldUntil
	}
}

// updateGitHubWrite handles the messages of this file.
func (m *Model) updateGitHubWrite(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case githubFieldsMsg:
		if msg.err != nil {
			m.status = "エラー: " + msg.err.Error()
		} else {
			m.showGitHubFields(msg)
		}
		return nil, true
	case githubFieldsQueuedMsg:
		if msg.err != nil {
			m.status = "エラー: " + oneLine(msg.err.Error())
			return nil, true
		}
		if msg.queued == 0 {
			m.status = msg.said
			return m.reloadShown(), true
		}
		note := "GitHub に送ります"
		if m.deps.Remote == nil || m.deps.Remote.NeverConnects() {
			note = "次の同期で GitHub に送ります"
		}
		m.status = msg.said + " (" + note + ")"
		return tea.Batch(m.reloadShown(), m.pushGitHub(msg.said)), true
	case githubPushedMsg:
		return m.githubPushed(msg), true
	case githubPushAgainMsg:
		return m.startGitHubPush(msg.said), true
	}
	return nil, false
}

// githubPushed takes a send's report. What it left is sent again: a change queued while it
// ran at once, the changes another asagao was sending or that came after this send read the
// outbox after a wait (githubPushTries at most; never while GitHub's sends are held). The
// status line says the last change's outcome.
func (m *Model) githubPushed(msg githubPushedMsg) tea.Cmd {
	m.githubPush.running = false
	rep := msg.rep
	m.noteGitHubPush(rep.Result)
	if again := m.githubPush.again; again != "" {
		m.githubPush.again = ""
		m.status = again + " (GitHub に送ります)"
		return tea.Batch(m.reloadShown(), m.startGitHubPush(again))
	}
	left := rep.Outcome == app.PushBusy ||
		rep.Err == nil && rep.Result != nil && rep.Result.Held == "" && rep.Result.Remaining > 0
	if left && m.githubPush.tries < githubPushTries {
		m.githubPush.tries++
		m.status = msg.said + " (GitHub に送ります)"
		said := msg.said
		return tea.Batch(m.reloadShown(), tea.Tick(githubPushAgainAfter, func(time.Time) tea.Msg {
			return githubPushAgainMsg{said: said}
		}))
	}
	m.status = msg.said + " (" + app.GitHubPushNote(m.lang, rep, m.deps.App.GitHubViaGH()) + ")"
	return m.reloadShown()
}
