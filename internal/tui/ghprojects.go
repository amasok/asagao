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
	"github.com/amasok/asagao/internal/domain/oneline"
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
	return scope{kind: scopeProject, name: oneline.String(p.Name), project: p.GID, sections: p.Sections, group: "GitHub",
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

// githubMissingShort is why a Project is not fetched, in a few words of l (the sidebar).
func githubMissingShort(l i18n.Lang, missing string) string {
	switch missing {
	case ghmodel.MissingNotFound:
		return tGitHubNotFound.In(l)
	case ghmodel.MissingSSO:
		return tGitHubNeedsSSO.In(l)
	case ghmodel.MissingScope:
		return tGitHubNoScope.In(l)
	}
	return tGitHubNotFetched.In(l)
}

// githubMissingGuide is what to do about a Project not fetched (its list), in l.
func githubMissingGuide(l i18n.Lang, missing string) string {
	switch missing {
	case ghmodel.MissingNotFound:
		return tGitHubGuideNotFound.In(l)
	case ghmodel.MissingSSO:
		return tGitHubGuideSSO.In(l)
	case ghmodel.MissingScope:
		return tGitHubGuideScope.In(l)
	}
	return tGitHubGuideLater.In(l)
}

// githubUnfetched reports whether the Project of s could not be read (no items to list).
func githubUnfetched(s scope) bool { return s.gh != nil && (s.project == "" || s.gh.Missing != "") }

// githubScopeLine is a GitHub Project's line in the sidebar: 「◇ owner/number title」 and, at
// the right, its open items, or why it is not fetched. A closed Project's name is faint.
func (m *Model) githubScopeLine(s scope, w int, selected bool) string {
	const indent = "  "
	mark := markGitHub + " "
	name := oneline.String(s.gh.Spec)
	if s.name != "" && s.name != s.gh.Spec {
		name += " " + s.name
	}
	right := ""
	switch {
	case githubUnfetched(s):
		right = githubMissingShort(m.lang, s.gh.Missing)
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
	t := markGitHub + " " + oneline.String(s.gh.Spec)
	if s.name != "" && s.name != s.gh.Spec {
		t += " " + s.name
	}
	if githubUnfetched(s) {
		return t
	}
	if g := m.list.grouping.First(); g.Kind == app.GroupByGitHubField {
		return t + " · " + tGitHubGroupedBy.F(m.lang, oneline.String(g.Field.Name))
	}
	return t + " · " + tGitHubNoGrouping.In(m.lang)
}

// --- the list ---

// githubUnappliedNames are the filters an item cannot have, in words.
var githubUnappliedNames = map[string]i18n.Text{
	"tag": tGitHubFilterTag, "field": tGitHubFilterField, "section": tGitHubFilterSection,
	"assignee": tGitHubFilterAssignee, "parent": tGitHubFilterParent,
}

// githubRows are the rows of GitHub Project sc: its items grouped by g (none for the zero
// grouping), then how many items cannot be seen. A Project not fetched says why instead.
func githubRows(ctx context.Context, l i18n.Lang, st *app.UseCases, sc scope, g grouping, f readmodel.TaskFilter) ([]row, error) {
	if githubUnfetched(sc) {
		return []row{
			{header: markGitHub + " " + oneline.String(sc.gh.Spec) + ": " + githubMissingShort(l, sc.gh.Missing), note: true},
			{header: githubMissingGuide(l, sc.gh.Missing), note: true},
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
				names = append(names, n.In(l))
			} else {
				names = append(names, u)
			}
		}
		rows = append(rows, row{header: tGitHubUnapplied.F(l, strings.Join(names, tGitHubListSep.In(l))), note: true})
	}
	if g.Kind == app.GroupByGitHubField {
		groups, bucket := app.GroupTasks(l, g, sc.project, nil, tasks)
		names := make([]string, len(groups))
		keys := make([]string, len(groups))
		color := map[string]string{}
		for i, gr := range groups {
			names[i], keys[i] = oneline.String(gr.Name), gr.Key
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
		rows = append(rows, row{header: tGitHubHidden.N(l, n, n), note: true})
	}
	return rows, nil
}

// githubRef is an item's kind and number before its title: 「PR repo#12 」「repo#12 」
// 「下書き 」 (in l).
func githubRef(l i18n.Lang, g *readmodel.GitHubItem) string {
	_, repo, _ := strings.Cut(g.Repo, "/")
	ref := oneline.String(fmt.Sprintf("%s#%d", repo, g.Number))
	switch g.Type {
	case ghmodel.ItemDraft:
		return tGitHubDraft.In(l) + " "
	case ghmodel.ItemPull:
		return "PR " + ref + " "
	}
	return ref + " "
}

// githubRowName is an item's name in a list row (its kind, number and title) and what
// follows it: its assignees (two, then +n), labels (two), iteration, and 外 for an outsider's
// (in l). In a list with columns (cols, #271 design.md 4.2) the assignees and labels are
// left to them, and the iteration too when its field is one of them. parts are what follows,
// each its own (the one-line row joins them with two spaces, the second line with " · ").
func githubRowName(l i18n.Lang, t *readmodel.TaskSummary, cols *listCols) (name string, parts []string) {
	g := t.GitHub
	name = githubRef(l, g) + oneline.String(t.Name)
	if len(g.Assignees) > 0 && cols == nil {
		var who []string
		for i, a := range g.Assignees {
			if i == 2 {
				who = append(who, fmt.Sprintf("+%d", len(g.Assignees)-2))
				break
			}
			who = append(who, "@"+oneline.String(a))
		}
		parts = append(parts, strings.Join(who, " "))
	}
	var tail []string
	for i, label := range g.Labels {
		if i == 2 || cols != nil {
			break
		}
		tail = append(tail, oneline.String(label))
	}
	for _, f := range g.Fields {
		if f.Type == ghmodel.FieldIteration && f.Value != "" {
			if cols != nil && shows(cols.items, cardItemField+f.FieldID) {
				break
			}
			tail = append(tail, oneline.String(f.Value))
			break
		}
	}
	if len(tail) > 0 {
		parts = append(parts, strings.Join(tail, " · "))
	}
	if g.External {
		parts = append(parts, tGitHubOutsider.In(l))
	}
	return name, parts
}

// githubCardName is an item's card on the board: its kind, number, title and first assignee
// (when the assignee is shown, #271).
func githubCardName(l i18n.Lang, t *readmodel.TaskSummary, assignee bool) string {
	name := githubCardTitle(l, t)
	if as := t.GitHub.Assignees; assignee && len(as) > 0 {
		name += " @" + oneline.String(as[0])
	}
	return name
}

// githubCardTitle is an item's name on a framed card (boardcard.go): its kind, number and
// title; its assignees have a line of their own (githubCardAssignees).
func githubCardTitle(l i18n.Lang, t *readmodel.TaskSummary) string {
	return githubRef(l, t.GitHub) + oneline.String(t.Name)
}

// githubCardAssignees is every assignee of an item as @login separated by spaces.
func githubCardAssignees(t *readmodel.TaskSummary) string {
	var who []string
	for _, a := range t.GitHub.Assignees {
		if a = oneline.String(a); a != "" {
			who = append(who, "@"+a)
		}
	}
	return strings.Join(who, " ")
}

// githubPullBadges puts into out the marks of the items of rows that are pull requests
// GitHub's cache has (design 6 章「リスト」: #104's mark).
func githubPullBadges(ctx context.Context, l i18n.Lang, st *app.UseCases, rows []row, now time.Time, out map[string]pullreq.Badge) {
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
		if b, ok := githubPullBadge(ctx, l, st, t.GitHub.Repo, t.GitHub.Number, now); ok {
			out[t.GID] = b
		}
	}
}

// githubPullBadge is the mark of pull request repo#number when GitHub's cache has it (in l).
func githubPullBadge(ctx context.Context, l i18n.Lang, st *app.UseCases, repo string, number int, now time.Time) (pullreq.Badge, bool) {
	if repo == "" || number <= 0 {
		return pullreq.Badge{}, false
	}
	d, err := st.Query().PullByID(ctx, readmodel.PullSpec{Repo: repo, Number: number})
	if err != nil {
		return pullreq.Badge{}, false
	}
	return pullreq.BadgeOf(l, []pullreq.Pull{app.PullOf(d.PullSummary)}, now)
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
// task's action but opening it in the browser and commenting on it (on an item, or anywhere
// in a GitHub Project's list), adding a task and the project's actions above while a GitHub Project is
// chosen (searching or not), and the view's actions above in its list.
func (m *Model) githubHides(a action, hasMarked bool) bool {
	if len(m.scopes) == 0 { // not started (ActionIDs)
		return false
	}
	in, on := m.inGitHubProject(), m.onGitHubScope()
	switch a.home {
	case groupTask:
		switch a.id {
		case "browser", "manage_tags", "copy_link": // (Asana's tags, not the item's)
			return false
		case "edit_fields": // an item's fields (ghwrite.go), unless its Project is only read
			if !on || m.githubWritable() {
				return false
			}
		case "move": // the value of the field the items are grouped by (ghwrite.go)
			if in && m.list.grouping.First().Kind == app.GroupByGitHubField && m.githubWritable() {
				return false
			}
		case "comment": // on an issue or a pull request (on a draft it says why not: ghcomment.go)
			if t := m.actionTask(); t != nil && t.GitHub != nil {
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
				return tGitHubFiltersRefused.In(m.lang)
			}
			return tGitHubReadOnly.In(m.lang)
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
	grouped := m.list.grouping.First().Kind == app.GroupByGitHubField && m.githubWritable() // H/L and m change the field
	var talk [][2]string                                                                    // (on an issue or a pull request)
	if m.onGitHubCommentable() {
		talk = [][2]string{{m.actionKey("comment"), tFootComment.In(l)}}
	}
	switch m.keyContext() {
	case ctxDetail:
		if d := m.detail.task; d != nil && d.GitHub != nil {
			hints := [][2]string{{"j/k", tFootScroll.In(l)}}
			if githubCanUpdate(d) {
				hints = [][2]string{{"j/k", tFootMove.In(l)}, {"enter", tFootChangeField.In(l)}}
			}
			return append(append(hints, talk...), open, [2]string{"backspace", tFootBack.In(l)}, [2]string{"esc", tFootClose.In(l)}), true
		}
	case ctxBoard:
		if m.inGitHubProject() {
			hints := [][2]string{{"h/l", tFootColumn.In(l)}, {"j/k", tFootCard.In(l)}}
			if grouped {
				hints = append(hints, [2]string{"H/L", tFootMoveColumn.In(l)})
			}
			hints = append(append(hints, [2]string{"enter", tFootOpen.In(l)}), talk...)
			return append(hints, open, [2]string{"v", tFootView.In(l)}), true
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
			hints = append(hints, talk...)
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
	st, now, lang := m.deps.App, m.deps.Now(), m.lang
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
				if b, ok := githubPullBadge(m.ctx, lang, st, l.Repo, l.Number, now); ok {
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
	if !app.GitHubItemDetailsStale(fetched, now) {
		// (what was asked for came: once a comment sent makes them old again, they are asked
		// for at once, Issue #327)
		delete(m.detail.ghAsked, id)
		return nil
	}
	if m.detail.ghFetching != "" { // one at a time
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
	return m.background(func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 15*time.Second)
		defer cancel()
		return githubItemFetchedMsg{id: id, err: remote.Details(ctx, id)}
	})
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
	now, l := m.deps.Now(), m.lang
	var at time.Time
	if det := d.GitHub.GitHubItemDetails; det != nil {
		at, _ = time.Parse(time.RFC3339Nano, det.DetailsFetchedAt)
	}
	switch {
	case m.detail.ghFetching == d.GID:
		return tGitHubFetching.In(l), true
	case m.detail.ghFailed[d.GID] && at.IsZero():
		return tGitHubUnreached.In(l), false
	case m.detail.ghFailed[d.GID]:
		return tGitHubUnreachedAgo.F(l, pullreq.Ago(l, at, now)), false
	case at.IsZero():
		return tGitHubNotFetched.In(l), false
	}
	return "GitHub · " + pullreq.Ago(l, at, now), true
}

// githubKind is an item's kind in words of l.
func githubKind(l i18n.Lang, g *readmodel.GitHubItem) string {
	switch g.Type {
	case ghmodel.ItemPull:
		return "PR"
	case ghmodel.ItemDraft:
		return tGitHubDraft.In(l)
	}
	return "Issue"
}

// githubFieldValue is a field's value as the detail shows it (an iteration with its days,
// in l).
func githubFieldValue(l i18n.Lang, f readmodel.GitHubFieldValue) string {
	v := oneline.String(f.Value)
	if f.Type == ghmodel.FieldIteration && f.Start != "" {
		v += githubDays(l, f.Start, f.End)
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

// renderGitHubItem draws the tab shown of item d (design 6 章「Item の詳細」): its fields can
// be chosen and changed when its project can be (Issue #106, ghwrite.go), nothing else.
func (m *Model) renderGitHubItem(x *detailDraw, d *readmodel.TaskDetail) {
	switch tab := m.shownTab(); {
	case tab == tabTalk:
		m.renderVerbTalk(x, d)
	case tab == tabPulls:
		m.renderGitHubPulls(x, d)
	case m.verbs():
		m.renderVerbGitHubFields(x, d)
	default:
		m.renderGitHubFields(x, d)
	}
}

// githubBody draws the text of item d.
func (m *Model) githubBody(x *detailDraw, d *readmodel.TaskDetail, indent int) {
	det := d.GitHub.GitHubItemDetails
	switch {
	case det == nil || det.DetailsFetchedAt == "":
		for _, s := range hang("  ", strings.TrimSpace(tGitHubBodyLater.In(m.lang)), x.w) {
			x.line(m.st.dim.Render(s))
		}
	case strings.TrimSpace(det.Body) == "":
		x.line(m.st.dim.Render(tGitHubNoBody.In(m.lang)))
	default:
		x.b.WriteString(indentLines(multiline(det.Body, x.w-indent), indent) + "\n")
	}
}

// githubRights says what can be done with item d here.
func (m *Model) githubRights(d *readmodel.TaskDetail) string {
	g, s := d.GitHub, tGitHubItemRead.In(m.lang)
	switch {
	case githubCanUpdate(d):
		s = tGitHubItemCan.In(m.lang)
	case g.GitHubItemDetails != nil && g.CanUpdate != nil:
		s = tGitHubItemNoRight.In(m.lang)
	}
	if githubCommentable(&d.TaskSummary) {
		s += tGitHubCanTalk.F(m.lang, m.actionKey("comment"))
	}
	return s
}

func (m *Model) githubAuthor(g *readmodel.GitHubItem) string {
	if g.Author == "" {
		return ""
	}
	who := tGitHubAuthor.F(m.lang, oneline.String(g.Author))
	if g.External {
		who = m.outsider() + who
	}
	return who
}

// renderGitHubPulls draws the pull request the item is, or those linked to it.
func (m *Model) renderGitHubPulls(x *detailDraw, d *readmodel.TaskDetail) {
	g, l := d.GitHub, m.lang
	switch {
	case g.Type == ghmodel.ItemPull && m.detail.gh != nil && m.detail.gh.pull != nil:
		x.line(m.headStyle().Render(tGitHubPull.In(l)))
		h, sub := m.pullLines(*m.detail.gh.pull, x.w, m.deps.Now())
		x.line(h)
		for _, s := range sub {
			x.line(s)
		}
		x.line(m.st.dim.Render(tGitHubPullReviews.In(l)))
	case g.GitHubItemDetails != nil && len(g.LinkedPulls) > 0:
		x.line(m.headStyle().Render(tGitHubLinkedPulls.In(l)))
		for _, p := range g.LinkedPulls {
			right := pullreq.StateLabel(l, p.State)
			if m.detail.gh != nil {
				if badge, ok := m.detail.gh.badges[fmt.Sprintf("%s#%d", p.Repo, p.Number)]; ok {
					right += " " + m.prBadge(badge)
				}
			}
			left := "  " + oneline.String(fmt.Sprintf("%s#%d %s", p.Repo, p.Number, p.Title))
			room := max(10, x.w-ansi.StringWidth(right)-2)
			x.line(spread(ansi.Truncate(left, room, "…"), right, x.w))
		}
	default:
		x.line(m.st.dim.Render(tPullNone.In(l)))
	}
}

// renderVerbGitHubFields draws 項目 as board 8-4: the project's fields, who does it, its
// labels and its text; the rest is under ほか.
func (m *Model) renderVerbGitHubFields(x *detailDraw, d *readmodel.TaskDetail) {
	g, l := d.GitHub, m.lang
	canUpdate, pending := githubCanUpdate(d), m.githubPendingFields(d.GID)
	type field struct {
		label, value string
		item         int // the field that can be changed (-1: none)
	}
	var fields []field
	for i, f := range g.Fields {
		value := githubFieldValue(l, f)
		if value == "" {
			if !canUpdate {
				continue
			}
			value = m.st.dim.Render(tDetailNone2.In(l))
		}
		if pending[f.ID] {
			value += " " + markPending
		}
		if !canUpdate || f.ID == "" {
			i = -1
		}
		fields = append(fields, field{oneline.String(f.Name), value, i})
	}
	var who, labels []string
	for _, a := range g.Assignees {
		who = append(who, oneline.String(a))
	}
	for _, s := range g.Labels {
		labels = append(labels, m.st.who.Render(oneline.String(s)))
	}
	if len(who) > 0 {
		fields = append(fields, field{tDetailAssignee.In(l), strings.Join(who, " "), -1})
	}
	if len(labels) > 0 {
		fields = append(fields, field{tGitHubLabels.In(l), strings.Join(labels, " "), -1})
	}
	rest := []field{{"Project", strings.TrimSpace(oneline.String(g.Project.Spec) + " " + oneline.String(g.Project.Title)), -1},
		{"URL", oneline.String(d.PermalinkURL), -1}}
	if g.Author != "" {
		by := "@" + oneline.String(g.Author)
		if g.External {
			by = m.outsider() + by
		}
		rest = append(rest, field{tGitHubByWhom.In(l), by, -1})
	}
	labelW := 4
	for _, f := range append(slices.Clone(fields), rest...) {
		labelW = max(labelW, min(fieldLabelMax, ansi.StringWidth(f.label)))
	}
	draw := func(fs []field) {
		for _, f := range fs {
			text := m.st.dim.Render(padRight(ansi.Truncate(f.label, labelW, "…"), labelW)) + "  " + f.value
			if f.item < 0 {
				x.line(text)
				continue
			}
			x.row(x.item(itemGitHubField, f.item), ansi.Truncate(text, x.w, "…"))
		}
	}
	draw(fields)
	x.gap()
	fresh, ok := m.githubDetailFreshness(d)
	right := ""
	if !ok {
		right = m.st.errorText.Render(fresh)
	}
	x.line(spread(m.headStyle().Render(tDetailNotes.In(l)), right, x.w))
	m.githubBody(x, d, 0)
	if !x.active { // (beside the list: what the board shows)
		return
	}
	x.gap()
	x.line(m.headStyle().Render(tDetailRest.In(l)))
	draw(rest)
	if ok {
		x.line(m.st.dim.Render(fresh))
	}
	x.line(m.st.dim.Render(strings.TrimSpace(m.githubRights(d))))
}

// renderGitHubFields draws 項目 in classic.
func (m *Model) renderGitHubFields(x *detailDraw, d *readmodel.TaskDetail) {
	g, w := d.GitHub, x.w
	lang := m.lang
	canUpdate := githubCanUpdate(d)
	b, line := &x.b, x.line
	if len(m.detail.stack) > 1 {
		line(m.st.dim.Render(tGitHubBack.In(lang)))
	}
	line(m.st.githubHead.Render(tGitHubItem.F(lang, markGitHub)) + m.st.dim.Render(m.githubRights(d)))
	title := oneline.String(d.Name)
	if d.Completed {
		title = markDone + " " + title
	}
	b.WriteString(lipgloss.NewStyle().Width(w).Bold(true).Render(title) + "\n")

	var heads []string
	if g.Type == ghmodel.ItemDraft {
		heads = append(heads, githubKind(lang, g))
	} else {
		heads = append(heads, githubKind(lang, g)+" "+oneline.String(fmt.Sprintf("%s#%d", g.Repo, g.Number)))
		if s := pullreq.StateLabel(lang, g.State); s != "" {
			heads = append(heads, s)
		}
	}
	if s := m.githubAuthor(g); s != "" {
		heads = append(heads, s)
	}
	line(strings.Join(heads, " · "))
	line(m.st.dim.Render(oneline.String(d.PermalinkURL)))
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
		label = padRight(ansi.Truncate(oneline.String(label), labelW, "…"), labelW)
		line(indent + m.st.label.Render(label) + " " + value)
	}
	project := oneline.String(g.Project.Spec)
	if g.Project.Title != "" {
		project += " " + oneline.String(g.Project.Title)
	}
	field("Project", project)
	var who []string
	for _, a := range g.Assignees {
		who = append(who, "@"+oneline.String(a))
	}
	field(tGitHubAssignees.In(lang), strings.Join(who, " · "))
	var labels []string
	for _, l := range g.Labels {
		labels = append(labels, oneline.String(l))
	}
	field(tGitHubLabels.In(lang), strings.Join(labels, " · "))
	// The project's fields: one without a value too while it can be changed (—), the cursor
	// on them; ↑ a change not sent to GitHub yet.
	pending := m.githubPendingFields(d.GID)
	for i, f := range g.Fields {
		value := githubFieldValue(lang, f)
		if value == "" {
			if !canUpdate {
				continue
			}
			value = m.st.dim.Render("—")
		}
		if pending[f.ID] {
			value += " " + markPending
		}
		label := padRight(ansi.Truncate(oneline.String(f.Name), labelW, "…"), labelW)
		text := m.st.label.Render(label) + " " + value
		if !canUpdate || f.ID == "" {
			line(indent + text)
			continue
		}
		if x.item(itemGitHubField, i) {
			x.row(true, "▸"+text)
		} else {
			line(indent + text)
		}
	}

	fresh, ok := m.githubDetailFreshness(d)
	right := m.st.dim.Render(fresh)
	if !ok {
		right = m.st.errorText.Render(fresh)
	}
	b.WriteString("\n" + spread(m.st.sectionHeader.Render(tGitHubBody.In(lang)), right, w) + "\n")
	m.githubBody(x, d, 2)
}
