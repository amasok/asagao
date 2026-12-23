package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// The items of GitHub's Projects (v2) as the entry points read them (Issue #105, design 5・
// 7・8 章): from GitHub's cache only, the projects of the settings as this process last read
// them (GitHubScope). They are shown as tasks (readmodel.TaskSummary) with their own
// "github" key, never with Asana's assignee, tags or memberships; asagao only reads them.

// GitHubProjectStore is the part of the store GitHub's Projects are read from
// (*store.Store).
type GitHubProjectStore interface {
	GitHubProjectRows(ctx context.Context, specs []string) ([]readmodel.GitHubProjectRow, error)
	GitHubItemRows(ctx context.Context, specs []string) ([]readmodel.GitHubItemRow, error)
	GitHubItemRow(ctx context.Context, specs []string, id string) (readmodel.GitHubItemRow, error)
	GitHubViewerLogin(ctx context.Context) (string, error)
}

// GitHubScope is what of GitHub's cache the reads show: the Projects of the settings and
// the repositories watched, as this process last read them (design 1 章). A long-running
// process (the TUI, the MCP server) reads the projects again at most every
// GitHubScopeReload, as GitHub's sync does; one it cannot read keeps the last ones. It is
// shared by the copies of the use cases (UseCases.WithGitHubScope).
type GitHubScope struct {
	mu       sync.Mutex
	projects []string
	repos    []string
	reload   func() ([]string, error)
	readAt   time.Time
	now      func() time.Time
}

// GitHubScopeReload is how often a GitHubScope reads the settings' projects again.
const GitHubScopeReload = time.Minute

// NewGitHubScope is the scope of projects and repos (as config.toml has them), read again
// with reload (nil: never).
func NewGitHubScope(projects, repos []string, reload func() ([]string, error)) *GitHubScope {
	s := &GitHubScope{projects: settings.NormalizeGitHubProjects(projects), reload: reload, now: time.Now}
	for _, r := range repos {
		s.repos = append(s.repos, strings.ToLower(r))
	}
	s.readAt = s.now()
	return s
}

// Projects are the projects ("owner/number" as kept) the reads show (none for a nil scope).
func (s *GitHubScope) Projects() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.now(); s.reload != nil && (now.Sub(s.readAt) >= GitHubScopeReload || now.Before(s.readAt)) {
		s.readAt = now
		if ps, err := s.reload(); err == nil {
			s.projects = settings.NormalizeGitHubProjects(ps)
		}
	}
	return slices.Clone(s.projects)
}

// Repos are the repositories watched (lowercased).
func (s *GitHubScope) Repos() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.repos)
}

var (
	// ErrItemNotKept is an item asked for that asagao did not fetch (design 8 章): nothing
	// is asked of GitHub for it.
	ErrItemNotKept = i18n.Errorf(tItemNotKept)
	// ErrNotAnItem is a GitHub id asked for as a task that is not a Project's item.
	ErrNotAnItem = i18n.Errorf(tNotAnItem)
)

// GitHubItemDetailsAge is how old an item's details must be to be fetched again when it is
// opened (design 3 章「詳細を取るとき」, as ghsync.ItemDetailsInterval).
const GitHubItemDetailsAge = 5 * time.Minute

// GitHubItemDetailsStale reports whether details fetched at fetchedAt ("" never) are to be
// fetched again at now.
func GitHubItemDetailsStale(fetchedAt string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, fetchedAt)
	return err != nil || now.Sub(at) >= GitHubItemDetailsAge || now.Before(at)
}

// isGitHubID reports whether g is the id of a thing of GitHub ("gh:…").
func isGitHubID(g string) bool { return route(g) == gid.PlaceGitHub }

// OnGitHub reports whether g is the id of a thing of GitHub ("gh:…"), which asagao only
// reads: the entry points read it from GitHub's cache (GitHubItem, GitHubProject), never
// ask Asana about it.
func OnGitHub(g string) bool { return isGitHubID(g) }

// IsGitHubItemID reports whether g is the id of a Project's item ("gh:PVTI_…").
func IsGitHubItemID(g string) bool {
	return isGitHubID(g) && strings.HasPrefix(strings.TrimPrefix(g, gid.GitHubPrefix), "PVTI_")
}

// githubSpecs are the projects the reads show (none without GitHub's store).
func (q Query) githubSpecs() []string {
	if q.GitHub == nil {
		return nil
	}
	return q.Scope.Projects()
}

// GitHubProviderStatus is GitHub's state for sync_status, its Projects counted among those
// of the settings only (nil when GitHub is not in use).
func (q Query) GitHubProviderStatus(ctx context.Context) (*readmodel.ProviderStatus, error) {
	return q.GitHubStatus(ctx, q.githubSpecs())
}

// githubView is what mapping the items takes: their projects (by id), the token's login
// and the repositories watched.
type githubView struct {
	projects map[string]readmodel.GitHubProjectRow
	viewer   string
	repos    []string
}

func (q Query) githubView(ctx context.Context, specs []string) (githubView, error) {
	v := githubView{projects: map[string]readmodel.GitHubProjectRow{}, repos: q.Scope.Repos()}
	rows, err := q.GitHub.GitHubProjectRows(ctx, specs)
	if err != nil {
		return v, err
	}
	for _, p := range rows {
		if p.ID != "" {
			v.projects[p.ID] = p
		}
	}
	v.viewer, err = q.GitHub.GitHubViewerLogin(ctx)
	return v, err
}

// githubFilter is BuildFilterWhere's filter of GitHub Project pg: its items, by everyone
// unless an assignee is asked for; a section asked for is a filter they cannot have.
func (q Query) githubFilter(ctx context.Context, spec readmodel.FilterSpec, pg string, out TaskList, now time.Time) (TaskList, error) {
	if spec.Section != "" {
		out.unapplied = append(out.unapplied, "section")
	}
	spec.Project, spec.Section = "", ""
	if len(spec.Assignees) == 0 {
		spec.Assignees = []string{"any"} // a project's items are everyone's
	}
	f, err := q.BuildFilter(ctx, spec, now)
	if err != nil {
		return out, err
	}
	f.ProjectGID = pg
	out.Filter = f
	out.Where = WhereGitHub
	return out, nil
}

// githubItems are the items of GitHub's Projects that in's filter keeps, in the projects'
// order (the settings'), each project's items in its order. A filter they cannot have (a
// tag, a section, a custom field, a parent, an assignee other than me) keeps none of them,
// and is named in unapplied — only when there are items to leave out, so that who has no
// Project sees no difference (design 0 章).
func (q Query) githubItems(ctx context.Context, in TaskList) (out []readmodel.TaskSummary, unapplied []string, err error) {
	specs := q.githubSpecs()
	f := in.Filter
	if len(specs) == 0 || f.ProjectGID != "" && !isGitHubID(f.ProjectGID) {
		return nil, nil, nil
	}
	if f.OnlyLocal() || f.Blocked { // agent, none, dependencies: no item has them (Issue #296, design.md 5.1; not unapplied)
		return nil, nil, nil
	}
	rows, err := q.GitHub.GitHubItemRows(ctx, specs)
	if err != nil || len(rows) == 0 {
		return nil, nil, err
	}
	unapplied = append(unapplied, in.unapplied...)
	if len(f.Tags) > 0 {
		unapplied = append(unapplied, "tag")
	}
	if f.SectionGID != "" {
		unapplied = append(unapplied, "section")
	}
	if len(f.Fields) > 0 {
		unapplied = append(unapplied, "field")
	}
	if f.ParentGID != "" {
		unapplied = append(unapplied, "parent")
	}
	mine := false
	if len(f.AssigneeGIDs) > 0 && !in.AssigneeDefaulted {
		// my items when I am one of the assignees: others' cannot be told (design 7 章)
		me, err := q.MeGID(ctx)
		if err != nil && !errors.Is(err, readmodel.ErrNotFound) {
			return nil, nil, err
		}
		if me == "" || !slices.Contains(f.AssigneeGIDs, me) {
			unapplied = append(unapplied, "assignee")
		}
		mine = true
	}
	if len(unapplied) > 0 {
		return nil, slices.Compact(unapplied), nil
	}
	v, err := q.githubView(ctx, specs)
	if err != nil {
		return nil, nil, err
	}
	words := strings.Fields(strings.ToLower(f.Query))
	var after time.Time
	if f.ModifiedAfter != "" {
		after, _ = time.Parse(time.RFC3339, f.ModifiedAfter)
	}
	for _, r := range rows {
		p, ok := v.projects[r.ProjectID]
		if !ok || f.ProjectGID != "" && r.ProjectID != f.ProjectGID {
			continue
		}
		t := v.summary(r, p)
		switch {
		case f.Completed != nil && t.Completed != *f.Completed,
			f.DueBefore != "" && (t.DueOn == "" || t.DueOn > f.DueBefore),
			f.DueAfter != "" && (t.DueOn == "" || t.DueOn < f.DueAfter),
			!after.IsZero() && modifiedTime(t).Before(after),
			mine && (v.viewer == "" || !slices.ContainsFunc(t.GitHub.Assignees, func(a string) bool { return strings.EqualFold(a, v.viewer) })),
			f.GIDs != nil && len(words) == 0,
			!matchesWords(t, words):
			continue
		}
		out = append(out, t)
	}
	return out, nil, nil
}

// matchesWords reports whether every word is in item t's title or its "<repo>#<number>".
func matchesWords(t readmodel.TaskSummary, words []string) bool {
	hay := strings.ToLower(t.Name)
	if t.GitHub != nil && t.GitHub.Repo != "" {
		hay += " " + strings.ToLower(t.GitHub.Repo) + "#" + strconv.Itoa(t.GitHub.Number)
	}
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// dueNames are the names of the date field that is an item's due date (design 5 章, 12 章
// の 6), compared without case and the spaces around.
var dueNames = []string{"期日", "締め切り", "due", "due date", "deadline"}

// DueField is the id of project fields' due date field: the first date field of one of
// dueNames ("" none).
func DueField(fields []ghmodel.ProjectField) string {
	for _, f := range fields {
		if f.Type == ghmodel.FieldDate && slices.Contains(dueNames, strings.ToLower(strings.TrimSpace(f.Name))) {
			return f.ID
		}
	}
	return ""
}

// The forms checked again before a URL is made of them (they were checked when fetched).
var (
	repoForm  = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)
	loginForm = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
)

// GitHubProjectURL is project p's page, made by asagao from its settings' owner and number
// (never a URL GitHub answered).
func GitHubProjectURL(p readmodel.GitHubProjectRow) string {
	owner, _, _ := strings.Cut(p.Spec, "/")
	if !loginForm.MatchString(owner) {
		return ""
	}
	kind := "users"
	if p.OwnerKind == ghmodel.OwnerOrg {
		kind = "orgs"
	}
	n := p.Number
	if _, num, ok := strings.Cut(p.Spec, "/"); ok {
		n, _ = strconv.Atoi(num)
	}
	return "https://github.com/" + kind + "/" + owner + "/projects/" + strconv.Itoa(n)
}

// githubURL is the page of an issue or pull request number of repo ("" for a repo not of
// its form).
func githubURL(repo, kind string, number int) string {
	if !repoForm.MatchString(repo) || number <= 0 {
		return ""
	}
	return "https://github.com/" + repo + "/" + kind + "/" + strconv.Itoa(number)
}

// itemURL is item it's page: its issue's or pull request's, a draft's project's.
func itemURL(it ghmodel.ProjectItem, p readmodel.GitHubProjectRow) string {
	switch it.Type {
	case ghmodel.ItemIssue:
		return githubURL(it.Repo, "issues", it.Number)
	case ghmodel.ItemPull:
		return githubURL(it.Repo, "pull", it.Number)
	}
	return GitHubProjectURL(p)
}

// insiders are the author associations that may make an author an insider.
var insiders = map[string]bool{"OWNER": true, "MEMBER": true, "COLLABORATOR": true}

// external says whether author (of association assoc with repo) is outside project p
// (design 6 章「外の人」): not the token's account, nor an owner, member or collaborator of
// a repository that is the project owner's or watched. A draft's author is never one (only
// who may write the project makes one).
func (v githubView) external(author, assoc, repo string, p readmodel.GitHubProjectRow, draft bool) bool {
	if draft || author != "" && strings.EqualFold(author, v.viewer) {
		return false
	}
	if !insiders[assoc] {
		return true
	}
	repoOwner, _, _ := strings.Cut(repo, "/")
	projectOwner, _, _ := strings.Cut(p.Spec, "/")
	return !(repoOwner != "" && (strings.EqualFold(repoOwner, projectOwner) || strings.EqualFold(repoOwner, p.Owner)) ||
		slices.Contains(v.repos, strings.ToLower(repo)))
}

// summary is item r of project p as a task (design 5 章「Item を行の型に写す」).
func (v githubView) summary(r readmodel.GitHubItemRow, p readmodel.GitHubProjectRow) readmodel.TaskSummary {
	it := r.Item
	t := readmodel.TaskSummary{
		GID:          r.ID,
		Name:         it.Title,
		Completed:    it.State == ghmodel.StateClosed || it.State == ghmodel.StateMerged,
		PermalinkURL: itemURL(it, p),
		Place:        gid.PlaceGitHub,
		Memberships:  []readmodel.MembershipView{},
		Tags:         []string{},
	}
	if t.Name == "" {
		t.Name = tNoTitle.In(i18n.Default()) // a value of the item as read, in the language of the moment
	}
	mod := it.UpdatedAt
	if it.ContentUpdatedAt.After(mod) {
		mod = it.ContentUpdatedAt
	}
	if !mod.IsZero() {
		t.ModifiedAt = mod.UTC().Format(time.RFC3339)
	}
	g := &readmodel.GitHubItem{
		Type: it.Type, Repo: it.Repo, Number: it.Number, State: it.State, StateReason: it.StateReason,
		Author: it.Author, AuthorAssociation: it.AuthorAssociation,
		External:  v.external(it.Author, it.AuthorAssociation, it.Repo, p, it.Type == ghmodel.ItemDraft),
		Assignees: append([]string{}, it.Assignees...), Labels: []string{},
		Project: readmodel.GitHubProjectRef{ID: p.ID, Spec: p.Spec, Owner: p.Owner, OwnerKind: p.OwnerKind, Number: p.Number, Title: p.Title},
		Fields:  fieldValues(p.Fields, it.Values), FetchedAt: r.FetchedAt, Position: r.Position,
	}
	for _, l := range it.Labels {
		g.Labels = append(g.Labels, l.Name)
	}
	if due := DueField(p.Fields); due != "" {
		if d := it.Values[due].Date; d != "" {
			t.DueOn = d
		}
	}
	t.GitHub = g
	return t
}

// fieldValues are an item's values, in the order of the project's fields; a value of a
// field, an option or an iteration the definition has not is left out.
func fieldValues(fields []ghmodel.ProjectField, values map[string]ghmodel.FieldValue) []readmodel.GitHubFieldValue {
	out := []readmodel.GitHubFieldValue{}
	for _, f := range fields {
		val, ok := values[f.ID]
		if !ok {
			continue
		}
		fv := readmodel.GitHubFieldValue{Name: f.Name, Type: f.Type, FieldID: f.ID}
		switch f.Type {
		case ghmodel.FieldSingleSelect:
			i := slices.IndexFunc(f.Options, func(o ghmodel.FieldOption) bool { return o.ID == val.Option })
			if val.Option == "" || i < 0 {
				continue
			}
			fv.Value, fv.OptionID, fv.Color = f.Options[i].Name, val.Option, f.Options[i].Color
		case ghmodel.FieldIteration:
			i := slices.IndexFunc(f.Iterations, func(o ghmodel.Iteration) bool { return o.ID == val.Iteration })
			if val.Iteration == "" || i < 0 {
				continue
			}
			it := f.Iterations[i]
			fv.Value, fv.OptionID, fv.Start, fv.End = it.Title, it.ID, it.Start, iterationEnd(it)
		case ghmodel.FieldDate:
			fv.Value = val.Date
		case ghmodel.FieldNumber:
			if val.Number == nil {
				continue
			}
			fv.Value = strconv.FormatFloat(*val.Number, 'f', -1, 64)
		case ghmodel.FieldText:
			fv.Value = val.Text
		default:
			continue
		}
		if fv.Value == "" {
			continue
		}
		out = append(out, fv)
	}
	return out
}

// fieldChoices are all the fields of a project (fields), an item's values among them
// (values, fieldValues's), each with its id and what it can be set to: an agent changing a
// field learns its choices from get_task (Issue #106, design 3 章「MCP」).
func fieldChoices(fields []ghmodel.ProjectField, values []readmodel.GitHubFieldValue) []readmodel.GitHubFieldValue {
	out := make([]readmodel.GitHubFieldValue, 0, len(fields))
	for _, f := range fields {
		fv := readmodel.GitHubFieldValue{Name: f.Name, Type: f.Type, FieldID: f.ID}
		if i := slices.IndexFunc(values, func(v readmodel.GitHubFieldValue) bool { return v.FieldID == f.ID }); i >= 0 {
			fv = values[i]
		}
		fv.ID = f.ID
		switch f.Type {
		case ghmodel.FieldSingleSelect:
			fv.Options = make([]readmodel.GitHubOptionChoice, 0, len(f.Options))
			for _, o := range f.Options {
				fv.Options = append(fv.Options, readmodel.GitHubOptionChoice{ID: o.ID, Name: o.Name})
			}
		case ghmodel.FieldIteration:
			for _, it := range sortedIterations(f.Iterations) {
				fv.Iterations = append(fv.Iterations, readmodel.GitHubIterationChoice{
					ID: it.ID, Title: it.Title, Start: it.Start, End: iterationEnd(it), Completed: it.Completed})
			}
		}
		out = append(out, fv)
	}
	return out
}

// iterationEnd is the last day of iteration it ("" when its start is not a date).
func iterationEnd(it ghmodel.Iteration) string {
	start, err := time.Parse(time.DateOnly, it.Start)
	if err != nil || it.Days <= 0 {
		return ""
	}
	return start.AddDate(0, 0, it.Days-1).Format(time.DateOnly)
}

// KnownFields are the custom fields the cache knows: Asana's (local-only tasks use them
// too) and those of the GitHub Projects of the settings (Issue #188: the fields asagao mcp
// --allow-write names are looked up among them).
func (q Query) KnownFields(ctx context.Context) (asana, github []readmodel.FieldName, err error) {
	if asana, err = q.CustomFieldNames(ctx); err != nil {
		return nil, nil, err
	}
	if specs := q.githubSpecs(); len(specs) > 0 {
		rows, err := q.GitHub.GitHubProjectRows(ctx, specs)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range rows {
			for _, f := range p.Fields {
				github = append(github, readmodel.FieldName{GID: f.ID, Name: f.Name})
			}
		}
	}
	return asana, github, nil
}

// GitHubProjects are GitHub's Projects of the settings kept, as projects (Place
// gid.PlaceGitHub), in the settings' order: one not fetched says why (GitHub.Missing).
func (q Query) GitHubProjects(ctx context.Context) ([]readmodel.ProjectView, error) {
	specs := q.githubSpecs()
	if len(specs) == 0 {
		return nil, nil
	}
	rows, err := q.GitHub.GitHubProjectRows(ctx, specs)
	if err != nil {
		return nil, err
	}
	out := make([]readmodel.ProjectView, 0, len(rows))
	for _, p := range rows {
		out = append(out, githubProjectView(p, false))
	}
	return out, nil
}

func githubProjectView(p readmodel.GitHubProjectRow, withFields bool) readmodel.ProjectView {
	name := p.Title
	if name == "" {
		name = p.Spec
	}
	owner := p.Owner
	if owner == "" {
		owner, _, _ = strings.Cut(p.Spec, "/")
	}
	number := p.Number
	if number == 0 {
		_, num, _ := strings.Cut(p.Spec, "/")
		number, _ = strconv.Atoi(num)
	}
	info := &readmodel.GitHubProjectInfo{
		Spec: p.Spec, Owner: owner, Number: number, URL: GitHubProjectURL(p), Closed: p.Closed, Missing: p.Missing,
		Items: p.Items, OpenItems: p.OpenItems, Hidden: p.Hidden, FetchedAt: p.FetchedAt, CompleteAt: p.CompleteAt,
		CanUpdate: p.Missing == "" && p.CanUpdate,
	}
	if withFields {
		info.Fields = []readmodel.GitHubFieldInfo{}
		for _, f := range p.Fields {
			fi := readmodel.GitHubFieldInfo{Name: f.Name, Type: f.Type}
			for _, o := range f.Options {
				fi.Options = append(fi.Options, o.Name)
			}
			for _, it := range sortedIterations(f.Iterations) {
				fi.Options = append(fi.Options, it.Title)
			}
			info.Fields = append(info.Fields, fi)
		}
	}
	return readmodel.ProjectView{
		GID: p.ID, Name: name, Archived: p.Closed, PermalinkURL: info.URL, Sections: []readmodel.SectionView{},
		Place: gid.PlaceGitHub, OpenTasks: p.OpenItems, GitHub: info,
	}
}

// GitHubProject is GitHub Project g ("gh:PVT_…") of the settings with its fields
// (get_project, `project show`): readmodel.ErrNotFound when it is not kept.
func (q Query) GitHubProject(ctx context.Context, g string) (readmodel.ProjectView, error) {
	p, err := q.githubProjectRow(ctx, g)
	if err != nil {
		return readmodel.ProjectView{}, err
	}
	return githubProjectView(p, true), nil
}

func (q Query) githubProjectRow(ctx context.Context, g string) (readmodel.GitHubProjectRow, error) {
	specs := q.githubSpecs()
	if len(specs) == 0 {
		return readmodel.GitHubProjectRow{}, fmt.Errorf("GitHub project %s: %w", g, readmodel.ErrNotFound)
	}
	rows, err := q.GitHub.GitHubProjectRows(ctx, specs)
	if err != nil {
		return readmodel.GitHubProjectRow{}, err
	}
	for _, p := range rows {
		if p.ID != "" && p.ID == g {
			return p, nil
		}
	}
	return readmodel.GitHubProjectRow{}, fmt.Errorf("GitHub project %s: %w", g, readmodel.ErrNotFound)
}

// resolveGitHubProject finds a GitHub Project of the settings by its id ("gh:PVT_…"), its
// "owner/number" (any case, leading zeros) or its title (exact, then a unique part, any
// case). One the settings have that was never fetched cannot be read yet (its reason).
func (q Query) resolveGitHubProject(ctx context.Context, arg string) (string, error) {
	arg = strings.TrimSpace(arg)
	specs := q.githubSpecs()
	notFound := fmt.Errorf("GitHub project %q: %w", arg, readmodel.ErrNotFound)
	if arg == "" || len(specs) == 0 {
		return "", notFound
	}
	rows, err := q.GitHub.GitHubProjectRows(ctx, specs)
	if err != nil {
		return "", err
	}
	spec := settings.NormalizeGitHubProject(arg)
	for _, p := range rows {
		if p.ID != "" && p.ID == arg {
			return p.ID, nil
		}
		if spec != "" && p.Spec == spec {
			if p.ID == "" {
				return "", i18n.Errorf(tProjectNotFetched, p.Spec, missingText(p.Missing), readmodel.ErrNotFound)
			}
			return p.ID, nil
		}
	}
	if isGitHubID(arg) || spec != "" {
		return "", notFound
	}
	for _, p := range rows {
		if p.ID != "" && p.Title == arg {
			return p.ID, nil
		}
	}
	low := strings.ToLower(arg)
	var ids, names []string
	for _, p := range rows {
		if p.ID != "" && strings.Contains(strings.ToLower(p.Title), low) {
			ids, names = append(ids, p.ID), append(names, p.Spec+" "+p.Title)
		}
	}
	switch len(ids) {
	case 0:
		return "", notFound
	case 1:
		return ids[0], nil
	}
	return "", fmt.Errorf("GitHub project %q matches %s: %w", arg, strings.Join(names, ", "), readmodel.ErrAmbiguous)
}

// missingText is why a project is not fetched, in words (an argument of i18n.Errorf,
// written in the language of whoever shows it).
func missingText(m string) textList {
	switch m {
	case ghmodel.MissingNotFound:
		return textList{tMissingNotFound}
	case ghmodel.MissingSSO:
		return textList{tMissingSSO}
	case ghmodel.MissingScope:
		return textList{tMissingScope}
	}
	return textList{tMissingNotSynced}
}

// GitHubItem reads item id ("gh:PVTI_…") of a project of the settings, from GitHub's cache
// only, with its details (GitHub.GitHubItemDetails; empty until fetched): ErrNotAnItem for
// another id, ErrItemNotKept for one not kept.
func (q Query) GitHubItem(ctx context.Context, id string) (readmodel.TaskSummary, error) {
	var out readmodel.TaskSummary
	if !IsGitHubItemID(id) {
		return out, ErrNotAnItem
	}
	specs := q.githubSpecs()
	if len(specs) == 0 {
		return out, ErrItemNotKept
	}
	r, err := q.GitHub.GitHubItemRow(ctx, specs, id)
	if errors.Is(err, readmodel.ErrNotFound) {
		return out, ErrItemNotKept
	}
	if err != nil {
		return out, err
	}
	v, err := q.githubView(ctx, specs)
	if err != nil {
		return out, err
	}
	p, ok := v.projects[r.ProjectID]
	if !ok {
		return out, ErrItemNotKept
	}
	out = v.summary(r, p)
	out.GitHub.Fields = fieldChoices(p.Fields, out.GitHub.Fields)
	canUpdate := p.Missing == "" && p.CanUpdate
	det := &readmodel.GitHubItemDetails{DetailsFetchedAt: r.DetailsFetchedAt, CanUpdate: &canUpdate}
	if d := r.Details; d != nil {
		det.Body, det.CommentsTotal, det.CommentsOmitted = outbox.WithoutGitHubMarker(d.Body), d.CommentsTotal, d.Omitted
		for _, c := range d.Comments {
			c.Body = outbox.WithoutGitHubMarker(c.Body) // (one sent from here: GitHub does not show it either)
			c.External = v.external(c.Author, c.AuthorAssociation, r.Item.Repo, p, false)
			det.Comments = append(det.Comments, c)
		}
		for _, l := range d.LinkedPulls {
			det.LinkedPulls = append(det.LinkedPulls, readmodel.GitHubLinkedPull{
				ID: l.ID, Repo: l.Repo, Number: l.Number, Title: l.Title, State: l.State, URL: githubURL(l.Repo, "pull", l.Number)})
		}
	}
	out.GitHub.GitHubItemDetails = det
	return out, nil
}

// sortedIterations are its iterations by their start (then title).
func sortedIterations(its []ghmodel.Iteration) []ghmodel.Iteration {
	out := slices.Clone(its)
	slices.SortStableFunc(out, func(a, b ghmodel.Iteration) int {
		return cmp.Or(strings.Compare(a.Start, b.Start), strings.Compare(a.Title, b.Title))
	})
	return out
}
