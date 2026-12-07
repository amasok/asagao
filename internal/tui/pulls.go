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
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/ui/format"
)

// The pull requests linked to tasks (Issue #104, design 7 章): their mark in the lists, a
// section of the detail, the reviews to read, linking and unlinking them. No new key: all
// of it is from the detail's rows (Enter).

// pullThreadsShown is how many unresolved threads of a pull request the section shows.
const pullThreadsShown = 3

// pullFetchTimeout bounds a pull request's details asked of GitHub, and a link by hand.
const pullFetchTimeout = 20 * time.Second

// githubLoginAgain is said once a run after a sync whose GitHub login has a problem.
const githubLoginAgain = "GitHub にログインし直してください (" + format.GitHubLoginHelp + ")"

type (
	// pullDetailsFetchedMsg: pull request id's details were asked of GitHub for task (asked:
	// by the user, who is told how it went).
	pullDetailsFetchedMsg struct {
		task, id string
		asked    bool
		err      error
	}
	// pullReviewsLoadedMsg: the reviews of pull request id, as read from the cache.
	pullReviewsLoadedMsg struct {
		id    string
		lines []string
		err   error
	}
)

// pullScreen is the state of the reviews' overlay (a pull request's reviews and comments).
type pullScreen struct {
	id, title string
	lines     []string // nil while they are read
	err       string
	offset    int
}

// pullBadges are the marks of the tasks of rows (none on an error: the list is shown).
func pullBadges(ctx context.Context, l i18n.Lang, st *app.UseCases, rows []row, now time.Time) map[string]pullreq.Badge {
	var gids []string
	for _, r := range rows {
		if r.task != nil { // a local task has no link: nothing is found for it
			gids = append(gids, r.task.GID)
		}
	}
	if len(gids) == 0 {
		return nil
	}
	out, err := st.Query().PullBadges(ctx, l, gids, now)
	if err != nil {
		return nil
	}
	githubPullBadges(ctx, st, rows, now, out) // the pull requests that are items of a GitHub Project
	if len(out) == 0 {
		return nil
	}
	return out
}

// prBadge is a pull request mark in its colors (design 7 章「印」); all faint when it is old.
func (m *Model) prBadge(b pullreq.Badge) string {
	var s strings.Builder
	for _, g := range b.Segments {
		s.WriteString(m.toneStyle(g.Tone, b.Stale).Render(g.Text))
	}
	return s.String()
}

func (m *Model) toneStyle(t pullreq.Tone, stale bool) lipgloss.Style {
	if stale {
		return m.st.dim
	}
	switch t {
	case pullreq.Red:
		return lipgloss.NewStyle().Foreground(m.st.danger)
	case pullreq.Green:
		return lipgloss.NewStyle().Foreground(m.st.ok)
	case pullreq.Yellow:
		return lipgloss.NewStyle().Foreground(m.st.warn)
	}
	return m.st.dim
}

// oneLine is a text from GitHub on one line: without control characters, its line breaks
// and tabs made spaces (the store's driver already drops the controls; this is the screen's
// own guard).
func oneLine(s string) string {
	return strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(termsafe.String(s))
}

// renderPulls writes the section of the task's pull requests (design 7 章「TUI の詳細の画面」):
// none when GitHub is not in use, just the "add" row when none is linked.
func (m *Model) renderPulls(b *strings.Builder, w int, active bool, item func(itemKind, int) bool, row func(bool, string)) {
	v := m.detail.pulls
	if !v.GitHub.InUse {
		return
	}
	mismatch := format.PRFieldMismatch(m.lang, v.FieldMismatch) // Issue #167: not a row to choose
	if len(v.Pulls) == 0 && len(v.RemovedByAI) == 0 && mismatch == "" {
		if active {
			b.WriteString("\n")
			row(item(itemAddPull, 0), m.st.dim.Render("＋ PR を結び付ける"))
		}
		return
	}
	now := m.deps.Now()
	var latest time.Time
	for _, p := range v.Pulls {
		if t, err := time.Parse(time.RFC3339Nano, p.FetchedAt); err == nil && t.After(latest) {
			latest = t
		}
	}
	fresh, ok := format.GitHubFreshness(m.lang, v.GitHub, latest, now)
	right := m.st.dim.Render(fresh)
	if !ok {
		right = m.st.errorText.Render(fresh)
	}
	b.WriteString("\n" + spread(m.st.sectionHeader.Render(fmt.Sprintf("プルリクエスト (%d)", len(v.Pulls))), right, w) + "\n")
	for i, p := range v.Pulls {
		sel := item(itemPull, i)
		head, sub := m.pullLines(p, w, now)
		row(sel, head)
		for _, l := range sub {
			b.WriteString(ansi.Truncate(l, w, "…") + "\n")
		}
	}
	if mismatch != "" {
		b.WriteString(ansi.Truncate("  "+lipgloss.NewStyle().Foreground(m.st.warn).Render(mismatch), w, "…") + "\n")
	}
	if n := len(v.RemovedByAI); n > 0 {
		row(item(itemPullsRemoved, 0), m.st.dim.Render(fmt.Sprintf("  AI が外した結び付け (%d)", n)))
	}
	if active {
		row(item(itemAddPull, 0), m.st.dim.Render("  ＋ PR を結び付ける"))
	}
}

// spread puts left at the left of w columns and right at the right (right is dropped when
// both do not fit).
func spread(left, right string, w int) string {
	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}

// pullLines are a pull request's row (its first line) and the lines below it.
func (m *Model) pullLines(p readmodel.PullDetail, w int, now time.Time) (string, []string) {
	switch {
	case p.Pending:
		return "  " + m.st.dim.Render("PR を取っています (次の同期で出ます)"), nil
	case p.Missing:
		return "  " + oneLine(fmt.Sprintf("%s#%d", p.Repo, p.Number)) + "  " +
			m.st.errorText.Render("見つかりません (GitHub で消えたか、見る権利がありません)"), nil
	}
	st := pullreq.StatusOf(app.PullOf(p.PullSummary))
	right := m.toneStyle(st.Tone(), false).Render(pullreq.StateLabel(i18n.Ja, p.State))
	if p.Link == "manual" && desk.IsAI(p.Actor) {
		right = m.st.dim.Render("(AI が結んだ)") + "  " + right
	}
	left := "  " + oneLine(fmt.Sprintf("%s#%d %s", p.Repo, p.Number, p.Title))
	room := w - ansi.StringWidth(right) - 2
	if room < 10 {
		room = w
	}
	head := spread(ansi.Truncate(left, room, "…"), right, w)

	var sub []string
	var second []string
	if p.External {
		second = append(second, lipgloss.NewStyle().Foreground(m.st.danger).Faint(true).Render("外の人の PR (@"+oneLine(format.OrGhost(p.Author))+")"))
	}
	if rs := format.Reviewers(m.lang, p.PullSummary); len(rs) > 0 {
		outsiders := map[string]bool{}
		for _, r := range p.Reviews {
			if r.External {
				outsiders["@"+strings.ToLower(r.Author)] = true
			}
		}
		var words []string
		for _, r := range rs {
			w := r.Label + " " + oneLine(r.Who)
			if outsiders[strings.ToLower(r.Who)] && r.State != pullreq.Requested {
				w = m.outsider() + w
			}
			words = append(words, w)
		}
		second = append(second, m.st.dim.Render("レビュー  ")+strings.Join(words, " · "))
	}
	if len(second) > 0 {
		sub = append(sub, "    "+strings.Join(second, " · "))
	}
	if p.State == pullreq.StateMerged || p.State == pullreq.StateClosed {
		return head, sub
	}
	var third []string
	if ci := pullreq.CILabel(i18n.Ja, p.CI); ci != "" {
		s := m.st.dim
		if p.CI == pullreq.CIFailure {
			s = m.st.errorText
		}
		third = append(third, s.Render(ci))
	}
	unresolved := unresolvedThreads(p.Threads)
	fetched := p.DetailsFetchedAt != ""
	if n := p.UnresolvedThreads; n > 0 || len(unresolved) > 0 {
		if fetched {
			n = len(unresolved)
		}
		text := "未解決のコメント " + pullreq.Count(n)
		if !fetched {
			text += " (Enter → レビューを読む)"
		}
		third = append(third, text)
	}
	if len(third) > 0 {
		sub = append(sub, "    "+strings.Join(third, " · "))
	}
	if !fetched {
		return head, sub
	}
	bar := m.st.dim.Render("┊ ")
	for i, t := range unresolved {
		if i == pullThreadsShown {
			sub = append(sub, "    "+bar+m.st.dim.Render(fmt.Sprintf("ほか %d 件 (Enter → レビューを読む)", len(unresolved)-i)))
			break
		}
		sub = append(sub, "    "+bar+m.threadLine(t))
	}
	return head, sub
}

// outsider is the mark before an outsider's review or comment (faint red).
func (m *Model) outsider() string {
	return lipgloss.NewStyle().Foreground(m.st.danger).Faint(true).Render(format.OutsiderMark(m.lang))
}

// threadLine is a thread in a line: where, who began it, the first line of what they said.
func (m *Model) threadLine(t ghmodel.Thread) string {
	where := t.Path
	if t.Line > 0 {
		where = fmt.Sprintf("%s:%d", t.Path, t.Line)
	}
	s := m.st.dim.Render(oneLine(where))
	if len(t.Comments) > 0 {
		c := t.Comments[0]
		first, _ := format.FirstLine(c.Body)
		s += "  "
		if c.External {
			s += m.outsider()
		}
		s += "@" + oneLine(format.OrGhost(c.Author)) + "  " + oneLine(first)
		if n := len(t.Comments) - 1; n > 0 {
			s += m.st.dim.Render(fmt.Sprintf(" (返事 %d)", n))
		}
	}
	return s
}

// unresolvedThreads are the threads not resolved, the newest (by their last comment) first.
func unresolvedThreads(ts []ghmodel.Thread) []ghmodel.Thread {
	var out []ghmodel.Thread
	for _, t := range ts {
		if !t.Resolved {
			out = append(out, t)
		}
	}
	last := func(t ghmodel.Thread) time.Time {
		if len(t.Comments) == 0 {
			return time.Time{}
		}
		return t.Comments[len(t.Comments)-1].CreatedAt
	}
	slices.SortStableFunc(out, func(a, b ghmodel.Thread) int { return last(b).Compare(last(a)) })
	return out
}

// pullAt is the i-th pull request of the section.
func (m *Model) pullAt(i int) (readmodel.PullDetail, bool) {
	if i < 0 || i >= len(m.detail.pulls.Pulls) {
		return readmodel.PullDetail{}, false
	}
	return m.detail.pulls.Pulls[i], true
}

// openPullActions offers what can be done with the i-th pull request: only unlinking it when
// it is not known (missing, not fetched yet).
func (m *Model) openPullActions(i int) tea.Cmd {
	p, ok := m.pullAt(i)
	if !ok {
		return nil
	}
	name := oneLine(fmt.Sprintf("%s#%d", p.Repo, p.Number))
	if p.Pending {
		name = "取っている PR"
	}
	items := []pickerItem{{label: "結び付けを外す", value: "unlink\x00" + p.ID}}
	if !p.Pending && !p.Missing {
		items = append([]pickerItem{
			{label: "レビューを読む", value: "read\x00" + p.ID},
			{label: "ブラウザで開く", value: "open\x00" + p.ID},
			{label: "レビューを取り直す", value: "fetch\x00" + p.ID},
		}, items...)
	}
	m.picker = &picker{kind: pickPullAction, title: "PR " + truncateRunes(name, 60), items: items}
	return nil
}

// openPullsRemoved lists the links an agent removed, to link one again.
func (m *Model) openPullsRemoved() tea.Cmd {
	rs := m.detail.pulls.RemovedByAI
	if len(rs) == 0 {
		return nil
	}
	items := make([]pickerItem, 0, len(rs))
	for _, p := range rs {
		label := "取っていない PR"
		if p.Repo != "" {
			label = fmt.Sprintf("%s#%d %s", p.Repo, p.Number, p.Title)
		}
		items = append(items, pickerItem{label: truncateRunes(oneLine(label), 60), value: p.ID,
			hint: "結び直す · " + oneLine(p.Actor) + " が外した"})
	}
	m.picker = &picker{kind: pickPullRelink, title: "AI が外した結び付け (選ぶと結び直します)", items: items}
	return nil
}

// handlePullPicker runs the choice made in pickPullAction or pickPullRelink.
func (m *Model) handlePullPicker(p *picker, item pickerItem) (tea.Cmd, bool) {
	d := m.detail.task
	switch p.kind {
	case pickPullAction:
		if d == nil {
			return nil, true
		}
		action, id, _ := strings.Cut(item.value, "\x00")
		var pull readmodel.PullDetail
		for _, q := range m.detail.pulls.Pulls {
			if q.ID == id {
				pull = q
			}
		}
		switch action {
		case "read":
			return m.openPullReviews(pull), true
		case "open":
			return m.openURL(pull.URL), true
		case "fetch":
			return m.fetchPullDetails(d.GID, id, true), true
		case "unlink":
			links := m.deps.App.PullLinks(m.deps.Remote, m.deps.Now)
			task := d.GID
			return func() tea.Msg {
				if _, err := links.Unlink(m.ctx, task, readmodel.PullSpec{ID: id}); err != nil {
					return writeDoneMsg{err: err}
				}
				return writeDoneMsg{status: "PR の結び付けを外しました"}
			}, true
		}
		return nil, true
	case pickPullRelink:
		if d == nil || item.value == "" {
			return nil, true
		}
		return m.linkPullSpec(d.GID, readmodel.PullSpec{ID: item.value}, "PR を結び直しました"), true
	}
	return nil, false
}

// linkPull links the pull request typed in the prompt to the task shown.
func (m *Model) linkPull(value string) tea.Cmd {
	d := m.detail.task
	if d == nil {
		return nil
	}
	spec, err := app.ParsePullSpec(value, false)
	if err != nil {
		m.status = errText(err)
		return nil
	}
	return m.linkPullSpec(d.GID, spec, fmt.Sprintf("PR を結び付けました (%s#%d)", spec.Repo, spec.Number))
}

func (m *Model) linkPullSpec(task string, spec readmodel.PullSpec, done string) tea.Cmd {
	links := m.deps.App.PullLinks(m.deps.Remote, m.deps.Now)
	m.status = "PR を結び付けています…"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, pullFetchTimeout)
		defer cancel()
		if _, err := links.Link(ctx, task, spec); err != nil {
			return writeDoneMsg{err: err}
		}
		return writeDoneMsg{status: done}
	}
}

// fetchPullDetails asks GitHub for pull request id's details (its comments).
func (m *Model) fetchPullDetails(task, id string, asked bool) tea.Cmd {
	if m.deps.Remote.NeverConnects() {
		if asked {
			m.status = "GitHub につながらないので取り直せません"
		}
		return nil
	}
	if m.detail.pullsAsked == nil {
		m.detail.pullsAsked = map[string]time.Time{}
	}
	m.detail.pullsAsked[id] = m.deps.Now()
	if asked {
		m.status = "レビューを取り直しています…"
	}
	remote := m.deps.Remote
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, pullFetchTimeout)
		defer cancel()
		return pullDetailsFetchedMsg{task: task, id: id, asked: asked, err: remote.Details(ctx, id)}
	}
}

// refreshPulls asks again for the details of the pull requests of task gid shown that are
// older than detailRefreshAge (design 4 章), each once in that time from here.
func (m *Model) refreshPulls(task string) tea.Cmd {
	now := m.deps.Now()
	var cmds []tea.Cmd
	for _, p := range m.detail.pulls.Pulls {
		if p.Pending || p.Missing {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, p.DetailsFetchedAt); err == nil && now.Sub(at) < detailRefreshAge {
			continue
		}
		if at, ok := m.detail.pullsAsked[p.ID]; ok && now.Sub(at) < detailRefreshAge {
			continue
		}
		cmds = append(cmds, m.fetchPullDetails(task, p.ID, false))
	}
	return tea.Batch(cmds...)
}

// openPullReviews shows pull request p's reviews and comments, read from the cache.
func (m *Model) openPullReviews(p readmodel.PullDetail) tea.Cmd {
	m.openOverlay(overlayPullReviews)
	m.pullView = pullScreen{id: p.ID, title: oneLine(fmt.Sprintf("%s#%d のレビュー", p.Repo, p.Number))}
	return m.loadPullReviews(p.ID)
}

func (m *Model) loadPullReviews(id string) tea.Cmd {
	q, lang := m.deps.App.Query(), m.lang
	return func() tea.Msg {
		d, err := q.PullByID(m.ctx, readmodel.PullSpec{ID: id})
		if err != nil {
			return pullReviewsLoadedMsg{id: id, err: err}
		}
		names := map[string]string{}
		if len(d.Tasks) > 0 {
			if got, err := q.TaskSummaries(m.ctx, d.Tasks); err == nil {
				for g, t := range got {
					names[g] = t.Name
				}
			}
		}
		return pullReviewsLoadedMsg{id: id, lines: format.PullReviewLines(lang, d, names, false)}
	}
}

func (m *Model) handlePullReviewsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "q":
		m.closeOverlay(overlayPullReviews)
	case "j", "down":
		m.pullView.offset++
	case "k", "up":
		m.pullView.offset = max(0, m.pullView.offset-1)
	case "g", "home":
		m.pullView.offset = 0
	case "ctrl+d", "pgdown", "space":
		m.pullView.offset += 10
	case "ctrl+u", "pgup":
		m.pullView.offset = max(0, m.pullView.offset-10)
	}
	return m, nil
}

func (m *Model) renderPullReviews(w, h int) string {
	lines := []string{m.st.dim.Render("j/k スクロール  esc 閉じる"), ""}
	inner := max(10, w-4)
	switch {
	case m.pullView.err != "":
		lines = append(lines, m.st.errorText.Render(m.pullView.err))
	case m.pullView.lines == nil:
		lines = append(lines, m.st.dim.Render("読み込んでいます…"))
	}
	for _, l := range m.pullView.lines {
		lines = append(lines, strings.Split(ansi.Wrap(oneLine(l), inner, ""), "\n")...)
	}
	m.pullView.offset = clamp(m.pullView.offset, 0, max(0, len(lines)-(h-3)))
	return m.pane(m.pullView.title, lines[m.pullView.offset:], w, h, true)
}

// githubLoginStatus is what to say after a sync whose GitHub login has a problem: once a run.
func (m *Model) githubLoginStatus(res readmodel.SyncResult) string {
	if m.githubLoginSaid {
		return ""
	}
	for _, p := range res.Providers {
		if p.Place == gid.PlaceGitHub.String() && p.LoginProblem {
			m.githubLoginSaid = true
			return githubLoginAgain
		}
	}
	return ""
}

// githubSynced reports whether a sync reached GitHub (its marks may have changed).
func githubSynced(res readmodel.SyncResult) bool {
	for _, p := range res.Providers {
		if p.Place == gid.PlaceGitHub.String() && p.Skipped == "" && p.Error == "" {
			return true
		}
	}
	return false
}

func (m *Model) updatePulls(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case pullDetailsFetchedMsg:
		if msg.asked {
			if msg.err != nil {
				m.status = "レビューを取り直せませんでした: " + errText(msg.err)
			} else {
				m.status = "レビューを取り直しました"
			}
		}
		if msg.err != nil || msg.task != m.detailGID() {
			return m, nil, true
		}
		cmds := []tea.Cmd{m.loadDetail(msg.task)}
		if m.showing(overlayPullReviews) && m.pullView.id == msg.id {
			cmds = append(cmds, m.loadPullReviews(msg.id))
		}
		return m, tea.Batch(cmds...), true
	case pullReviewsLoadedMsg:
		if msg.id != m.pullView.id {
			return m, nil, true
		}
		if msg.err != nil {
			m.pullView.err = errText(msg.err)
			m.pullView.lines = nil
		} else {
			m.pullView.err = ""
			m.pullView.lines = append([]string{}, msg.lines...) // not nil: read
		}
		return m, nil, true
	}
	return m, nil, false
}
