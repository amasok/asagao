package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Attack tests of redact (#169): a name or gid of a person must not be left anywhere.

// noLeak fails when any of leaks is in s.
func noLeak(t *testing.T, what, s string, leaks ...string) {
	t.Helper()
	for _, l := range leaks {
		if strings.Contains(s, l) {
			t.Errorf("%s: %q left in\n%s", what, l, s)
		}
	}
}

var redactLeaks = []string{"Other-Person", "Third-Person", "u2", "u3", "gid-people"}

// redactSeed is seed with people: u2 (Other-Person) and u3 (Third-Person) on tasks, subtasks,
// followers, stories and a people custom field.
func redactSeed(t *testing.T) *store.Store {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	o2, o3 := asana.Ref{GID: "u2", Name: "Other-Person"}, asana.Ref{GID: "u3", Name: "Third-Person"}
	people := asana.CustomField{GID: "cfp", Name: "Owner", ResourceSubtype: "people", PeopleValue: []asana.Ref{{GID: "gid-people", Name: "Other-Person"}, o3}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: asana.CustomField{GID: "cfp", Name: "Owner", ResourceSubtype: "people"}}}))
	in := []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "pa", Name: "親", Assignee: &o2, Followers: []asana.Ref{o2, o3}, Workspace: ref("w1"), Memberships: in, CustomFields: []asana.CustomField{people}},
		{GID: "pb", Name: "子", Assignee: &o3, Followers: []asana.Ref{o3}, Workspace: ref("w1"), Parent: ref("pa")},
		{GID: "pc", Name: "孫", Assignee: &o2, Workspace: ref("w1"), Parent: ref("pb")},
	}))
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	must(st.ReplaceStories(ctx, "pa", []asana.Story{
		{GID: "c1", Type: "comment", ResourceSubtype: "comment_added", Text: "確認", CreatedBy: &o2, CreatedAt: at},
		{GID: "a1", Type: "system", ResourceSubtype: "assigned", Text: "Other-Person assigned to Third-Person", CreatedBy: &o3, CreatedAt: at},
	}, at))
	return st
}

// include_subtasks: every row of the tree, subtasks and their subtasks included.
func TestRedactAttackIncludeSubtasks(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(redactSeed(t))})
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "include_subtasks": true, "redact": true}, &out)
	b, _ := json.Marshal(out)
	noLeak(t, "include_subtasks", string(b), redactLeaks...)
	var n int
	for _, task := range out.Tasks {
		if task.GID == "pb" || task.GID == "pc" {
			n++
			if task.Assignee == nil || task.Assignee.GID != "" || task.Assignee.Name != readmodel.RoleAssignee {
				t.Errorf("%s assignee %+v", task.GID, task.Assignee)
			}
		}
	}
	if n != 2 {
		t.Errorf("subtask rows: %d in %s", n, b)
	}
}

// group_by section and by a field: the tasks inside the groups.
func TestRedactAttackGroups(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(redactSeed(t))})
	var out TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "group_by": "section", "redact": true}, &out)
	b, _ := json.Marshal(out)
	if len(out.Groups) == 0 {
		t.Fatalf("no groups: %s", b)
	}
	noLeak(t, "group_by section", string(b), redactLeaks...)
	// the grouping by assignee is refused, also in other spellings
	for _, g := range []string{"assignee", "Assignee", " assignee"} {
		res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "group_by": g, "redact": true}, nil)
		if !res.IsError {
			var o TasksOutput
			b, _ := json.Marshal(res.StructuredContent)
			_ = json.Unmarshal(b, &o)
			t.Errorf("group_by %q with redact not refused: %s", g, b)
		}
	}
}

// get_task: every field, the people custom field, subtasks, followers, stories.
func TestRedactAttackGetTaskFields(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(redactSeed(t))})
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "pa", "offline": true, "redact": true, "include_activity": true}, &got)
	b, _ := json.Marshal(got)
	noLeak(t, "get_task", string(b), redactLeaks...)
	for _, want := range []string{readmodel.RoleFollower, readmodel.RoleWriter, readmodel.RoleAssignee} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q missing: %s", want, b)
		}
	}
	if len(got.Activity) == 0 {
		t.Errorf("no activity: %s", b)
	}
	for _, a := range got.Activity {
		if a.Text != "" || a.Author != readmodel.RoleWriter {
			t.Errorf("activity not redacted: %+v", a)
		}
	}
	// the redaction must not write through to the cache: the next call without redact has the names
	var plain GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "pa", "offline": true}, &plain)
	if plain.Task.Assignee.Name != "Other-Person" || plain.Task.Assignee.GID != "u2" {
		t.Errorf("plain after redact: %+v", plain.Task.Assignee)
	}
	pb, _ := json.Marshal(plain)
	if !strings.Contains(string(pb), "Third-Person") {
		t.Errorf("redact changed what is stored or cached: %s", pb)
	}
	// the same call twice: stable
	var again GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "pa", "offline": true, "redact": true, "include_activity": true}, &again)
	ab, _ := json.Marshal(again)
	if string(ab) != string(b) {
		t.Errorf("redact is not stable:\n%s\n%s", b, ab)
	}
}

// out: the file is redacted too, and the reply has no name.
func TestRedactAttackOutFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(redactSeed(t)), OutDir: d})
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var lo TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "redact": true, "out": "l.json"}, &lo)
	f := read(lo.Path)
	noLeak(t, "list out file", f, redactLeaks...)
	if !strings.Contains(f, readmodel.RoleAssignee) {
		t.Errorf("list out file: %s", f)
	}
	var lg TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "include_subtasks": true, "redact": true, "out": "t.json"}, &lg)
	noLeak(t, "tree out file", read(lg.Path), redactLeaks...)
	var lgr TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "group_by": "section", "redact": true, "out": "g.json"}, &lgr)
	noLeak(t, "grouped out file", read(lgr.Path), redactLeaks...)
	var go1 GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "pa", "offline": true, "redact": true, "out": "d.json"}, &go1)
	rb, _ := json.Marshal(go1)
	noLeak(t, "get_task reply", string(rb), redactLeaks...)
	f = read(go1.Path)
	noLeak(t, "get_task out file", f, redactLeaks...)
	if !strings.Contains(f, readmodel.RoleWriter) {
		t.Errorf("get_task out file: %s", f)
	}
	// without redact the file keeps the names
	var np GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "pa", "offline": true, "out": "p.json"}, &np)
	if !strings.Contains(read(np.Path), "Other-Person") {
		t.Errorf("plain out file lost the names")
	}
}

// Before the first sync nobody is "me": no crash, and everyone gets another role's word.
func TestRedactAttackNoMeYet(t *testing.T) {
	st := openNewStore(t, filepath.Join(t.TempDir(), "store.db"))
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	o2 := asana.Ref{GID: "u2", Name: "Other-Person"}
	if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "新居"}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectTaskState(ctx, "p1", readmodel.TasksAll); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "誰かの", Assignee: &o2, Followers: []asana.Ref{o2}, Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1")}}},
		{GID: "t2", Name: "担当なし", Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1")}}},
		{GID: "t3", Name: "gid が空", Assignee: &asana.Ref{Name: "Nameless"}, Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1")}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(ctx, "t1", []asana.Story{{GID: "c", Type: "comment", Text: "x", CreatedBy: &o2, CreatedAt: testNow}}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "新居", "assignee": "any", "redact": true}, &list)
	b, _ := json.Marshal(list)
	noLeak(t, "no me: list", string(b), "Other-Person", "u2", "Nameless", readmodel.RoleMe)
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true, "redact": true}, &got)
	b, _ = json.Marshal(got)
	noLeak(t, "no me: get_task", string(b), "Other-Person", "u2", readmodel.RoleMe)
	if got.Task.Assignee.Name != readmodel.RoleAssignee || got.Comments[0].Author != readmodel.RoleWriter {
		t.Errorf("no me: %+v %+v", got.Task.Assignee, got.Comments)
	}
	var s SearchOutput
	mustCall(t, cs, "search_tasks", map[string]any{"query": "誰か", "redact": true}, &s)
	if len(s.Tasks) != 1 || s.Tasks[0].Assignee.Name != readmodel.RoleAssignee {
		t.Errorf("no me: search %+v", s.Tasks)
	}
}

// redact: false is the same as leaving it out, and keeps everything.
func TestRedactAttackFalseIsAsBefore(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(redactSeed(t))})
	raw := func(args map[string]any) string {
		res := call(t, cs, "get_task", args, nil)
		b, _ := json.Marshal(res.StructuredContent)
		return string(b)
	}
	a := raw(map[string]any{"gid": "pa", "offline": true, "include_activity": true})
	b := raw(map[string]any{"gid": "pa", "offline": true, "redact": false, "include_activity": true})
	if a != b || !strings.Contains(a, "Other-Person") || !strings.Contains(a, "Other-Person assigned to Third-Person") {
		t.Errorf("redact:false differs:\n%s\n%s", a, b)
	}
	lraw := func(args map[string]any) string {
		res := call(t, cs, "list_tasks", args, nil)
		b, _ := json.Marshal(res.StructuredContent)
		return string(b)
	}
	if x, y := lraw(map[string]any{"project": "新居", "assignee": "any", "group_by": "assignee"}), lraw(map[string]any{"project": "新居", "assignee": "any", "group_by": "assignee", "redact": false}); x != y {
		t.Errorf("group_by assignee redact:false differs")
	}
}

// Bodies and task names are kept as they are, even when they hold a person's name.
func TestRedactAttackKeepsTextAndNames(t *testing.T) {
	st := seed(t)
	ctx := context.Background()
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "n1", Name: "Other-Person に連絡", Notes: "Other-Person へ", HTMLNotes: "<body>Other-Person へ</body>",
		Assignee: &asana.Ref{GID: "u2", Name: "Other-Person"}, Workspace: ref("w1"), Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}}}}); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "n1", "offline": true, "redact": true}, &got)
	if got.Task.Name != "Other-Person に連絡" || !strings.Contains(got.DescriptionMarkdown, "Other-Person へ") {
		t.Errorf("text changed: %+v %q", got.Task, got.DescriptionMarkdown)
	}
	if got.Task.Assignee.GID != "" || got.Task.Assignee.Name == "Other-Person" {
		t.Errorf("assignee: %+v", got.Task.Assignee)
	}
}

// Pull requests linked to an Asana task: author, reviewers and the people asked.
func TestRedactAttackPullRequests(t *testing.T) {
	st := reviewsSeed(t)
	ctx := context.Background()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1, Title: "直す", State: "open",
		Author: "login-author", AuthorAssociation: "NONE", HeadRef: "carol-branch/fix", Requests: []ghmodel.Request{{Login: "login-asked"}, {Team: "org/team-kept"}},
		Reviews: []ghmodel.Review{{Author: "login-reviewer", State: "approved"}}, UpdatedAt: testNow},
		Refs: []readmodel.PullRef{{TaskGID: prTask}}}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st)})
	var plain GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": prTask, "offline": true}, &plain)
	pb, _ := json.Marshal(plain.PullRequests)
	if !strings.Contains(string(pb), "login-author") || !strings.Contains(string(pb), "carol-branch") {
		t.Fatalf("seed has no author or branch: %s", pb)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": prTask, "offline": true, "redact": true}, &got)
	b, _ := json.Marshal(got)
	noLeak(t, "pull_requests", string(b), "login-", "stranger", "carol", "bob")
	if !strings.Contains(string(b), "org/team-kept") {
		t.Errorf("the team asked was changed: %s", b)
	}
}

// GitHub Projects: list_tasks where github, get_task of gh: with details and comments.
func TestRedactAttackGitHubItems(t *testing.T) {
	s, st := projectsServer(t, &ghProvider{})
	ctx := context.Background()
	gen, err := st.LoginGitHub(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", ghmodel.ItemDetails{Body: "本文 mallory", CommentsTotal: 2,
		Comments: []ghmodel.Comment{{Author: "mallory", AuthorAssociation: "NONE", Body: "コメント", CreatedAt: testNow},
			{Author: "me", Body: "返事", CreatedAt: testNow}}}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, s)
	var plain TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1"}, &plain)
	pb, _ := json.Marshal(plain)
	if !strings.Contains(string(pb), `"author":"mallory"`) || !strings.Contains(string(pb), `"owner":"amasok"`) {
		t.Fatalf("seed: %s", pb)
	}
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "redact": true}, &list)
	b, _ := json.Marshal(list)
	noLeak(t, "github list", string(b), `"owner":"amasok"`, `"author":"mallory"`, `"author":"amasok"`, `"assignees":["me"]`, `"u_me"`)
	for _, task := range list.Tasks {
		if g := task.GitHub; g != nil {
			if g.Author != "" && g.Author != readmodel.RoleAuthor {
				t.Errorf("%s author %q", task.GID, g.Author)
			}
			for _, a := range g.Assignees {
				if a != readmodel.RoleAssignee {
					t.Errorf("%s assignee %q", task.GID, a)
				}
			}
		}
	}
	// grouped (a GitHub field)
	var grouped TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "github", "project": "amasok/1", "group_by": "Status", "redact": true}, &grouped)
	b, _ = json.Marshal(grouped)
	noLeak(t, "github grouped", string(b), `"author":"mallory"`, `"author":"amasok"`, `"assignees":["me"]`)

	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true, "redact": true}, &got)
	b, _ = json.Marshal(got)
	noLeak(t, "github get_task", string(b), `"owner":"amasok"`, `"author":"mallory"`, `"author":"amasok"`, `"author":"me"`, `"assignees":["me"]`)
	if got.Task.GitHub == nil || len(got.Task.GitHub.Comments) != 2 {
		t.Fatalf("details: %+v", got.Task.GitHub)
	}
	if !strings.Contains(string(b), "本文 mallory") || !strings.Contains(string(b), "コメント") {
		t.Errorf("the bodies changed: %s", b)
	}
	// in a file
	dir := filepath.Join(t.TempDir(), "out")
	_ = os.Mkdir(dir, 0o700)
	d, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.OutDir = d
	cs2 := connect(t, s)
	var fo GetTaskOutput
	mustCall(t, cs2, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true, "redact": true, "out": "g.json"}, &fo)
	fb, err := os.ReadFile(fo.Path)
	if err != nil {
		t.Fatal(err)
	}
	noLeak(t, "github out file", string(fb), `"author":"mallory"`, `"author":"amasok"`, `"author":"me"`, `"assignees":["me"]`)
	// the search too
	var found SearchOutput
	mustCall(t, cs, "search_tasks", map[string]any{"query": "Projects", "where": "github", "redact": true}, &found)
	b, _ = json.Marshal(found)
	noLeak(t, "github search", string(b), `"author":"mallory"`, `"author":"amasok"`, `"assignees":["me"]`)
}

// A local-only (desk:) task sent to Asana: get_task of the old gid reads the Asana task it
// became, redacted; the not-yet-sent local task keeps nothing of a person either.
func TestRedactAttackMovedTo(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAs(t, s, "test")
	var top, w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "家具を選ぶ", "local_only": true}, &top)
	mustCall(t, cs, "add_comment", map[string]any{"gid": top.TaskGID, "text": "メモ"}, &w)

	var before GetTaskOutput // still local: nothing of a person
	mustCall(t, cs, "get_task", map[string]any{"gid": top.TaskGID, "offline": true, "redact": true}, &before)
	b, _ := json.Marshal(before)
	noLeak(t, "desk", string(b), "Other-Person", "u2")

	var sent SendToAsanaOutput
	mustCall(t, cs, "send_to_asana", map[string]any{"gid": top.TaskGID, "project": "新居"}, &sent)
	o2 := asana.Ref{GID: "u2", Name: "Other-Person"}
	ctx := context.Background()
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: sent.TaskGID, Name: "家具を選ぶ", Assignee: &o2, Followers: []asana.Ref{o2},
		Workspace: &asana.Ref{GID: "w1"}, Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}}}}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := st.ReplaceStories(ctx, sent.TaskGID, []asana.Story{
		{GID: "mc1", Type: "comment", Text: "どうも", CreatedBy: &o2, CreatedAt: at},
		{GID: "ma1", Type: "system", Text: "Other-Person assigned to you", CreatedBy: &o2, CreatedAt: at}}, at); err != nil {
		t.Fatal(err)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": top.TaskGID, "offline": true, "redact": true}, &got)
	if got.MovedTo != sent.TaskGID {
		t.Fatalf("moved_to = %q, want %q", got.MovedTo, sent.TaskGID)
	}
	b, _ = json.Marshal(got)
	noLeak(t, "moved_to", string(b), "Other-Person", "u2")
	if got.Task == nil || got.Task.Assignee == nil || got.Task.Assignee.Name != readmodel.RoleAssignee {
		t.Errorf("moved_to task: %+v", got.Task)
	}
	var plain GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": top.TaskGID, "offline": true}, &plain)
	pb, _ := json.Marshal(plain)
	if !strings.Contains(string(pb), "Other-Person") {
		t.Errorf("without redact the names are gone: %s", pb)
	}
}
