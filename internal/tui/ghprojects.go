package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// GitHub's Projects (v2) in the TUI (Issue #105, design 6 章): the Projects of the settings
// are listed last in the sidebar under「◇ GitHub」, their items in a list or a board grouped
// by Status (or another single-select or iteration field), and an item's detail. asagao
// only reads them: every key that would change something says so and changes nothing.

const (
	// githubReadOnly is said for a key that would change a thing of GitHub.
	githubReadOnly = "GitHub のものは読み取りだけです (o でブラウザで開けます)"
	// githubListAndBoardOnly is said when a GitHub Project is switched past its board.
	githubListAndBoardOnly = "GitHub の Project ではリストとボードだけです"
	// githubFiltersRefused is said for the filters an item cannot have.
	githubFiltersRefused = "GitHub の Item には、タグとカスタムフィールドの絞り込みが効きません"
	// githubNoGroupingLabel is the chooser's entry for items not grouped.
	githubNoGroupingLabel = "分けない"
	// githubCommentsShown is how many of an item's newest comments its detail shows.
	githubCommentsShown = 30
	// githubPullBadgesMax is how many pull requests of a list are looked up for their mark.
	githubPullBadgesMax = 200
)

// --- the sidebar ---

// githubScopes are GitHub's Projects of the settings, while GitHub is in use, and GitHub's
// state for their heading. They are read apart from Asana's: a failure leaves them out
// rather than the sidebar.
func githubScopes(ctx context.Context, st *app.UseCases) ([]readmodel.ProjectView, readmodel.GitHubView, error) {
	q := st.Query()
	ps, err := q.GitHubProjects(ctx)
	if err != nil || len(ps) == 0 {
		return nil, readmodel.GitHubView{}, nil
	}
	v, err := q.GitHubView(ctx)
	if err != nil || !v.InUse {
		return nil, readmodel.GitHubView{}, nil
	}
	return ps, v, nil
}

// githubScope is GitHub Project p as a scope of the sidebar.
func githubScope(p readmodel.ProjectView) scope {
	info := p.GitHub
	if info == nil {
		info = &readmodel.GitHubProjectInfo{}
	}
	return scope{kind: scopeProject, name: oneLine(p.Name), project: p.GID, sections: p.Sections, group: "GitHub",
		fetched: true, open: p.OpenTasks, gh: info}
}

// githubSpec is the "owner/number" of a GitHub Project's scope ("" for another).
func githubSpec(s scope) string {
	if s.gh == nil {
		return ""
	}
	return s.gh.Spec
}

// githubScopeChanged reports whether a GitHub Project shown was fetched again (its list is
// read again).
func githubScopeChanged(before, after scope) bool {
	if before.gh == nil || after.gh == nil {
		return false
	}
	b, a := before.gh, after.gh
	return b.FetchedAt != a.FetchedAt || b.CompleteAt != a.CompleteAt || b.Missing != a.Missing || b.Hidden != a.Hidden ||
		b.Items != a.Items || b.OpenItems != a.OpenItems || b.Closed != a.Closed
}

// githubFreshness is when GitHub's Projects were last fetched ("3 分前"), or why they may
// not be fresh (ok false).
func (m *Model) githubFreshness() (string, bool) {
	var latest time.Time
	for _, s := range m.scopes {
		if s.gh == nil {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, s.gh.FetchedAt); err == nil && t.After(latest) {
			latest = t
		}
	}
	text, ok := format.GitHubFreshness(m.lang, m.ghView, latest, m.deps.Now())
	if ok {
		text = strings.TrimPrefix(text, "GitHub · ")
	}
	return text, ok
}

// githubHeading is the heading of GitHub's Projects in the sidebar: 「◇ GitHub」 and, at
// the right, when they were fetched.
func (m *Model) githubHeading(w int) string {
	title := markGitHub + " GitHub"
	right, ok := m.githubFreshness()
	room := w - ansi.StringWidth(title) - 1
	if room < 4 || right == "" {
		return m.st.githubHead.Render(ansi.Truncate(title, max(1, w), "…"))
	}
	right = ansi.Truncate(right, room, "…")
	style := m.st.dim
	if !ok {
		style = m.st.errorText
	}
	gap := max(1, w-ansi.StringWidth(title)-ansi.StringWidth(right))
	return m.st.githubHead.Render(title) + strings.Repeat(" ", gap) + style.Render(right)
}

// githubMissingShort is why a Project is not fetched, in a few words (the sidebar).
func githubMissingShort(missing string) string {
	switch missing {
	case ghmodel.MissingNotFound:
		return "見つかりません"
	case ghmodel.MissingSSO:
		return "SSO の許可が要ります"
	case ghmodel.MissingScope:
		return "権限がありません"
	}
	return "まだ取っていません"
}

// githubMissingGuide is what to do about a Project not fetched (its list).
func githubMissingGuide(missing string) string {
	switch missing {
	case ghmodel.MissingNotFound:
		return "owner/番号が合っているか、トークンでこの Project を見られるかを確かめてください (docs/github.md の「Projects」)"
	case ghmodel.MissingSSO:
		return "組織の SSO で、トークンにこの組織を許可してください (docs/github.md の「Projects」)"
	case ghmodel.MissingScope:
		return "トークンに Projects を読む権限 (read:project) がありません (docs/github.md の「Projects」)"
	}
	return "次の同期で取ります (r で今すぐ同期)"
}

// githubUnfetched reports whether the Project of s could not be read (no items to list).
func githubUnfetched(s scope) bool { return s.gh != nil && (s.project == "" || s.gh.Missing != "") }

// githubScopeLine is a GitHub Project's line in the sidebar: 「◇ owner/number title」 and, at
// the right, its open items, or why it is not fetched. A closed Project's name is faint.
func (m *Model) githubScopeLine(s scope, w int, selected bool) string {
	const indent = "  "
	mark := markGitHub + " "
	name := oneLine(s.gh.Spec)
	if s.name != "" && s.name != s.gh.Spec {
		name += " " + s.name
	}
	right := ""
	switch {
	case githubUnfetched(s):
		right = githubMissingShort(s.gh.Missing)
	case s.open > 0:
		right = fmt.Sprint(s.open)
	}
	gap := 0
	if right != "" {
		gap = 1
	}
	nameW := max(1, w-ansi.StringWidth(indent+mark)-ansi.StringWidth(right)-gap)
	name = padRight(ansi.Truncate(name, nameW, "…"), nameW)
	if selected {
		plain := indent + mark + name
		if right != "" {
			plain += " " + right
		}
		return m.highlight(plain, w, true, m.focus == paneSidebar)
	}
	if s.gh.Closed {
		name = m.st.dim.Render(name)
	}
	line := indent + m.st.githubText.Render(markGitHub) + " " + name
	switch {
	case right == "":
	case githubUnfetched(s):
		line += " " + m.st.errorText.Render(right)
	default:
		line += " " + right
	}
	return line
}

// githubPaneTitle is the list's title in a GitHub Project: 「◇ owner/number title · Status
// で分ける」("" elsewhere).
func (m *Model) githubPaneTitle() string {
	if len(m.scopes) == 0 || m.search.query != "" || m.list.saved != nil {
		return ""
	}
	s := m.currentScope()
	if s.gh == nil {
		return ""
	}
	t := markGitHub + " " + oneLine(s.gh.Spec)
	if s.name != "" && s.name != s.gh.Spec {
		t += " " + s.name
	}
	if githubUnfetched(s) {
		return t
	}
	if g := m.list.grouping; g.Kind == app.GroupByGitHubField {
		return t + " · " + oneLine(g.Field.Name) + " で分ける"
	}
	return t + " · " + githubNoGroupingLabel
}

// --- the list ---

// githubUnappliedNames are the filters an item cannot have, in words.
var githubUnappliedNames = map[string]string{
	"tag": "タグ", "field": "カスタムフィールド", "section": "セクション", "assignee": "担当", "parent": "親タスク",
}

// githubRows are the rows of GitHub Project sc: its items grouped by g (none for the zero
// grouping), then how many items cannot be seen. A Project not fetched says why instead.
func githubRows(ctx context.Context, l i18n.Lang, st *app.UseCases, sc scope, g grouping, f readmodel.TaskFilter) ([]row, error) {
	if githubUnfetched(sc) {
		return []row{
			{header: markGitHub + " " + oneLine(sc.gh.Spec) + ": " + githubMissingShort(sc.gh.Missing), note: true},
			{header: githubMissingGuide(sc.gh.Missing), note: true},
		}, nil
	}
	f.ProjectGID = sc.project
	res, err := st.Query().ListTasksNoted(ctx, app.TaskList{Filter: f, Where: app.WhereGitHub})
	if err != nil {
		return nil, err
	}
	tasks := res.Tasks
	var rows []row
	if len(res.Unapplied) > 0 {
		var names []string
		for _, u := range res.Unapplied {
			if n, ok := githubUnappliedNames[u]; ok {
				names = append(names, n)
			} else {
				names = append(names, u)
			}
		}
		rows = append(rows, row{header: "GitHub の Item には" + strings.Join(names, "・") + "の絞り込みが効かないので出していません", note: true})
	}
	if g.Kind == app.GroupByGitHubField {
		groups, bucket := app.GroupTasks(l, g, sc.project, nil, tasks)
		names := make([]string, len(groups))
		keys := make([]string, len(groups))
		color := map[string]string{}
		for i, gr := range groups {
			names[i], keys[i] = oneLine(gr.Name), gr.Key
			color[gr.Key] = gr.Color
		}
		grouped := groupKeyedKeep(tasks, names, keys, bucket, func(b int) bool { return groups[b].KeepList })
		for i := range grouped {
			if grouped[i].isHeader() {
				grouped[i].color = color[grouped[i].key]
			}
		}
		rows = append(rows, grouped...)
	} else {
		for i := range tasks {
			rows = append(rows, row{task: &tasks[i]})
		}
	}
	if n := sc.gh.Hidden; n > 0 {
		rows = append(rows, row{header: fmt.Sprintf("見る権利の無い Item %d 件 (GitHub で見てください)", n), note: true})
	}
	return rows, nil
}

// githubRef is an item's kind and number before its title: 「PR repo#12 」「repo#12 」
// 「下書き 」.
func githubRef(g *readmodel.GitHubItem) string {
	_, repo, _ := strings.Cut(g.Repo, "/")
	ref := oneLine(fmt.Sprintf("%s#%d", repo, g.Number))
	switch g.Type {
	case ghmodel.ItemDraft:
		return "下書き "
	case ghmodel.ItemPull:
		return "PR " + ref + " "
	}
	return ref + " "
}

// githubRowName is an item's name in a list row (its kind, number and title) and what
// follows it: its assignees (two, then +n), labels (two), iteration, and 外 for an outsider's.
func githubRowName(t *readmodel.TaskSummary) (name, extra string) {
	g := t.GitHub
	name = githubRef(g) + oneLine(t.Name)
	var parts []string
	if len(g.Assignees) > 0 {
		var who []string
		for i, a := range g.Assignees {
			if i == 2 {
				who = append(who, fmt.Sprintf("+%d", len(g.Assignees)-2))
				break
			}
			who = append(who, "@"+oneLine(a))
		}
		parts = append(parts, strings.Join(who, " "))
	}
	var tail []string
	for i, l := range g.Labels {
		if i == 2 {
			break
		}
		tail = append(tail, oneLine(l))
	}
	for _, f := range g.Fields {
		if f.Type == ghmodel.FieldIteration && f.Value != "" {
			tail = append(tail, oneLine(f.Value))
			break
		}
	}
	if len(tail) > 0 {
		parts = append(parts, strings.Join(tail, " · "))
	}
	if g.External {
		parts = append(parts, "外")
	}
	if len(parts) > 0 {
		extra = "  " + strings.Join(parts, "  ")
	}
	return name, extra
}

// githubCardName is an item's card on the board: its kind, number, title and first assignee.
func githubCardName(t *readmodel.TaskSummary) string {
	name := githubRef(t.GitHub) + oneLine(t.Name)
	if as := t.GitHub.Assignees; len(as) > 0 {
		name += " @" + oneLine(as[0])
	}
	return name
}

// githubPullBadges puts into out the marks of the items of rows that are pull requests
// GitHub's cache has (design 6 章「リスト」: #104's mark).
func githubPullBadges(ctx context.Context, st *app.UseCases, rows []row, now time.Time, out map[string]pullreq.Badge) {
	if out == nil {
		return
	}
	n := 0
	for _, r := range rows {
		t := r.task
		if t == nil || t.GitHub == nil || t.GitHub.Type != ghmodel.ItemPull {
			continue
		}
		if n++; n > githubPullBadgesMax {
			return
		}
		if b, ok := githubPullBadge(ctx, st, t.GitHub.Repo, t.GitHub.Number, now); ok {
			out[t.GID] = b
		}
	}
}

// githubPullBadge is the mark of pull request repo#number when GitHub's cache has it.
func githubPullBadge(ctx context.Context, st *app.UseCases, repo string, number int, now time.Time) (pullreq.Badge, bool) {
	if repo == "" || number <= 0 {
		return pullreq.Badge{}, false
	}
	d, err := st.Query().PullByID(ctx, readmodel.PullSpec{Repo: repo, Number: number})
	if err != nil {
		return pullreq.Badge{}, false
	}
	return pullreq.BadgeOf(i18n.Ja, []pullreq.Pull{app.PullOf(d.PullSummary)}, now)
}

// --- keys ---

// githubProjectActions are the project's actions refused in a GitHub Project.
var githubProjectActions = map[string]bool{
	"rename_section": true, "new_section": true, "section_up": true, "section_down": true, "delete_section": true,
	"task_from_template": true, "duplicate_project": true, "overview": true, "statuses": true, "write_status": true,
	"project_fields": true, "members": true, "archive": true,
}

// githubViewActions are the view's actions refused in a GitHub Project: the filters its
// items cannot have, and the marks unless its items' fields can be changed together
// (githubMarkActions, ghwrite.go).
var githubViewActions = map[string]bool{
	"tag_filter": true, "field_filter": true,
	"mark": true, "mark_down": true, "mark_up": true, "mark_group": true, "mark_all": true,
}

var githubMarkActions = map[string]bool{"mark": true, "mark_down": true, "mark_up": true, "mark_group": true, "mark_all": true}

// inGitHubProject reports whether a GitHub Project's items are listed (not a search).
func (m *Model) inGitHubProject() bool {
	return len(m.scopes) > 0 && m.currentScope().gh != nil && m.search.query == "" && m.list.saved == nil
}

// onGitHubScope reports whether a GitHub Project is chosen in the sidebar (also while a
// search is listed over it: the project's actions still act on it).
func (m *Model) onGitHubScope() bool { return len(m.scopes) > 0 && m.currentScope().gh != nil }

// githubHides reports whether a is hidden because what it acts on is of GitHub: every
// task's action but opening it in the browser (on an item, or anywhere in a GitHub
// Project's list), adding a task and the project's actions above while a GitHub Project is
// chosen (searching or not), and the view's actions above in its list.
func (m *Model) githubHides(a action, hasMarked bool) bool {
	if len(m.scopes) == 0 { // not started (ActionIDs)
		return false
	}
	in, on := m.inGitHubProject(), m.onGitHubScope()
	switch a.group {
	case groupTask:
		switch a.id {
		case "browser", "manage_tags": // (Asana's tags, not the item's)
			return false
		case "edit_fields": // an item's fields (ghwrite.go), unless its Project is only read
			if !on || m.githubWritable() {
				return false
			}
		case "move": // the value of the field the items are grouped by (ghwrite.go)
			if in && m.list.grouping.Kind == app.GroupByGitHubField && m.githubWritable() {
				return false
			}
		case "add_task": // (to the project chosen)
			if on {
				return true
			}
		}
		if a.bulk && hasMarked && !in { // the marked are never GitHub's (markable)
			return false
		}
		if t := m.actionTask(); t != nil && (t.GitHub != nil || app.OnGitHub(t.GID)) {
			return true
		}
		return in
	case groupProject:
		return on && githubProjectActions[a.id]
	case groupView:
		if githubMarkActions[a.id] && m.githubMarkable() {
			return false
		}
		return in && githubViewActions[a.id]
	}
	return false
}

// githubHiddenKey is what is said when key (a shortcut, or a key of the menu) is that of
// an action hidden on GitHub's things ("" when it is not).
func (m *Model) githubHiddenKey(key string, menu bool) string {
	if len(m.scopes) == 0 {
		return ""
	}
	if t := m.actionTask(); !m.onGitHubScope() && (t == nil || t.GitHub == nil) {
		return ""
	}
	ctx := m.keyContext()
	hasMarked := len(m.markedTasks()) > 0
	for _, a := range m.withBindings(m.actions()) {
		if a.ctx&ctx == 0 || !m.githubHides(a, hasMarked) {
			continue
		}
		keys := a.shortcut
		if menu {
			keys = []string{a.key}
		}
		if slices.Contains(keys, key) {
			if a.id == "tag_filter" || a.id == "field_filter" {
				return githubFiltersRefused
			}
			return githubReadOnly
		}
	}
	return ""
}

// githubFooterHints are the footer's keys while an item of GitHub is shown or a GitHub
// Project's items are listed: those of the fields' changes, opening in the browser, moving
// (ok false elsewhere).
func (m *Model) githubFooterHints() ([][2]string, bool) {
	if len(m.scopes) == 0 {
		return nil, false
	}
	l := m.lang
	open := [2]string{m.actionKey("browser"), tFootBrowser.In(l)}
	grouped := m.list.grouping.Kind == app.GroupByGitHubField && m.githubWritable() // H/L and m change the field
	switch m.keyContext() {
	case ctxDetail:
		if d := m.detail.task; d != nil && d.GitHub != nil {
			if githubCanUpdate(d) {
				return [][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootChangeField.In(l)}, open, {"backspace", tFootBack.In(l)}, {"esc", tFootClose.In(l)}}, true
			}
			return [][2]string{{"j/k", tFootScroll.In(l)}, open, {"backspace", tFootBack.In(l)}, {"esc", tFootClose.In(l)}}, true
		}
	case ctxBoard:
		if m.inGitHubProject() {
			hints := [][2]string{{"h/l", tFootColumn.In(l)}, {"j/k", tFootCard.In(l)}}
			if grouped {
				hints = append(hints, [2]string{"H/L", tFootMoveColumn.In(l)})
			}
			return append(hints, [2]string{"enter", tFootOpen.In(l)}, open, [2]string{"v", tFootView.In(l)}), true
		}
	case ctxList:
		if m.inGitHubProject() {
			if n := len(m.markedTasks()); n > 0 {
				hints := [][2]string{{tFootMarked.N(l, n, n), ""}}
				if grouped {
					hints = append(hints, [2]string{m.actionKey("move"), m.moveHint()})
				}
				return append(hints, [2]string{m.actionKey("edit_fields"), tFootEdit.In(l)}, [2]string{"esc", tFootUnmarkAll.In(l)}), true
			}
			hints := [][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootOpen.In(l)}}
			if grouped {
				hints = append(hints, [2]string{m.actionKey("move"), m.moveHint()})
			}
			return append(hints, open, [2]string{"|", tFootGroupBy.In(l)}, [2]string{"v", tFootView.In(l)}, [2]string{"/", tFootSearch.In(l)}), true
		}
	}
	return nil, false
}

// --- the detail ---

// githubDetail is what an item's detail shows beside the item: for a pull request, its
// review state when GitHub's cache has it; the marks of the pull requests linked.
type githubDetail struct {
	pull   *readmodel.PullDetail
	badges map[string]pullreq.Badge // by "repo#number"
}

// githubItemFetchedMsg: the details of item id were fetched from GitHub (err: they were not).
type githubItemFetchedMsg struct {
	id  string
	err error
}

// loadGitHubItem reads item id from GitHub's cache for the detail (as loadDetail).
func (m *Model) loadGitHubItem(id string, seq int) tea.Cmd {
	st, now := m.deps.App, m.deps.Now()
	return func() tea.Msg {
		q := st.Query()
		t, err := q.GitHubItem(m.ctx, id)
		if err != nil {
			return detailLoadedMsg{seq: seq, gid: id, err: err}
		}
		gh := &githubDetail{badges: map[string]pullreq.Badge{}}
		g := t.GitHub
		if g.Type == ghmodel.ItemPull && g.Repo != "" {
			if d, err := q.PullByID(m.ctx, readmodel.PullSpec{Repo: g.Repo, Number: g.Number}); err == nil {
				gh.pull = &d
			}
		}
		if g.GitHubItemDetails != nil {
			for _, l := range g.LinkedPulls {
				if b, ok := githubPullBadge(m.ctx, st, l.Repo, l.Number, now); ok {
					gh.badges[fmt.Sprintf("%s#%d", l.Repo, l.Number)] = b
				}
			}
		}
		return detailLoadedMsg{seq: seq, gid: id, d: &readmodel.TaskDetail{TaskSummary: t}, gh: gh}
	}
}

// refreshGitHubItem fetches the details of item d from GitHub when they are older than
// app.GitHubItemDetailsAge (design 6 章), not asked for again sooner than that.
func (m *Model) refreshGitHubItem(d *readmodel.TaskDetail) tea.Cmd {
	if d == nil || d.GitHub == nil || m.deps.Remote == nil || m.deps.Remote.NeverConnects() {
		return nil
	}
	id, now := d.GID, m.deps.Now()
	fetched := ""
	if d.GitHub.GitHubItemDetails != nil {
		fetched = d.GitHub.DetailsFetchedAt
	}
	if m.detail.ghFetching != "" || !app.GitHubItemDetailsStale(fetched, now) { // one at a time
		return nil
	}
	if at, ok := m.detail.ghAsked[id]; ok && now.Sub(at) < app.GitHubItemDetailsAge && !now.Before(at) {
		return nil
	}
	if m.detail.ghAsked == nil {
		m.detail.ghAsked = map[string]time.Time{}
	}
	m.detail.ghAsked[id] = now
	m.detail.ghFetching = id
	remote := m.deps.Remote
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		return githubItemFetchedMsg{id: id, err: remote.Details(ctx, id)}
	}
}

// updateGitHub handles the messages of this file.
func (m *Model) updateGitHub(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case githubItemFetchedMsg:
		if m.detail.ghFetching == msg.id {
			m.detail.ghFetching = ""
		}
		if m.detail.ghFailed == nil {
			m.detail.ghFailed = map[string]bool{}
		}
		m.detail.ghFailed[msg.id] = msg.err != nil
		if msg.id != m.detailGID() {
			return nil, true
		}
		if msg.err != nil {
			m.refreshDetailView() // its heading says GitHub was not reached
		}
		return m.loadDetail(msg.id), true
	}
	return nil, false
}

// githubDetailFreshness is the right of the body's heading: when the details were fetched,
// or why they may be old (ok false).
func (m *Model) githubDetailFreshness(d *readmodel.TaskDetail) (string, bool) {
	now := m.deps.Now()
	var at time.Time
	if det := d.GitHub.GitHubItemDetails; det != nil {
		at, _ = time.Parse(time.RFC3339Nano, det.DetailsFetchedAt)
	}
	switch {
	case m.detail.ghFetching == d.GID:
		return "GitHub から取っています…", true
	case m.detail.ghFailed[d.GID] && at.IsZero():
		return "GitHub につながりません", false
	case m.detail.ghFailed[d.GID]:
		return "GitHub につながりません · " + pullreq.Ago(i18n.Ja, at, now) + "の情報", false
	case at.IsZero():
		return "まだ取っていません", false
	}
	return "GitHub · " + pullreq.Ago(i18n.Ja, at, now), true
}

// githubKind is an item's kind in words.
func githubKind(g *readmodel.GitHubItem) string {
	switch g.Type {
	case ghmodel.ItemPull:
		return "PR"
	case ghmodel.ItemDraft:
		return "下書き"
	}
	return "Issue"
}

// githubFieldValue is a field's value as the detail shows it (an iteration with its days).
func githubFieldValue(f readmodel.GitHubFieldValue) string {
	v := oneLine(f.Value)
	if f.Type == ghmodel.FieldIteration && f.Start != "" {
		day := func(s string) string {
			if t, err := time.Parse(time.DateOnly, s); err == nil {
				return t.Format("01/02")
			}
			return oneLine(s)
		}
		v += " (" + day(f.Start)
		if f.End != "" {
			v += "〜" + day(f.End)
		}
		v += ")"
	}
	return v
}

// multiline is a text from GitHub of several lines, safe for the screen (its control
// characters dropped, its line breaks kept) and wrapped to w columns.
func multiline(s string, w int) string {
	s = strings.ReplaceAll(termsafe.String(s), "\r\n", "\n")
	s = strings.NewReplacer("\r", "\n", "\t", "    ").Replace(s)
	return lipgloss.NewStyle().Width(max(1, w)).Render(strings.TrimRight(s, "\n"))
}

// renderGitHubItem is the detail of item d (design 6 章「Item の詳細」): its fields can be
// chosen and changed when its project can be (Issue #106, ghwrite.go), nothing else.
func (m *Model) renderGitHubItem(d *readmodel.TaskDetail, w int) string {
	m.detail.items = m.detail.items[:0]
	g := d.GitHub
	now := m.deps.Now()
	active, canUpdate := m.inDetail(), githubCanUpdate(d)
	var b strings.Builder
	line := func(s string) { b.WriteString(ansi.Truncate(s, w, "…") + "\n") }
	if len(m.detail.stack) > 1 {
		line(m.st.dim.Render("← backspace で戻る"))
	}
	switch {
	case canUpdate:
		line(m.st.githubHead.Render(markGitHub+" GitHub の Item") + m.st.dim.Render(" — フィールドを変えられます (ほかは o で GitHub を開く)"))
	case g.GitHubItemDetails != nil && g.CanUpdate != nil:
		line(m.st.githubHead.Render(markGitHub+" GitHub の Item") + m.st.dim.Render(" — 読み取りだけです (この Project を変える権利がありません。o で GitHub を開く)"))
	default:
		line(m.st.githubHead.Render(markGitHub+" GitHub の Item") + m.st.dim.Render(" — 読み取りだけです (変えるときは o で GitHub を開く)"))
	}
	title := oneLine(d.Name)
	if d.Completed {
		title = markDone + " " + title
	}
	b.WriteString(lipgloss.NewStyle().Width(w).Bold(true).Render(title) + "\n")

	var head []string
	if g.Type == ghmodel.ItemDraft {
		head = append(head, githubKind(g))
	} else {
		head = append(head, githubKind(g)+" "+oneLine(fmt.Sprintf("%s#%d", g.Repo, g.Number)))
		if s := pullreq.StateLabel(i18n.Ja, g.State); s != "" {
			head = append(head, s)
		}
	}
	if g.Author != "" {
		who := "作った人 @" + oneLine(g.Author)
		if g.External {
			who = m.outsider() + who
		}
		head = append(head, who)
	}
	line(strings.Join(head, " · "))
	line(m.st.dim.Render(oneLine(d.PermalinkURL)))
	b.WriteString("\n")

	const labelW = 12
	indent := "" // room for the cursor (▸) of the fields that can be changed
	if canUpdate {
		indent = " "
	}
	field := func(label, value string) {
		if value == "" {
			return
		}
		label = padRight(ansi.Truncate(oneLine(label), labelW, "…"), labelW)
		line(indent + m.st.label.Render(label) + " " + value)
	}
	project := oneLine(g.Project.Spec)
	if g.Project.Title != "" {
		project += " " + oneLine(g.Project.Title)
	}
	field("Project", project)
	var who []string
	for _, a := range g.Assignees {
		who = append(who, "@"+oneLine(a))
	}
	field("担当", strings.Join(who, " · "))
	var labels []string
	for _, l := range g.Labels {
		labels = append(labels, oneLine(l))
	}
	field("ラベル", strings.Join(labels, " · "))
	// The project's fields: one without a value too while it can be changed (—), the cursor
	// on them; ↑ a change not sent to GitHub yet.
	pending := m.githubPendingFields(d.GID)
	for i, f := range g.Fields {
		value := githubFieldValue(f)
		if value == "" {
			if !canUpdate {
				continue
			}
			value = m.st.dim.Render("—")
		}
		if pending[f.ID] {
			value += " " + markPending
		}
		label := padRight(ansi.Truncate(oneLine(f.Name), labelW, "…"), labelW)
		text := m.st.label.Render(label) + " " + value
		if !canUpdate || f.ID == "" {
			line(indent + text)
			continue
		}
		m.detail.items = append(m.detail.items, detailItem{kind: itemGitHubField, sub: i, line: strings.Count(b.String(), "\n")})
		if active && len(m.detail.items)-1 == m.detail.cursor {
			b.WriteString(m.highlight(ansi.Truncate("▸"+text, w, "…"), w, true, true) + "\n")
		} else {
			line(indent + text)
		}
	}

	det := g.GitHubItemDetails
	if det == nil {
		det = &readmodel.GitHubItemDetails{}
	}
	switch {
	case g.Type == ghmodel.ItemPull && m.detail.gh != nil && m.detail.gh.pull != nil:
		b.WriteString("\n" + m.st.sectionHeader.Render("プルリクエスト") + "\n")
		h, sub := m.pullLines(*m.detail.gh.pull, w, now)
		line(h)
		for _, l := range sub {
			line(l)
		}
		line(m.st.dim.Render("  レビューは `asagao pr show` か、タスクの詳細で"))
	case len(det.LinkedPulls) > 0:
		b.WriteString("\n" + m.st.sectionHeader.Render("つながっている PR") + "\n")
		for _, l := range det.LinkedPulls {
			right := pullreq.StateLabel(i18n.Ja, l.State)
			if m.detail.gh != nil {
				if badge, ok := m.detail.gh.badges[fmt.Sprintf("%s#%d", l.Repo, l.Number)]; ok {
					right += " " + m.prBadge(badge)
				}
			}
			left := "  " + oneLine(fmt.Sprintf("%s#%d %s", l.Repo, l.Number, l.Title))
			room := max(10, w-ansi.StringWidth(right)-2)
			line(spread(ansi.Truncate(left, room, "…"), right, w))
		}
	}

	fresh, ok := m.githubDetailFreshness(d)
	right := m.st.dim.Render(fresh)
	if !ok {
		right = m.st.errorText.Render(fresh)
	}
	b.WriteString("\n" + spread(m.st.sectionHeader.Render("本文"), right, w) + "\n")
	switch {
	case det.DetailsFetchedAt == "":
		line(m.st.dim.Render("  (本文とコメントは、開いたときに GitHub から取ります)"))
	case strings.TrimSpace(det.Body) == "":
		line(m.st.dim.Render("  (本文はありません)"))
	default:
		b.WriteString(indentLines(multiline(det.Body, w-2), 2) + "\n")
	}
	if g.Type == ghmodel.ItemDraft || det.DetailsFetchedAt == "" { // a draft has no comments
		return b.String()
	}

	comments := det.Comments
	total := max(det.CommentsTotal, len(comments))
	b.WriteString("\n" + m.st.sectionHeader.Render(fmt.Sprintf("コメント (%d)", total)) + "\n")
	if len(comments) > githubCommentsShown {
		comments = comments[len(comments)-githubCommentsShown:]
	}
	if n := total - len(comments); n > 0 {
		line(m.st.dim.Render(fmt.Sprintf("  ほか %d 件 (GitHub で見てください)", n)))
	}
	for _, c := range comments {
		who := "@" + oneLine(c.Author)
		if c.External {
			who = m.outsider() + who
		}
		at := ""
		if !c.CreatedAt.IsZero() {
			at = commentTime(m.lang, c.CreatedAt.Format(time.RFC3339), now)
		}
		line("  " + who + "  " + m.st.dim.Render(at))
		b.WriteString(indentLines(multiline(c.Body, w-4), 4) + "\n")
	}
	return b.String()
}
