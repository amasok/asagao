package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// projectsSeed is seed with two GitHub Projects synced: amasok/1 (titled as the Asana
// project p1, with a Status and a due date field) and amasok/2. The viewer is "me".
// amasok/1's items:
//   - PVTI_1: amasok/asagao#142, mine, Todo, due 11-15, control characters in its title
//   - PVTI_2: other/lib#7, a pull request by the OWNER of other/lib (external here)
//   - PVTI_3: a draft
//   - PVTI_4: amasok/asagao#1, closed
func projectsSeed(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st := seed(t)
	// a tag the cache has: an unknown one is an error, not a filter (#237)
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "g9", Name: "日用品"}}); err != nil {
		t.Fatal(err)
	}
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status := ghmodel.ProjectField{ID: "F_S", Name: "Status", Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O_T", Name: "Todo", Color: "GREEN"}, {ID: "O_D", Name: "Done", Color: "PURPLE"}}}
	due := ghmodel.ProjectField{ID: "F_D", Name: " Due date ", Type: ghmodel.FieldDate}
	p1 := &ghmodel.Project{Spec: "amasok/1", ID: "PVT_1", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 1,
		Title: "[家族]新居プロジェクト", UpdatedAt: testNow, Fields: []ghmodel.ProjectField{status, due}, CanUpdate: true}
	p2 := &ghmodel.Project{Spec: "amasok/2", ID: "PVT_2", Owner: "amasok", OwnerKind: ghmodel.OwnerUser, Number: 2, Title: "別の Project", UpdatedAt: testNow}
	todo := map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}}
	items := []ghmodel.ProjectItem{
		{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 142, Title: "Projects を読む\x1b[31m",
			State: "open", Author: "amasok", AuthorAssociation: "OWNER", Assignees: []string{"me"}, Labels: []ghmodel.Label{{Name: "enhancement"}},
			Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O_T"}, "F_D": {Date: "2026-11-15"}}, UpdatedAt: testNow},
		{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "PR_7", Repo: "other/lib", Number: 7, Title: "外の PR",
			State: "open", Author: "mallory", AuthorAssociation: "OWNER", Values: todo, UpdatedAt: testNow.Add(-time.Hour)},
		{ID: "PVTI_3", Type: ghmodel.ItemDraft, ContentID: "DI_3", Title: "下書き", Author: "mallory", Values: todo, UpdatedAt: testNow.Add(-2 * time.Hour)},
		{ID: "PVTI_4", Type: ghmodel.ItemIssue, ContentID: "I_4", Repo: "amasok/asagao", Number: 1, Title: "閉じた Issue",
			State: "closed", Author: "amasok", AuthorAssociation: "OWNER", UpdatedAt: testNow.Add(-3 * time.Hour)},
	}
	w1 := readmodel.GitHubProjectWrite{Spec: "amasok/1", Project: p1, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true}
	for i, it := range items {
		w1.Items = append(w1.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
	}
	w2 := readmodel.GitHubProjectWrite{Spec: "amasok/2", Project: p2, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true,
		Items: []readmodel.GitHubItemWrite{{Item: ghmodel.ProjectItem{ID: "PVTI_9", Type: ghmodel.ItemIssue, ContentID: "I_9", Repo: "amasok/asagao",
			Number: 9, Title: "外した Project の Item", State: "open", Author: "amasok", AuthorAssociation: "OWNER", UpdatedAt: testNow}}}}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{
		Specs: []string{"amasok/1", "amasok/2"}, Projects: []readmodel.GitHubProjectWrite{w1, w2}}}, testNow); err != nil {
		t.Fatal(err)
	}
	return st
}

// projectsServer is a server over projectsSeed whose settings sync amasok/1 only (amasok/2
// was taken out of them, not yet synced since), GitHub's provider gh.
func projectsServer(t *testing.T, gh *ghProvider) (*Server, *store.Store) {
	st := projectsSeed(t)
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope([]string{"amasok/1"}, []string{"amasok/asagao"}, nil))
	return &Server{app: uc.ForAgents(), Remote: withGitHub(gh), Now: func() time.Time { return testNow }}, st
}

// fresh empties *p before a call decodes into it: decoding into a used slice keeps the
// fields of its elements the answer leaves out (a github key of the call before).
func fresh[T any](p *T) *T {
	var zero T
	*p = zero
	return p
}

func gids(ts []readmodel.TaskSummary) []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.GID)
	}
	return out
}

// list_tasks keeps its default (Asana, mine); where github lists the items of the settings'
// Projects only, as asagao made them: no control character, asagao's URL, external for the
// OWNER of another's repository, the due date from the Due date field.
func TestListTasksGitHubItems(t *testing.T) {
	gh := &ghProvider{}
	s, _ := projectsServer(t, gh)
	cs := connect(t, s)

	var def TasksOutput
	call(t, cs, "list_tasks", map[string]any{}, &def)
	for _, tk := range def.Tasks {
		if tk.GitHub != nil || strings.HasPrefix(tk.GID, "gh:") {
			t.Errorf("the default lists a GitHub item: %+v", tk)
		}
	}
	var raw map[string]any
	call(t, cs, "list_tasks", map[string]any{}, &raw)
	if b, _ := json.Marshal(raw); strings.Contains(string(b), `"github"`) {
		t.Errorf("the default output has a github key: %s", b)
	}

	var out TasksOutput
	res := call(t, cs, "list_tasks", map[string]any{"where": "github", "completion": "all"}, fresh(&out))
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	got := strings.Join(gids(out.Tasks), ",")
	if got != "gh:PVTI_1,gh:PVTI_2,gh:PVTI_3,gh:PVTI_4" {
		t.Fatalf("items %s (amasok/2 is out of the settings)", got)
	}
	i1, i2, i3 := out.Tasks[0], out.Tasks[1], out.Tasks[2]
	if strings.ContainsAny(i1.Name, "\x1b") || i1.PermalinkURL != "https://github.com/amasok/asagao/issues/142" || i1.DueOn != "2026-11-15" ||
		i1.GitHub == nil || i1.GitHub.External || i1.GitHub.Project.ID != "gh:PVT_1" {
		t.Errorf("item 1 %+v %+v", i1, i1.GitHub)
	}
	if i2.GitHub == nil || !i2.GitHub.External || i2.PermalinkURL != "https://github.com/other/lib/pull/7" {
		t.Errorf("item 2 (the OWNER of another's repository is external) %+v %+v", i2, i2.GitHub)
	}
	if i3.GitHub == nil || i3.GitHub.External || i3.PermalinkURL != "https://github.com/users/amasok/projects/1" {
		t.Errorf("item 3 (a draft is nobody's outside) %+v %+v", i3, i3.GitHub)
	}
	if gh.details != 0 || gh.pulls != 0 {
		t.Errorf("list_tasks asked GitHub %d/%d", gh.details, gh.pulls)
	}

	// open only, due before 11-20: the one with the due date
	call(t, cs, "list_tasks", map[string]any{"where": "github", "due_before": "2026-11-20"}, fresh(&out))
	if strings.Join(gids(out.Tasks), ",") != "gh:PVTI_1" {
		t.Errorf("due_before: %v", gids(out.Tasks))
	}
	// mine: the viewer among the assignees
	call(t, cs, "list_tasks", map[string]any{"where": "github", "assignee": "me"}, fresh(&out))
	if strings.Join(gids(out.Tasks), ",") != "gh:PVTI_1" {
		t.Errorf("assignee me: %v", gids(out.Tasks))
	}
}

// A filter items cannot take leaves them out, with a note; the Asana tasks stay.
func TestListTasksGitHubUnappliedFilter(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	cs := connectEn(t, s)
	var out TasksOutput
	call(t, cs, "list_tasks", map[string]any{"where": "all", "tag": "日用品", "assignee": "any"}, fresh(&out))
	for _, tk := range out.Tasks {
		if tk.GitHub != nil {
			t.Errorf("a tag filter listed an item: %s", tk.GID)
		}
	}
	if !strings.Contains(out.Note, "tag filter cannot apply") {
		t.Errorf("note %q", out.Note)
	}
	call(t, cs, "list_tasks", map[string]any{"where": "github", "assignee": "u2"}, fresh(&out))
	if len(out.Tasks) != 0 || !strings.Contains(out.Note, "assignee") {
		t.Errorf("another's assignee: %v, %q", gids(out.Tasks), out.Note)
	}
}

// project names GitHub's Project by owner/number or id; where asana never finds it; a name
// of both places is Asana's under where all.
func TestListTasksGitHubProjectArgument(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	cs := connect(t, s)
	var out TasksOutput
	res := call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "completion": "all"}, fresh(&out))
	if msg := toolError(res); msg != "" || len(out.Tasks) != 4 {
		t.Fatalf("owner/number: %q %v", msg, gids(out.Tasks))
	}
	res = call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "gh:PVT_1"}, fresh(&out))
	if msg := toolError(res); msg != "" || len(out.Tasks) != 3 {
		t.Errorf("by id: %q %v", msg, gids(out.Tasks))
	}
	res = call(t, cs, "list_tasks", map[string]any{"project": "amasok/1"}, fresh(&out))
	if msg := toolError(res); msg == "" {
		for _, tk := range out.Tasks {
			if tk.GitHub != nil {
				t.Errorf("where asana resolved to GitHub: %s", tk.GID)
			}
		}
	}
	res = call(t, cs, "list_tasks", map[string]any{"where": "asana", "project": "gh:PVT_1"}, fresh(&out))
	if msg := toolError(res); msg == "" {
		t.Errorf("where asana took a GitHub Project: %v", gids(out.Tasks))
	}
	// the same name: Asana's
	res = call(t, cs, "list_tasks", map[string]any{"where": "all", "project": "[家族]新居プロジェクト", "assignee": "any"}, fresh(&out))
	if msg := toolError(res); msg != "" || len(out.Tasks) == 0 {
		t.Fatalf("same name: %q", msg)
	}
	for _, tk := range out.Tasks {
		if tk.GitHub != nil {
			t.Errorf("the same name resolved to GitHub: %s", tk.GID)
		}
	}
	// a Project out of the settings is no Project
	if msg := toolError(call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/2"}, fresh(&out))); msg == "" && len(out.Tasks) > 0 {
		t.Errorf("amasok/2 (out of the settings) listed %v", gids(out.Tasks))
	}
	// group_by a single select field
	var g TasksOutput
	res = call(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "group_by": "Status"}, &g)
	if msg := toolError(res); msg != "" || len(g.Groups) == 0 || g.Groups[0].Name != "Todo" || len(g.Groups[0].Tasks) != 3 {
		t.Errorf("group_by Status: %q %+v", msg, g.Groups)
	}
}

// search_tasks's default finds items by title and repo#number; remote search never asks
// GitHub; the out-of-settings Project's items are not found.
func TestSearchTasksGitHubItems(t *testing.T) {
	gh := &ghProvider{}
	s, _ := projectsServer(t, gh)
	cs := connect(t, s)
	var out TasksOutput
	if msg := toolError(call(t, cs, "search_tasks", map[string]any{"query": "projects"}, fresh(&out))); msg != "" {
		t.Fatal(msg)
	}
	if strings.Join(gids(out.Tasks), ",") != "gh:PVTI_1" {
		t.Errorf("by title: %v", gids(out.Tasks))
	}
	call(t, cs, "search_tasks", map[string]any{"query": "other/lib#7"}, fresh(&out))
	if strings.Join(gids(out.Tasks), ",") != "gh:PVTI_2" {
		t.Errorf("by repo#number: %v", gids(out.Tasks))
	}
	call(t, cs, "search_tasks", map[string]any{"query": "外した"}, fresh(&out))
	if len(out.Tasks) != 0 {
		t.Errorf("an item of a Project out of the settings: %v", gids(out.Tasks))
	}
	call(t, cs, "search_tasks", map[string]any{"query": "projects", "where": "asana"}, fresh(&out))
	if len(out.Tasks) != 0 {
		t.Errorf("where asana found %v", gids(out.Tasks))
	}
	if gh.details != 0 || gh.pulls != 0 {
		t.Errorf("search asked GitHub %d/%d", gh.details, gh.pulls)
	}
}

// get_task reads an item kept from the cache, fetching its details when stale; one not
// kept, or a gh: id that is no item, is refused without asking GitHub.
func TestGetTaskGitHubItem(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	cs := connect(t, s)
	for _, id := range []string{"gh:PVTI_nope", "gh:PVTI_9"} {
		if msg := toolError(call(t, cs, "get_task", map[string]any{"gid": id}, nil)); !strings.Contains(msg, "asagao が取っていません") {
			t.Errorf("%s: %q", id, msg)
		}
	}
	for _, id := range []string{"gh:PR_1", "gh:PVT_1"} {
		if msg := toolError(call(t, cs, "get_task", map[string]any{"gid": id}, nil)); msg == "" {
			t.Errorf("%s: no error", id)
		}
	}
	if gh.details != 0 {
		t.Fatalf("GitHub asked %d times for what is not kept", gh.details)
	}

	// offline: the cache, nothing fetched
	var out GetTaskOutput
	if msg := toolError(call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true}, fresh(&out))); msg != "" {
		t.Fatal(msg)
	}
	if gh.details != 0 || out.Task == nil || out.Task.GitHub == nil || strings.ContainsAny(out.Task.Name, "\x1b") {
		t.Fatalf("offline: %d fetches, %+v", gh.details, out.Task)
	}
	// online and never fetched: fetched once
	call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_1"}, fresh(&out))
	if gh.details != 1 {
		t.Errorf("online, stale: %d fetches", gh.details)
	}
	// details fetched just now are not fetched again
	ctx := context.Background()
	gen, _ := st.GitHubGeneration(ctx)
	if err := st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", ghmodel.ItemDetails{Body: "本文\x1b]0;x\x07", CommentsTotal: 1,
		Comments: []ghmodel.Comment{{Author: "mallory", AuthorAssociation: "NONE", Body: "外の\x1b[2Jコメント", CreatedAt: testNow}}}, testNow); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_1"}, &raw)
	if gh.details != 1 {
		t.Errorf("fresh details fetched again: %d", gh.details)
	}
	b, _ := json.Marshal(raw)
	if strings.ContainsAny(string(b), "\x1b\x07") || !strings.Contains(string(b), "本文") || !strings.Contains(string(b), `"external":true`) {
		t.Errorf("details %s", b)
	}
}

// get_task fetches at most 60 items' details an hour; the 61st reads the cache, with a note.
func TestGetTaskGitHubItemFetchBudget(t *testing.T) {
	gh := &ghProvider{}
	s, _ := projectsServer(t, gh)
	cs := connect(t, s)
	for range itemFetchesPerHour {
		call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_2"}, nil)
	}
	if gh.details != itemFetchesPerHour {
		t.Fatalf("%d fetches", gh.details)
	}
	var out GetTaskOutput
	call(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_2"}, fresh(&out))
	if gh.details != itemFetchesPerHour || !strings.Contains(out.Note, "1 時間に取れる回数を超えた") {
		t.Errorf("the 61st: %d fetches, note %q", gh.details, out.Note)
	}
}

// No write tool writes a GitHub item or Project, here or in any outbox.
func TestWritesRefuseGitHub(t *testing.T) {
	gh := &ghProvider{}
	s, st := projectsServer(t, gh)
	cs := connect(t, s)
	ctx := context.Background()
	before, _ := st.ListOps(ctx)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"update_task", map[string]any{"gid": "gh:PVTI_1", "completed": true}},
		{"add_comment", map[string]any{"gid": "gh:PVTI_1", "text": "x"}},
		{"move_task", map[string]any{"gid": "gh:PVTI_1", "section": "家具"}},
		{"create_task", map[string]any{"name": "x", "project": "gh:PVT_1"}},
		{"create_task", map[string]any{"name": "x", "project": "amasok/1"}},
		{"update_project", map[string]any{"project": "gh:PVT_1", "name": "x"}},
		{"delete_task", map[string]any{"gid": "gh:PVTI_1"}},
	} {
		if msg := toolError(call(t, cs, c.tool, c.args, nil)); msg == "" {
			t.Errorf("%s %v: no error", c.tool, c.args)
		}
	}
	after, _ := st.ListOps(ctx)
	if len(after) != len(before) {
		t.Errorf("the outbox went from %d to %d", len(before), len(after))
	}
	if gh.details != 0 || gh.pulls != 0 {
		t.Errorf("GitHub asked %d/%d", gh.details, gh.pulls)
	}
}

// get_project of a GitHub Project and copy_to_local of an item never connect to Asana.
func TestGitHubReadsNeverConnectToAsana(t *testing.T) {
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "GHだけの名前"),
		Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}})
	for _, p := range []string{"amasok/3", "gh:PVT_3", "GHだけの名前"} {
		if _, msg := a.raw(t, "get_project", map[string]any{"project": p, "include_available_fields": true}); msg != "" {
			t.Errorf("get_project %s: %s", p, msg)
		}
	}
	if _, msg := a.raw(t, "copy_to_local", map[string]any{"gid": "gh:PVTI_1"}); msg == "" {
		t.Error("copy_to_local copied an item")
	}
	if n := a.connects.Load(); n != 0 {
		t.Errorf("Asana was connected to %d times", n)
	}
}

// list_projects lists the settings' Projects last; get_project reads one from the cache.
func TestProjectsGitHub(t *testing.T) {
	s, _ := projectsServer(t, &ghProvider{})
	cs := connect(t, s)
	var out ProjectsOutput
	call(t, cs, "list_projects", map[string]any{}, fresh(&out))
	if len(out.Projects) == 0 {
		t.Fatal("no projects")
	}
	last := out.Projects[len(out.Projects)-1]
	if last.GID != "gh:PVT_1" || last.GitHub == nil || last.GitHub.URL != "https://github.com/users/amasok/projects/1" || last.GitHub.Items != 4 || last.GitHub.OpenItems != 3 {
		t.Errorf("last %+v %+v", last, last.GitHub)
	}
	for _, p := range out.Projects {
		if p.GID == "gh:PVT_2" {
			t.Error("a Project out of the settings is listed")
		}
	}
	var raw map[string]any
	res := call(t, cs, "get_project", map[string]any{"project": "amasok/1"}, &raw)
	if msg := toolError(res); msg != "" {
		t.Fatal(msg)
	}
	if b, _ := json.Marshal(raw); !strings.Contains(string(b), `"Status"`) || !strings.Contains(string(b), "gh:PVT_1") {
		t.Errorf("get_project %s", b)
	}
	if note, _ := raw["note"].(string); !strings.Contains(note, "no brief") && !strings.Contains(note, "ブリーフはありません") {
		t.Errorf("get_project does not say why it has no brief: %q", note)
	}
}
