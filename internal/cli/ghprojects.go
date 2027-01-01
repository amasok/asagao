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

// githubItemName is an item's name in a list: its kind (PR, draft; none for an issue), its
// "<repository>#<number>", its title, and a mark for an outsider's.
func githubItemName(l i18n.Lang, t readmodel.TaskSummary) string {
	g := t.GitHub
	var b strings.Builder
	switch g.Type {
	case ghmodel.ItemPull:
		b.WriteString("PR ")
	case ghmodel.ItemDraft:
		b.WriteString(tGitHubDraft.In(l) + " ")
	}
	if g.Repo != "" {
		_, name, _ := strings.Cut(g.Repo, "/")
		b.WriteString(name + "#" + strconv.Itoa(g.Number) + " ")
	}
	b.WriteString(t.Name)
	if g.External {
		b.WriteString(" " + tGitHubOutsider.In(l))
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
func githubItemStatus(l i18n.Lang, g *readmodel.GitHubItem) string {
	for _, f := range g.Fields {
		if f.Type == ghmodel.FieldSingleSelect && strings.EqualFold(strings.TrimSpace(f.Name), "status") {
			return f.Value
		}
	}
	return githubState(l, g.Type, g.State, g.StateReason)
}

// githubState is an issue's or pull request's state in words.
func githubState(l i18n.Lang, kind, state, reason string) string {
	switch state {
	case ghmodel.StateOpen:
		return tGitHubOpen.In(l)
	case ghmodel.StateDraft:
		return tGitHubDraftState.In(l)
	case ghmodel.StateMerged:
		return tGitHubMerged.In(l)
	case ghmodel.StateClosed:
		if kind == ghmodel.ItemIssue && reason == "not_planned" {
			return tGitHubNotPlanned.In(l)
		}
		return tGitHubClosed.In(l)
	}
	return ""
}

// githubRows are the rows of a list of GitHub items only (design 7 章): where, name, state
// (Status), assignees, due date.
func githubRows(l i18n.Lang, tasks []readmodel.TaskSummary) [][]string {
	rows := make([][]string, 0, len(tasks))
	for _, t := range tasks {
		g := t.GitHub
		rows = append(rows, []string{checkbox(t.Completed), githubMark + " " + g.Project.Spec, githubItemName(l, t), githubItemStatus(l, g),
			githubPeople(&readmodel.GitHubItem{Assignees: g.Assignees}), formatDue(l, t), t.GID})
	}
	return rows
}

// printGitHubFetched says how old the GitHub items listed are (the oldest fetch).
func printGitHubFetched(w io.Writer, l i18n.Lang, tasks []readmodel.TaskSummary, now time.Time) {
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
		fmt.Fprintln(w, tGitHubFetched.F(l, pullreq.Ago(l, oldest, now)))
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
			fmt.Fprintln(cmd.ErrOrStderr(), tGitHubCacheOnly.F(a.lang, i18n.Message(a.lang, ferr)))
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
	printGitHubItem(cmd.OutOrStdout(), a.lang, t, time.Now())
	return nil
}

// printGitHubItem prints item t as text (design 6 章「Item の詳細」, without the keys).
func printGitHubItem(w io.Writer, l i18n.Lang, t readmodel.TaskSummary, now time.Time) {
	g := t.GitHub
	fmt.Fprintln(w, tGitHubItemHead.F(l, githubMark,
		githubWriteNote(l, g.GitHubItemDetails != nil && g.CanUpdate != nil && *g.CanUpdate)))
	fmt.Fprintf(w, "%s %s\n", checkbox(t.Completed), oneLine(t.Name))
	kind := map[string]string{ghmodel.ItemIssue: "Issue", ghmodel.ItemPull: "PR", ghmodel.ItemDraft: tGitHubDraft.In(l)}[g.Type]
	head := []string{strings.TrimSpace(kind + " " + repoRef(g.Repo, g.Number))}
	if s := githubState(l, g.Type, g.State, g.StateReason); s != "" {
		head = append(head, s)
	}
	if g.Author != "" {
		by := tGitHubAuthor.F(l, g.Author)
		if g.External {
			by = tGitHubOutsiderTag.In(l) + " " + by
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
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(oneLine(label), 12), oneLine(v))
		}
	}
	row("Project", strings.TrimSpace(g.Project.Spec+" "+g.Project.Title))
	var people []string
	for _, a := range g.Assignees {
		people = append(people, "@"+a)
	}
	row(tGitHubAssignees.In(l), strings.Join(people, " · "))
	row(tGitHubLabels.In(l), strings.Join(g.Labels, " · "))
	for _, f := range g.Fields {
		v := f.Value
		if f.Type == ghmodel.FieldIteration && f.Start != "" {
			v += " (" + tIterationRange.F(l, shortDate(f.Start), shortDate(f.End)) + ")"
		}
		row(f.Name, v)
	}
	d := g.GitHubItemDetails
	if d == nil {
		return
	}
	if len(d.LinkedPulls) > 0 {
		fmt.Fprintln(w, "\n"+tGitHubLinked.In(l))
		for _, p := range d.LinkedPulls {
			fmt.Fprintf(w, "  %s %s  %s\n", repoRef(p.Repo, p.Number), oneLine(p.Title), githubState(l, ghmodel.ItemPull, p.State, ""))
		}
	}
	if g.Type == ghmodel.ItemPull {
		fmt.Fprintln(w, "\n"+tGitHubReviews.F(l, repoRef(g.Repo, g.Number)))
	}
	when := tGitHubNotFetched.In(l)
	if at, err := time.Parse(time.RFC3339Nano, d.DetailsFetchedAt); err == nil {
		when = "GitHub · " + pullreq.Ago(l, at, now)
	}
	fmt.Fprintln(w, "\n"+tGitHubBody.F(l, when))
	for _, line := range strings.Split(strings.TrimRight(d.Body, "\n"), "\n") {
		if line != "" || d.Body != "" {
			fmt.Fprintln(w, "  "+line)
		}
	}
	if g.Type == ghmodel.ItemDraft {
		return
	}
	fmt.Fprintln(w, "\n"+tGitHubComments.F(l, max(d.CommentsTotal, len(d.Comments))))
	for _, c := range d.Comments {
		by := "@" + c.Author
		if c.External {
			by = tGitHubOutsiderTag.In(l) + " " + by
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
		fmt.Fprintln(w, "  "+tGitHubMore.F(l, rest))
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
func githubProjectMark(l i18n.Lang, p readmodel.ProjectView) string {
	g := p.GitHub
	switch g.Missing {
	case ghmodel.MissingNotFound:
		return "  [" + tGitHubNotFound.In(l) + "]"
	case ghmodel.MissingSSO:
		return "  [" + tGitHubNeedsSSO.In(l) + "]"
	case ghmodel.MissingScope:
		return "  [" + tGitHubNoScope.In(l) + "]"
	}
	mark := "  [" + tGitHubReadOnlyN.F(l, g.OpenItems) + "]"
	if g.Closed {
		mark += " [" + tGitHubClosedMark.In(l) + "]"
	}
	return mark
}

// githubWriteNote says what asagao may change of a project's items: their fields (task
// field) when the viewer may change them (Issue #106), else nothing.
func githubWriteNote(l i18n.Lang, canUpdate bool) string {
	if canUpdate {
		return tGitHubCanSetField.In(l)
	}
	return tGitHubReadOnly.In(l)
}

// printGitHubProject prints GitHub Project p (project show).
func printGitHubProject(w io.Writer, l i18n.Lang, p readmodel.ProjectView) {
	g := p.GitHub
	fmt.Fprintln(w, tGitHubProjectHead.F(l, githubMark, githubWriteNote(l, g.CanUpdate)))
	fmt.Fprintf(w, "%s %s\n", g.Spec, oneLine(p.Name))
	if g.URL != "" {
		fmt.Fprintln(w, g.URL)
	}
	fmt.Fprintln(w)
	row := func(label, v string) {
		if v != "" {
			fmt.Fprintf(w, "  %s  %s\n", runewidth.FillRight(oneLine(label), 12), oneLine(v))
		}
	}
	if g.Missing != "" {
		row(tGitHubWhyMissing.In(l), strings.TrimSpace(githubProjectMark(l, p)))
	}
	if g.Closed {
		row(tGitHubState.In(l), tGitHubIsClosed.In(l))
	}
	row("Item", tGitHubItems.F(l, g.Items, g.OpenItems))
	if g.Hidden > 0 {
		row(tGitHubHiddenLabel.In(l), tGitHubHidden.F(l, g.Hidden))
	}
	for _, f := range g.Fields {
		row(f.Name, strings.TrimSpace(f.Type+" "+strings.Join(f.Options, " · ")))
	}
	fmt.Fprintln(w, "\n"+tGitHubReadItems.F(l, g.Spec))
}

// isGitHubProject reports whether p is a GitHub Project.
func isGitHubProject(p readmodel.ProjectView) bool {
	return p.Place == idgid.PlaceGitHub && p.GitHub != nil
}
