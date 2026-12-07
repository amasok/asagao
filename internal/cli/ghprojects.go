package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	idgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/pullreq"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The items of GitHub's Projects (v2) in the text output (Issue #105, design 7 章): read
// from GitHub's cache; an item's details are fetched first when older than five minutes.

// githubMark marks a GitHub Project and its items (the TUI's mark too).
const githubMark = "◇"

// allGitHub reports whether every task is an item of a GitHub Project.
func allGitHub(tasks []readmodel.TaskSummary) bool {
	return !slices.ContainsFunc(tasks, func(t readmodel.TaskSummary) bool { return t.GitHub == nil })
}

// githubItemName is an item's name in a list: its kind (PR, 下書き; none for an issue), its
// "<repository>#<number>", its title, and 外 for an outsider's.
func githubItemName(t readmodel.TaskSummary) string {
	g := t.GitHub
	var b strings.Builder
	switch g.Type {
	case ghmodel.ItemPull:
		b.WriteString("PR ")
	case ghmodel.ItemDraft:
		b.WriteString("下書き ")
	}
	if g.Repo != "" {
		_, name, _ := strings.Cut(g.Repo, "/")
		b.WriteString(name + "#" + strconv.Itoa(g.Number) + " ")
	}
	b.WriteString(t.Name)
	if g.External {
		b.WriteString(" 外")
	}
	return b.String()
}

// githubPeople are an item's assignees (two, then +n) and labels (two) in a list.
func githubPeople(g *readmodel.GitHubItem) string {
	var parts []string
	for i, a := range g.Assignees {
		if i == 2 {
			parts = append(parts, fmt.Sprintf("+%d", len(g.Assignees)-2))
			break
		}
		parts = append(parts, "@"+a)
	}
	for i, l := range g.Labels {
		if i == 2 {
			break
		}
		parts = append(parts, l)
	}
	return strings.Join(parts, " ")
}

// githubItemStatus is an item's state in a list: its Status field's value, else its state.
func githubItemStatus(g *readmodel.GitHubItem) string {
	for _, f := range g.Fields {
		if f.Type == ghmodel.FieldSingleSelect && strings.EqualFold(strings.TrimSpace(f.Name), "status") {
			return f.Value
		}
	}
	return githubState(g.Type, g.State, g.StateReason)
}

// githubState is an issue's or pull request's state in words.
func githubState(kind, state, reason string) string {
	switch state {
	case ghmodel.StateOpen:
		return "オープン"
	case ghmodel.StateDraft:
		return "ドラフト"
	case ghmodel.StateMerged:
		return "マージ済み"
	case ghmodel.StateClosed:
		if kind == ghmodel.ItemIssue && reason == "not_planned" {
			return "クローズ（見送り）"
		}
		return "クローズ"
	}
	return ""
}

// githubRows are the rows of a list of GitHub items only (design 7 章): where, name, state
// (Status), assignees, due date.
func githubRows(l i18n.Lang, tasks []readmodel.TaskSummary) [][]string {
	rows := make([][]string, 0, len(tasks))
	for _, t := range tasks {
		g := t.GitHub
		rows = append(rows, []string{checkbox(t.Completed), githubMark + " " + g.Project.Spec, githubItemName(t), githubItemStatus(g),
			githubPeople(&readmodel.GitHubItem{Assignees: g.Assignees}), formatDue(l, t), t.GID})
	}
	return rows
}

// printGitHubFetched says how old the GitHub items listed are (the oldest fetch).
func printGitHubFetched(w io.Writer, tasks []readmodel.TaskSummary, now time.Time) {
	var oldest time.Time
	for _, t := range tasks {
		if t.GitHub == nil {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, t.GitHub.FetchedAt); err == nil && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	if !oldest.IsZero() {
		fmt.Fprintf(w, "（GitHub %sの情報）\n", pullreq.Ago(i18n.Ja, oldest, now))
	}
}

// showGitHubItem is task show for item g of a GitHub Project: from GitHub's cache, its
// details fetched first when older than five minutes (unless offline). One not kept is an
// error, without asking GitHub.
func (a *app) showGitHubItem(cmd *cobra.Command, st *Local, g string, offline bool) error {
	ctx := cmd.Context()
	q := st.App.Query()
	t, err := q.GitHubItem(ctx, g)
	if err != nil {
		return err
	}
	if !offline && usecase.GitHubItemDetailsStale(t.GitHub.DetailsFetchedAt, time.Now()) {
		fctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		ferr := a.remote(fctx, st).Details(fctx, g)
		cancel()
		if t2, err := q.GitHubItem(ctx, g); err == nil {
			t = t2
		}
		if ferr != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "注意: GitHub から取れなかったため、キャッシュの内容です（%v）\n", ferr)
		}
	}
	if a.json {
		rd, err := a.redactor(ctx, st)
		if err != nil {
			return err
		}
		rd.Task(&t)
		return a.printJSON(&readmodel.TaskDetail{TaskSummary: t, Subtasks: []readmodel.TaskSummary{}, Stories: []readmodel.StoryView{},
			Attachments: []readmodel.AttachmentView{}, Followers: []readmodel.UserRef{},
			Dependencies: []readmodel.DependencyView{}, Dependents: []readmodel.DependencyView{}})
	}
	printGitHubItem(cmd.OutOrStdout(), t, time.Now())
	return nil
}

// printGitHubItem prints item t as text (design 6 章「Item の詳細」, without the keys).
func printGitHubItem(w io.Writer, t readmodel.TaskSummary, now time.Time) {
	g := t.GitHub
	fmt.Fprintf(w, "%s GitHub の Item — %s\n", githubMark,
		githubWriteNote(g.GitHubItemDetails != nil && g.CanUpdate != nil && *g.CanUpdate))
	fmt.Fprintf(w, "%s %s\n", checkbox(t.Completed), t.Name)
	kind := map[string]string{ghmodel.ItemIssue: "Issue", ghmodel.ItemPull: "PR", ghmodel.ItemDraft: "下書き"}[g.Type]
	head := []string{strings.TrimSpace(kind + " " + repoRef(g.Repo, g.Number))}
	if s := githubState(g.Type, g.State, g.StateReason); s != "" {
		head = append(head, s)
	}
	if g.Author != "" {
		by := "作った人 @" + g.Author
		if g.External {
			by = "[外の人] " + by
		}
		head = append(head, by)
	}
	fmt.Fprintln(w, strings.Join(head, " · "))
	if t.PermalinkURL != "" {
		fmt.Fprintln(w, t.PermalinkURL)
	}
	fmt.Fprintln(w)
	row := func(label, v string) {
		if v != "" {
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(label, 12), v)
		}
	}
	row("Project", strings.TrimSpace(g.Project.Spec+" "+g.Project.Title))
	var people []string
	for _, a := range g.Assignees {
		people = append(people, "@"+a)
	}
	row("担当", strings.Join(people, " · "))
	row("ラベル", strings.Join(g.Labels, " · "))
	for _, f := range g.Fields {
		v := f.Value
		if f.Type == ghmodel.FieldIteration && f.Start != "" {
			v += " (" + shortDate(f.Start) + "〜" + shortDate(f.End) + ")"
		}
		row(f.Name, v)
	}
	d := g.GitHubItemDetails
	if d == nil {
		return
	}
	if len(d.LinkedPulls) > 0 {
		fmt.Fprintln(w, "\nつながっている PR")
		for _, p := range d.LinkedPulls {
			fmt.Fprintf(w, "  %s %s  %s\n", repoRef(p.Repo, p.Number), p.Title, githubState(ghmodel.ItemPull, p.State, ""))
		}
	}
	if g.Type == ghmodel.ItemPull {
		fmt.Fprintln(w, "\nレビューは asagao pr show "+repoRef(g.Repo, g.Number)+" で読めます")
	}
	when := "まだ取っていません"
	if at, err := time.Parse(time.RFC3339Nano, d.DetailsFetchedAt); err == nil {
		when = "GitHub · " + pullreq.Ago(i18n.Ja, at, now)
	}
	fmt.Fprintf(w, "\n本文（%s）\n", when)
	for _, line := range strings.Split(strings.TrimRight(d.Body, "\n"), "\n") {
		if line != "" || d.Body != "" {
			fmt.Fprintln(w, "  "+line)
		}
	}
	if g.Type == ghmodel.ItemDraft {
		return
	}
	fmt.Fprintf(w, "\nコメント (%d)\n", max(d.CommentsTotal, len(d.Comments)))
	for _, c := range d.Comments {
		by := "@" + c.Author
		if c.External {
			by = "[外の人] " + by
		}
		at := ""
		if !c.CreatedAt.IsZero() {
			at = c.CreatedAt.Local().Format("01/02 15:04")
		}
		fmt.Fprintf(w, "  %s  %s\n", by, at)
		for _, line := range strings.Split(strings.TrimRight(c.Body, "\n"), "\n") {
			fmt.Fprintln(w, "    "+line)
		}
	}
	if rest := max(d.CommentsTotal-len(d.Comments), d.CommentsOmitted); rest > 0 {
		fmt.Fprintf(w, "  ほか %d 件（GitHub で見てください）\n", rest)
	}
}

// repoRef is "<repo>#<number>" ("" for a draft).
func repoRef(repo string, number int) string {
	if repo == "" {
		return ""
	}
	return repo + "#" + strconv.Itoa(number)
}

// shortDate is a date as MM/DD.
func shortDate(s string) string {
	if d, err := time.Parse(time.DateOnly, s); err == nil {
		return d.Format("01/02")
	}
	return s
}

// githubProjectMark is what project list says next to a GitHub Project.
func githubProjectMark(p readmodel.ProjectView) string {
	g := p.GitHub
	switch g.Missing {
	case ghmodel.MissingNotFound:
		return "  [見つかりません]"
	case ghmodel.MissingSSO:
		return "  [SSO の許可が要ります]"
	case ghmodel.MissingScope:
		return "  [権限がありません]"
	}
	mark := fmt.Sprintf("  [読み取りだけ・未完了 %d 件]", g.OpenItems)
	if g.Closed {
		mark += " [閉じた Project]"
	}
	return mark
}

// githubWriteNote says what asagao may change of a project's items: their fields (task
// field) when the viewer may change them (Issue #106), else nothing.
func githubWriteNote(canUpdate bool) string {
	if canUpdate {
		return "フィールドを変えられます（asagao task field。ほかは GitHub で）"
	}
	return "読み取りだけです（変えるときは GitHub で）"
}

// printGitHubProject prints GitHub Project p (project show).
func printGitHubProject(w io.Writer, p readmodel.ProjectView) {
	g := p.GitHub
	fmt.Fprintf(w, "%s GitHub の Project — %s\n", githubMark, githubWriteNote(g.CanUpdate))
	fmt.Fprintf(w, "%s %s\n", g.Spec, p.Name)
	if g.URL != "" {
		fmt.Fprintln(w, g.URL)
	}
	fmt.Fprintln(w)
	row := func(label, v string) {
		if v != "" {
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(label, 12), v)
		}
	}
	if g.Missing != "" {
		row("取れない理由", strings.TrimSpace(githubProjectMark(p)))
	}
	if g.Closed {
		row("状態", "閉じています")
	}
	row("Item", fmt.Sprintf("%d 件（未完了 %d 件）", g.Items, g.OpenItems))
	if g.Hidden > 0 {
		row("見えない Item", fmt.Sprintf("%d 件（見る権利がありません。GitHub で見てください）", g.Hidden))
	}
	for _, f := range g.Fields {
		row(f.Name, strings.TrimSpace(f.Type+" "+strings.Join(f.Options, " · ")))
	}
	fmt.Fprintf(w, "\nItem は asagao task list --where github --project %s で読めます\n", g.Spec)
}

// isGitHubProject reports whether p is a GitHub Project.
func isGitHubProject(p readmodel.ProjectView) bool {
	return p.Place == idgid.PlaceGitHub && p.GitHub != nil
}
