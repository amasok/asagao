package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// atkProj is a GitHub Project to put in the cache of an attack test.
type atkProj struct {
	P     *ghmodel.Project
	Items []ghmodel.ProjectItem
}

func atkProject(spec, id, title string, fields ...ghmodel.ProjectField) *ghmodel.Project {
	owner, _, _ := strings.Cut(spec, "/")
	return &ghmodel.Project{Spec: spec, ID: id, Owner: owner, OwnerKind: ghmodel.OwnerUser, Number: 3, Title: title, UpdatedAt: testNow, Fields: fields}
}

// atk is a server over seed (Asana's p1, t1..t3) with the Projects ps in GitHub's cache,
// of which the settings have specs, the repositories watched repos.
type atk struct {
	srv      *Server
	st       *store.Store
	gh       *ghProvider
	connects *atomic.Int32
	clock    *atomic.Int64
	cs       *mcp.ClientSession
}

func newAtk(t *testing.T, specs, repos []string, ps ...atkProj) *atk {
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
	var all []string
	var ws []readmodel.GitHubProjectWrite
	for _, p := range ps {
		all = append(all, p.P.Spec)
		w := readmodel.GitHubProjectWrite{Spec: p.P.Spec, Project: p.P, Round: true, Pass: "p", PassMark: "m", NewPass: true, Complete: true}
		for i, it := range p.Items {
			w.Items = append(w.Items, readmodel.GitHubItemWrite{Item: it, Position: i})
		}
		ws = append(ws, w)
	}
	state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format(time.RFC3339)}
	if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{State: state, Projects: &readmodel.GitHubProjectsSave{Specs: all, Projects: ws}}, testNow); err != nil {
		t.Fatal(err)
	}
	a := &atk{st: st, gh: &ghProvider{}, connects: &atomic.Int32{}, clock: &atomic.Int64{}}
	a.clock.Store(testNow.UnixNano())
	remote := app.NewRemote(app.RemoteConfig{
		GitHub:  func(context.Context) (app.Provider, error) { return a.gh, nil },
		Connect: func(context.Context) (app.AsanaPort, error) { a.connects.Add(1); return nil, errors.New("offline") },
	})
	uc := wire.UseCases(st).WithGitHubScope(app.NewGitHubScope(specs, repos, nil))
	a.srv = &Server{app: uc.ForAgents(), Remote: remote, Now: func() time.Time { return time.Unix(0, a.clock.Load()) }}
	ct, sv := mcp.NewInMemoryTransports()
	go func() { _ = a.srv.New(ctx).Run(ctx, sv) }()
	a.cs, err = mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.cs.Close() })
	return a
}

func (a *atk) advance(d time.Duration) { a.clock.Add(int64(d)) }

func issue(id, repo string, n int, author, assoc string) ghmodel.ProjectItem {
	return ghmodel.ProjectItem{ID: id, Type: ghmodel.ItemIssue, ContentID: "C_" + id, Repo: repo, Number: n, Title: "title " + id,
		State: "open", Author: author, AuthorAssociation: assoc, UpdatedAt: testNow}
}

// rawCall calls a tool and gives its structured output as generic JSON.
func (a *atk) raw(t *testing.T, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	var out map[string]any
	res := call(t, a.cs, tool, args, &out)
	return out, toolError(res)
}

// snapshot is everything a refused write could have changed.
func (a *atk) snapshot(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ops, _ := a.st.ListOps(ctx)
	ts, err := a.st.ListTasks(ctx, store.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	ps, _ := a.st.ListProjects(ctx, false)
	dp, _ := a.st.DeskProjects(ctx)
	rows, _ := a.st.GitHubItemRows(ctx, []string{"amasok/3", "amasok/1", "amasok/2"})
	return fmt.Sprintf("ops=%d tasks=%d projects=%d desk=%d items=%d", len(ops), len(ts), len(ps), len(dp), len(rows))
}

// walkStrings calls f with every string of a decoded JSON value and its key.
func walkStrings(v any, key string, f func(key, s string)) {
	switch x := v.(type) {
	case string:
		f(key, x)
	case []any:
		for _, e := range x {
			walkStrings(e, key, f)
		}
	case map[string]any:
		for k, e := range x {
			walkStrings(e, k, f)
		}
	}
}

// unsafeText reports a string that can drive a terminal or fake a line.
func unsafeText(s string, allowNewline bool) bool {
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			if !allowNewline {
				return true
			}
		case r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069:
			return true
		}
	}
	return false
}

// Item 1: no write tool of any kind takes a GitHub id or Project: nothing is written to the
// outbox, the desk or the cache, and neither Asana nor GitHub is asked.
func TestAttackEveryWriteRefusesGitHub(t *testing.T) {
	gh1 := atkProj{P: atkProject("amasok/3", "PVT_3", "GHだけの名前"), Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}}
	a := newAtk(t, []string{"amasok/3"}, nil, gh1)
	before := a.snapshot(t)
	projects := []string{"gh:PVT_3", "amasok/3", "AMASOK/03", "GHだけの名前", " gh:PVT_3 "}
	items := []string{"gh:PVTI_1", "gh:PVT_3", "gh:PR_1", "gh:"}
	type c struct {
		tool string
		args map[string]any
	}
	var cases []c
	for _, p := range projects {
		cases = append(cases,
			c{"create_task", map[string]any{"name": "x", "project": p}},
			c{"create_task", map[string]any{"name": "x", "project": p, "section": "Todo"}},
			c{"create_task", map[string]any{"name": "x", "project": p, "local_only": true}},
			c{"create_task_from_template", map[string]any{"project": p, "template": "x"}},
			c{"update_project", map[string]any{"project": p, "name": "x"}},
			c{"update_project", map[string]any{"project": p, "archived": true}},
			c{"update_project_brief", map[string]any{"project": p, "markdown": "x"}},
			c{"update_project_custom_fields", map[string]any{"project": p, "add": []any{"x"}}},
			c{"create_status_update", map[string]any{"project": p, "status": "on_track", "text": "x"}},
			c{"create_section", map[string]any{"project": p, "name": "x"}},
			c{"rename_section", map[string]any{"project": p, "section": "Todo", "name": "x"}},
			c{"delete_section", map[string]any{"project": p, "section": "Todo"}},
			c{"move_section", map[string]any{"project": p, "section": "Todo", "after": "Done"}},
			c{"duplicate_project", map[string]any{"project": p}},
			c{"delete_local_project", map[string]any{"project": p}},
			c{"update_task", map[string]any{"gid": "t1", "add_projects": []any{p}}},
			c{"update_task", map[string]any{"gid": "t1", "remove_projects": []any{p}}},
			c{"move_task", map[string]any{"gid": "t1", "project": p, "section": "Todo"}},
			c{"copy_to_local", map[string]any{"gid": "t1", "project": p}},
			c{"send_to_asana", map[string]any{"gid": "t1", "project": p}},
		)
	}
	for _, g := range items {
		cases = append(cases,
			c{"update_task", map[string]any{"gid": g, "name": "x"}},
			c{"update_task", map[string]any{"gid": g, "completed": true}},
			c{"update_task", map[string]any{"gid": "t1", "add_dependencies": []any{g}}},
			c{"update_task", map[string]any{"gid": "t1", "add_followers": []any{g}}},
			c{"add_comment", map[string]any{"gid": g, "text": "x"}},
			c{"move_task", map[string]any{"gid": g, "project": "p1"}},
			c{"move_task", map[string]any{"gid": g, "my_tasks": true, "section": "x"}},
			c{"set_parent", map[string]any{"gid": g, "parent": "t1"}},
			c{"set_parent", map[string]any{"gid": "t1", "parent": g}},
			c{"create_task", map[string]any{"name": "x", "parent": g}},
			c{"delete_task", map[string]any{"gid": g}},
			c{"duplicate_task", map[string]any{"gid": g}},
			c{"add_time_entry", map[string]any{"task": g, "duration": "1h"}},
			c{"upload_attachment", map[string]any{"task_gid": g, "path": "/nonexistent/x.txt"}},
			c{"link_pull_request", map[string]any{"task": g, "pull_request": "o/r#1"}},
			c{"unlink_pull_request", map[string]any{"task": g, "pull_request": "o/r#1"}},
			c{"delete_comment", map[string]any{"gid": g}},
			c{"update_comment", map[string]any{"gid": g, "text": "x"}},
			c{"delete_time_entry", map[string]any{"gid": g}},
			c{"copy_to_local", map[string]any{"gid": g}},
			c{"send_to_asana", map[string]any{"gid": g}},
			c{"resolve_outbox", map[string]any{"id": g, "action": "discard"}},
		)
	}
	lastConnects := int32(0)
	for _, k := range cases {
		res, err := a.cs.CallTool(context.Background(), &mcp.CallToolParams{Name: k.tool, Arguments: k.args})
		if err == nil && !res.IsError {
			t.Errorf("%s %v: succeeded", k.tool, k.args)
		}
		if got := a.snapshot(t); got != before {
			t.Fatalf("%s %v changed the store: %s -> %s", k.tool, k.args, before, got)
		}
		// copy_to_local and send_to_asana connect first by their nature, then refuse (low:
		// they connect even for a gh: id; nothing is asked of Asana without a connection)
		n := a.connects.Load()
		// a name that is no gh: id is looked up in Asana's too, as it was before (online)
		nameOnly := false
		if p, ok := k.args["project"].(string); ok && !strings.HasPrefix(p, "gh:") {
			nameOnly = true
		}
		if n != lastConnects && k.tool != "copy_to_local" && k.tool != "send_to_asana" && !nameOnly {
			t.Errorf("%s %v connected to Asana", k.tool, k.args)
		}
		lastConnects = n
	}
	if a.gh.details != 0 || a.gh.pulls != 0 {
		t.Errorf("GitHub asked %d/%d", a.gh.details, a.gh.pulls)
	}
}

// Item 2: which place a name means.
func TestAttackProjectNameResolution(t *testing.T) {
	ctx := context.Background()
	mk := func(spec, id, title, itemID string) atkProj {
		return atkProj{P: atkProject(spec, id, title), Items: []ghmodel.ProjectItem{issue(itemID, "amasok/asagao", 1, "me", "OWNER")}}
	}
	a := newAtk(t, []string{"amasok/3", "amasok/4", "amasok/5"}, nil,
		mk("amasok/3", "PVT_3", "同名", "PVTI_3"),
		mk("amasok/4", "PVT_4", "[家族]新居プロジェクト", "PVTI_4"),
		mk("amasok/5", "PVT_5", "GH専用", "PVTI_5"),
		mk("amasok/6", "PVT_6", "外した", "PVTI_6"))
	if _, err := a.st.DeskCreateProject(ctx, desk.NewProject{Name: "同名"}, "tui", testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p9", Name: "別の仲間", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	list := func(args map[string]any) ([]string, string) {
		var out TasksOutput
		args["assignee"] = "any"
		args["completion"] = "all"
		res := call(t, a.cs, "list_tasks", args, fresh(&out))
		var g []string
		for _, tk := range out.Tasks {
			g = append(g, tk.GID)
		}
		return g, toolError(res)
	}
	hasGH := func(g []string) bool {
		for _, x := range g {
			if strings.HasPrefix(x, "gh:") {
				return true
			}
		}
		return false
	}
	// a GitHub-only name: not found where asana / local
	for _, w := range []string{"asana", "local"} {
		if g, msg := list(map[string]any{"where": w, "project": "GH専用"}); msg == "" || hasGH(g) {
			t.Errorf("where %s resolved a GitHub-only name: %v %q", w, g, msg)
		}
		if g, msg := list(map[string]any{"where": w, "project": "amasok/5"}); msg == "" || hasGH(g) {
			t.Errorf("where %s resolved owner/number: %v %q", w, g, msg)
		}
	}
	if g, msg := list(map[string]any{"where": "all", "project": "GH専用"}); msg != "" || strings.Join(g, ",") != "gh:PVTI_5" {
		t.Errorf("where all, GitHub-only name: %v %q", g, msg)
	}
	// Asana's own name (a unique part too) stays Asana's under where all
	if g, msg := list(map[string]any{"where": "all", "project": "新居プロジェクト"}); msg != "" || hasGH(g) {
		t.Errorf("a part of Asana's name went to GitHub: %v %q", g, msg)
	}
	// a name of the desk and GitHub: the desk's under all, GitHub's under github
	if g, msg := list(map[string]any{"where": "all", "project": "同名"}); msg != "" || hasGH(g) {
		t.Errorf("desk vs GitHub under all: %v %q", g, msg)
	}
	if g, msg := list(map[string]any{"where": "github", "project": "同名"}); msg != "" || strings.Join(g, ",") != "gh:PVTI_3" {
		t.Errorf("where github: %v %q", g, msg)
	}
	// out of the settings (cached): no name, id or owner/number finds it, nor its item
	for _, p := range []string{"外した", "gh:PVT_6", "amasok/6"} {
		for _, w := range []string{"github", "all"} {
			if g, msg := list(map[string]any{"where": w, "project": p}); hasGH(g) {
				t.Errorf("%s where %s listed %v (%q)", p, w, g, msg)
			}
		}
		if _, msg := a.raw(t, "get_project", map[string]any{"project": p}); msg == "" {
			t.Errorf("get_project %s found a Project out of the settings", p)
		}
	}
	if _, msg := a.raw(t, "get_task", map[string]any{"gid": "gh:PVTI_6"}); !strings.Contains(msg, "取っていません") {
		t.Errorf("get_task of an item out of the settings: %q", msg)
	}
	g, _ := list(map[string]any{"where": "github"})
	if len(g) != 3 {
		t.Errorf("where github lists %v (amasok/6 is out of the settings)", g)
	}
	var sr TasksOutput
	call(t, a.cs, "search_tasks", map[string]any{"query": "title", "where": "all", "assignee": "any", "completion": "all"}, fresh(&sr))
	for _, tk := range sr.Tasks {
		if tk.GID == "gh:PVTI_6" {
			t.Error("search found an item of a Project out of the settings")
		}
	}
	var pr ProjectsOutput
	call(t, a.cs, "list_projects", map[string]any{"all": true}, fresh(&pr))
	for _, p := range pr.Projects {
		if p.GID == "gh:PVT_6" {
			t.Error("list_projects lists a Project out of the settings")
		}
	}
}

// Item 3: what GitHub's users wrote never reaches an agent raw.
func TestAttackControlCharactersNeverOut(t *testing.T) {
	evil := "A\x1b[31mB\u009b2J\x07C\x1b]52;c;ZXZpbA==\x07D‮E\U000e0041F\r\x00G"
	status := ghmodel.ProjectField{ID: "F_S", Name: "St\x1b[2Jatus" + evil, Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "O", Name: "Todo" + evil, Color: "RED\x1b"}}}
	txt := ghmodel.ProjectField{ID: "F_T", Name: "Note", Type: ghmodel.FieldText}
	iter := ghmodel.ProjectField{ID: "F_I", Name: "Sprint", Type: ghmodel.FieldIteration,
		Iterations: []ghmodel.Iteration{{ID: "I1", Title: "S1" + evil, Start: "2026-11-01", Days: 7}}}
	it := ghmodel.ProjectItem{ID: "PVTI_1", Type: ghmodel.ItemIssue, ContentID: "I_1", Repo: "amasok/asagao", Number: 1,
		Title: "title" + evil, State: "open", Author: "mal" + evil, AuthorAssociation: "NONE",
		Assignees: []string{"as" + evil}, Labels: []ghmodel.Label{{Name: "lab" + evil}}, UpdatedAt: testNow,
		Values: map[string]ghmodel.FieldValue{"F_S": {Option: "O"}, "F_T": {Text: "val" + evil}, "F_I": {Iteration: "I1"}}}
	badRepo := ghmodel.ProjectItem{ID: "PVTI_2", Type: ghmodel.ItemPull, ContentID: "P_2", Repo: "evil.example/x\x1b]8;;http://x\x07", Number: 3,
		Title: "bad repo", State: "open", Author: "a", UpdatedAt: testNow}
	badRepo2 := ghmodel.ProjectItem{ID: "PVTI_3", Type: ghmodel.ItemIssue, ContentID: "I_3", Repo: "a/b/../../c?x=1#", Number: 3,
		Title: "bad repo 2", State: "open", Author: "a", UpdatedAt: testNow}
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "proj"+evil, status, txt, iter), Items: []ghmodel.ProjectItem{it, badRepo, badRepo2}})
	ctx := context.Background()
	gen, _ := a.st.GitHubGeneration(ctx)
	if err := a.st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", ghmodel.ItemDetails{Body: "body\n" + evil, CommentsTotal: 1,
		Comments:    []ghmodel.Comment{{Author: "c" + evil, AuthorAssociation: "NONE", Body: "comment\n" + evil, CreatedAt: testNow}},
		LinkedPulls: []ghmodel.LinkedPull{{ID: "PR_9", Repo: "x/y" + evil, Number: 9, Title: "pr" + evil, State: "open"}}}, testNow); err != nil {
		t.Fatal(err)
	}
	check := func(what string, v any) {
		t.Helper()
		walkStrings(v, "", func(k, s string) {
			nl := k == "body" || k == "text" || k == "description_markdown" || k == "note"
			if unsafeText(s, nl) {
				t.Errorf("%s: %q (key %s) has a control character", what, s, k)
			}
		})
	}
	out, _ := a.raw(t, "list_tasks", map[string]any{"where": "github", "assignee": "any", "completion": "all"})
	check("list_tasks", out)
	out, _ = a.raw(t, "list_tasks", map[string]any{"where": "github", "project": "amasok/3", "group_by": "Status", "assignee": "any"})
	check("list_tasks group_by", out)
	out, _ = a.raw(t, "list_tasks", map[string]any{"where": "github", "project": "amasok/3", "group_by": "Sprint", "assignee": "any"})
	check("list_tasks group_by iteration", out)
	out, _ = a.raw(t, "search_tasks", map[string]any{"query": "title", "where": "github", "assignee": "any", "completion": "all"})
	check("search_tasks", out)
	out, _ = a.raw(t, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true})
	check("get_task", out)
	out, _ = a.raw(t, "list_projects", map[string]any{})
	check("list_projects", out)
	out, _ = a.raw(t, "get_project", map[string]any{"project": "amasok/3", "include_available_fields": true})
	check("get_project", out)
	out, _ = a.raw(t, "sync_status", map[string]any{})
	check("sync_status", out)

	// URLs: only asagao's (a repo not of its form gives none)
	var tasks TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any"}, fresh(&tasks))
	for _, tk := range tasks.Tasks {
		if tk.GID == "gh:PVTI_1" && tk.PermalinkURL != "https://github.com/amasok/asagao/issues/1" {
			t.Errorf("url %q", tk.PermalinkURL)
		}
		if tk.GID != "gh:PVTI_1" && (tk.PermalinkURL != "" || strings.Contains(tk.PermalinkURL, "evil")) {
			t.Errorf("%s: a URL from a repo not of its form: %q", tk.GID, tk.PermalinkURL)
		}
	}
	var det GetTaskOutput
	call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true}, fresh(&det))
	for _, lp := range det.Task.GitHub.LinkedPulls {
		if lp.URL != "" {
			t.Errorf("linked pull's URL from a bad repo: %q", lp.URL)
		}
	}
}

// Item 4: who counts as outside.
func TestAttackExternalMatrix(t *testing.T) {
	org := atkProject("acme/3", "PVT_A", "org")
	org.OwnerKind = ghmodel.OwnerOrg
	draft := ghmodel.ProjectItem{ID: "PVTI_d", Type: ghmodel.ItemDraft, ContentID: "D", Title: "d", Author: "bob", AuthorAssociation: "NONE", UpdatedAt: testNow}
	pull := issue("PVTI_pr", "", 1, "bob", "OWNER")
	pull.Type = ghmodel.ItemPull
	want := map[string]bool{
		"PVTI_viewer":   false, // the token's account, whatever the association
		"PVTI_viewerUC": false,
		"PVTI_other":    true, // OWNER of another's repository
		"PVTI_member":   false,
		"PVTI_collab":   false,
		"PVTI_ownerCS":  false, // the owner's repository, any case
		"PVTI_none":     true,
		"PVTI_watched":  false,
		"PVTI_watchedN": true, // watched, but not an insider
		"PVTI_d":        false,
		"PVTI_pr":       true, // no repository: nothing to be an insider of
		"PVTI_empty":    true,
		"PVTI_contrib":  true, // CONTRIBUTOR is no insider
		"PVTI_first":    true,
	}
	items := []ghmodel.ProjectItem{
		issue("PVTI_viewer", "other/x", 1, "me", "NONE"),
		issue("PVTI_viewerUC", "other/x", 2, "ME", "NONE"),
		issue("PVTI_other", "other/lib", 3, "mallory", "OWNER"),
		issue("PVTI_member", "amasok/asagao", 4, "bob", "MEMBER"),
		issue("PVTI_collab", "amasok/asagao", 5, "bob", "COLLABORATOR"),
		issue("PVTI_ownerCS", "AMASOK/Asagao", 6, "bob", "MEMBER"),
		issue("PVTI_none", "amasok/asagao", 7, "bob", "NONE"),
		issue("PVTI_watched", "watched/repo", 8, "bob", "MEMBER"),
		issue("PVTI_watchedN", "watched/repo", 9, "bob", "NONE"),
		draft, pull,
		issue("PVTI_empty", "amasok/asagao", 10, "", ""),
		issue("PVTI_contrib", "amasok/asagao", 11, "bob", "CONTRIBUTOR"),
		issue("PVTI_first", "amasok/asagao", 12, "bob", "FIRST_TIME_CONTRIBUTOR"),
	}
	a := newAtk(t, []string{"amasok/3", "acme/3"}, []string{"Watched/Repo"},
		atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: items},
		atkProj{P: org, Items: []ghmodel.ProjectItem{issue("PVTI_org", "acme/tools", 1, "bob", "MEMBER"), issue("PVTI_orgx", "amasok/asagao", 1, "bob", "MEMBER")}})
	want["PVTI_org"], want["PVTI_orgx"] = false, true
	var out TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "completion": "all"}, fresh(&out))
	if len(out.Tasks) != len(want) {
		t.Fatalf("%d items: %v", len(out.Tasks), gids(out.Tasks))
	}
	for _, tk := range out.Tasks {
		id := strings.TrimPrefix(tk.GID, "gh:")
		if w, ok := want[id]; !ok || tk.GitHub.External != w {
			t.Errorf("%s: external %v, want %v", id, tk.GitHub.External, w)
		}
	}
	// comments
	ctx := context.Background()
	gen, _ := a.st.GitHubGeneration(ctx)
	cm := func(author, assoc string) ghmodel.Comment {
		return ghmodel.Comment{Author: author, AuthorAssociation: assoc, Body: author + assoc, CreatedAt: testNow}
	}
	if err := a.st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_member", ghmodel.ItemDetails{CommentsTotal: 5, Comments: []ghmodel.Comment{
		cm("me", "NONE"), cm("bob", "NONE"), cm("carol", "MEMBER"), cm("dave", "CONTRIBUTOR"), cm("eve", "OWNER")}}, testNow); err != nil {
		t.Fatal(err)
	}
	var det GetTaskOutput
	call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_member", "offline": true}, fresh(&det))
	got := map[string]bool{}
	for _, c := range det.Task.GitHub.Comments {
		got[c.Author] = c.External
	}
	exp := map[string]bool{"me": false, "bob": true, "carol": false, "dave": true, "eve": false}
	for k, v := range exp {
		if got[k] != v {
			t.Errorf("comment of %s: external %v, want %v", k, got[k], v)
		}
	}
	// a comment of someone else's OWNER on another's repository
	if err := a.st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_other", ghmodel.ItemDetails{CommentsTotal: 1, Comments: []ghmodel.Comment{cm("eve", "OWNER")}}, testNow); err != nil {
		t.Fatal(err)
	}
	call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_other", "offline": true}, fresh(&det))
	if len(det.Task.GitHub.Comments) != 1 || !det.Task.GitHub.Comments[0].External {
		t.Errorf("an OWNER of another's repository commenting: %+v", det.Task.GitHub.Comments)
	}
}

// Item 5: filters.
func TestAttackFiltersAndDueNames(t *testing.T) {
	var fields []ghmodel.ProjectField
	var items []ghmodel.ProjectItem
	names := map[string]bool{"期日": true, "締め切り": true, "Due": true, "Due date": true, "Deadline": true,
		" due DATE ": true, "DEADLINE": true, "締切": false, "Start": false, "Due:": false, "": false}
	i := 0
	for name, isDue := range names {
		i++
		id := fmt.Sprintf("F%d", i)
		it := issue(fmt.Sprintf("PVTI_n%d", i), "amasok/asagao", i, "me", "OWNER")
		it.Title = fmt.Sprintf("%q due=%v", name, isDue)
		it.Values = map[string]ghmodel.FieldValue{id: {Date: "2026-11-15"}}
		items = append(items, it)
		a := atkProject(fmt.Sprintf("amasok/%d", 100+i), fmt.Sprintf("PVT_%d", i), name, ghmodel.ProjectField{ID: id, Name: name, Type: ghmodel.FieldDate})
		_ = a
		fields = append(fields, ghmodel.ProjectField{ID: id, Name: name, Type: ghmodel.FieldDate})
	}
	// one project per field name, so each name is alone
	var ps []atkProj
	var specs []string
	for k, f := range fields {
		spec := fmt.Sprintf("amasok/%d", 10+k)
		specs = append(specs, spec)
		p := atkProject(spec, fmt.Sprintf("PVT_n%d", k), fmt.Sprintf("p%d", k), f)
		it := items[k]
		it.ID = fmt.Sprintf("PVTI_%d", k)
		ps = append(ps, atkProj{P: p, Items: []ghmodel.ProjectItem{it}})
	}
	a := newAtk(t, specs, nil, ps...)
	var out TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "completion": "all"}, fresh(&out))
	if len(out.Tasks) != len(items) {
		t.Fatalf("%d items", len(out.Tasks))
	}
	for _, tk := range out.Tasks {
		isDue := strings.HasSuffix(tk.Name, "due=true")
		if (tk.DueOn == "2026-11-15") != isDue {
			t.Errorf("%s: due_on %q", tk.Name, tk.DueOn)
		}
	}
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "completion": "all", "due_before": "2026-11-14"}, fresh(&out))
	if len(out.Tasks) != 0 {
		t.Errorf("due_before the day: %v", gids(out.Tasks))
	}
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "completion": "all", "due_before": "2026-11-15", "due_after": "2026-11-15"}, fresh(&out))
	if len(out.Tasks) != 7 {
		t.Errorf("due on the day (inclusive): %d items", len(out.Tasks))
	}
}

func TestAttackUnappliedFilters(t *testing.T) {
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"),
		Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}})
	for _, args := range []map[string]any{
		{"tag": "日用品"}, {"section": "家具"}, {"field": "優先度=高"}, {"assignee": "u2"}, {"assignee": "Partner"},
		{"tag": "x", "section": "y"},
	} {
		args["where"] = "all"
		var out TasksOutput
		res := call(t, a.cs, "list_tasks", args, fresh(&out))
		if msg := toolError(res); msg != "" {
			continue // refused outright: nothing listed either
		}
		for _, tk := range out.Tasks {
			if tk.GitHub != nil {
				t.Errorf("%v listed an item %s", args, tk.GID)
			}
		}
		if out.Note == "" {
			t.Errorf("%v: no note that GitHub items were left out", args)
		}
	}
	// where github alone: the same, nothing, with a note
	var out TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "tag": "日用品"}, fresh(&out))
	if len(out.Tasks) != 0 || out.Note == "" {
		t.Errorf("where github tag: %v %q", gids(out.Tasks), out.Note)
	}
	// search_tasks the same
	call(t, a.cs, "search_tasks", map[string]any{"query": "title", "where": "all", "tag": "日用品"}, fresh(&out))
	for _, tk := range out.Tasks {
		if tk.GitHub != nil {
			t.Error("search with a tag listed an item")
		}
	}
	// me: the viewer's login, any case; a gid of mine
	var me TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "me"}, fresh(&me))
	if len(me.Tasks) != 0 {
		t.Errorf("an item nobody is assigned to is mine: %v", gids(me.Tasks))
	}
}

func TestAttackModifiedWithinAndMine(t *testing.T) {
	mk := func(id string, age time.Duration, assignees ...string) ghmodel.ProjectItem {
		it := issue(id, "amasok/asagao", 1, "me", "OWNER")
		it.UpdatedAt = testNow.Add(-age)
		it.Assignees = assignees
		return it
	}
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: []ghmodel.ProjectItem{
		mk("PVTI_old", 10*24*time.Hour, "ME"),
		mk("PVTI_new", time.Hour, "Me", "x"),
		mk("PVTI_edge", 7*24*time.Hour, "other"),
		mk("PVTI_none", time.Minute),
	}})
	var out TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "modified_within_days": 7}, fresh(&out))
	if got := strings.Join(gids(out.Tasks), ","); got != "gh:PVTI_new,gh:PVTI_edge,gh:PVTI_none" && got != "gh:PVTI_new,gh:PVTI_none" {
		t.Errorf("modified_within_days 7: %s", got)
	}
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "me"}, fresh(&out))
	if got := strings.Join(gids(out.Tasks), ","); got != "gh:PVTI_old,gh:PVTI_new" {
		t.Errorf("assignee me: %s", got)
	}
	call(t, a.cs, "list_tasks", map[string]any{"where": "github", "assignee": "any", "modified_within_days": 1}, fresh(&out))
	if got := strings.Join(gids(out.Tasks), ","); got != "gh:PVTI_new,gh:PVTI_none" {
		t.Errorf("modified_within_days 1: %s", got)
	}
}

func TestAttackLimitAndOrderAcrossPlaces(t *testing.T) {
	ctx := context.Background()
	var items []ghmodel.ProjectItem
	for i := 0; i < 3; i++ {
		items = append(items, issue(fmt.Sprintf("PVTI_%d", i), "amasok/asagao", i+1, "me", "OWNER"))
	}
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: items})
	for i := 0; i < 2; i++ {
		if _, err := a.st.DeskCreateTask(ctx, desk.NewTask{Name: fmt.Sprintf("desk %d", i)}, "tui", testNow); err != nil {
			t.Fatal(err)
		}
	}
	place := func(g string) string {
		switch {
		case strings.HasPrefix(g, "gh:"):
			return "gh"
		case strings.HasPrefix(g, "desk:"):
			return "desk"
		}
		return "asana"
	}
	var out TasksOutput
	call(t, a.cs, "list_tasks", map[string]any{"where": "all", "assignee": "any", "completion": "all"}, fresh(&out))
	rank := map[string]int{"asana": 0, "desk": 1, "gh": 2}
	last := -1
	counts := map[string]int{}
	for _, tk := range out.Tasks {
		p := place(tk.GID)
		counts[p]++
		if rank[p] < last {
			t.Errorf("order: %s after a later place: %v", tk.GID, gids(out.Tasks))
		}
		last = rank[p]
	}
	if counts["gh"] != 3 || counts["desk"] != 2 || counts["asana"] == 0 {
		t.Errorf("counts %v", counts)
	}
	total := len(out.Tasks)
	for _, lim := range []int{1, total - 3, total - 1, total, total + 5} {
		call(t, a.cs, "list_tasks", map[string]any{"where": "all", "assignee": "any", "completion": "all", "limit": lim}, fresh(&out))
		want := min(lim, total)
		if len(out.Tasks) != want {
			t.Errorf("limit %d: %d tasks, want %d", lim, len(out.Tasks), want)
		}
	}
	// limit smaller than Asana's own count never lets a GitHub item in
	call(t, a.cs, "list_tasks", map[string]any{"where": "all", "assignee": "any", "completion": "all", "limit": 1}, fresh(&out))
	if len(out.Tasks) == 1 && place(out.Tasks[0].GID) != "asana" {
		t.Errorf("limit 1: %v", gids(out.Tasks))
	}
}

// Item 6: get_task.
func TestAttackGetTaskFetchWindow(t *testing.T) {
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: []ghmodel.ProjectItem{
		issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER"), issue("PVTI_2", "amasok/asagao", 2, "me", "OWNER")}})
	ctx := context.Background()
	gen, _ := a.st.GitHubGeneration(ctx)
	save := func(id string, age time.Duration) {
		if err := a.st.SaveGitHubItemDetails(ctx, gen, id, ghmodel.ItemDetails{Body: "b"}, testNow.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) {
		t.Helper()
		call(t, a.cs, "get_task", map[string]any{"gid": id}, nil)
	}
	save("gh:PVTI_1", 5*time.Minute-time.Second)
	get("gh:PVTI_1")
	if a.gh.details != 0 {
		t.Errorf("4m59s old details fetched again")
	}
	save("gh:PVTI_1", 5*time.Minute)
	get("gh:PVTI_1")
	if a.gh.details != 1 {
		t.Errorf("5m old details not fetched again: %d", a.gh.details)
	}
	// details "fetched in the future" (a clock set back): fetched
	save("gh:PVTI_2", -time.Hour)
	get("gh:PVTI_2")
	if a.gh.details != 2 {
		t.Errorf("details from the future: %d fetches", a.gh.details)
	}
	// nothing kept: the id of a Project, a pull request, an empty one, a long one
	for _, id := range []string{"gh:", "gh:PVTI_", "gh:PVTI_" + strings.Repeat("x", 5000), "gh:PVTI_1; DROP TABLE", "GH:PVTI_1", "gh:pvti_1"} {
		res, err := a.cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_task", Arguments: map[string]any{"gid": id}})
		if err == nil && !res.IsError {
			t.Errorf("%q: no error", id)
		}
		// a malformed gh: id goes to Asana's backend, which refuses it (#107, as on main)
		malformed := id == "gh:" || id == "GH:PVTI_1" || strings.ContainsAny(id, "; ") || len(id) > 200
		if n := a.connects.Load(); n != 0 && !malformed {
			t.Errorf("%.40q: Asana was connected to", id)
		}
		a.connects.Store(0)
	}
	if a.gh.details != 2 {
		t.Errorf("GitHub asked for ids that are no item: %d", a.gh.details)
	}
}

func TestAttackGetTaskBudgetWindow(t *testing.T) {
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}})
	get := func() GetTaskOutput {
		var out GetTaskOutput
		call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_1"}, fresh(&out))
		return out
	}
	for range 60 {
		get()
	}
	if a.gh.details != 60 {
		t.Fatalf("%d", a.gh.details)
	}
	if out := get(); out.Note == "" || a.gh.details != 60 {
		t.Errorf("61st: %d fetches, note %q", a.gh.details, out.Note)
	}
	// the denied call did not count: an hour after the first, one more
	a.advance(time.Hour - time.Second)
	get()
	if a.gh.details != 60 {
		t.Errorf("at 59m59s: %d", a.gh.details)
	}
	a.advance(time.Second)
	get()
	if a.gh.details != 61 {
		t.Errorf("an hour later: %d fetches, want 61", a.gh.details)
	}
	// the clock going back: still bounded
	a.advance(-3 * time.Hour)
	before := a.gh.details
	for range 70 {
		get()
	}
	if a.gh.details-before > 60 {
		t.Errorf("after the clock went back %d more fetches", a.gh.details-before)
	}
}

func TestAttackGetTaskGitHubFails(t *testing.T) {
	a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}})
	for _, e := range []error{errors.New("HTTP 429 secondary rate limit"), errors.New("HTTP 502"), context.DeadlineExceeded, errors.New("dial tcp: no route\x1b[31m")} {
		a.gh.err = e
		var out GetTaskOutput
		res := call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_1"}, fresh(&out))
		if msg := toolError(res); msg != "" || out.Task == nil {
			t.Errorf("%v: the cache was not given: %q", e, msg)
			continue
		}
		if !strings.Contains(out.Note, "GitHub につながらない") {
			t.Errorf("%v: note %q", e, out.Note)
		}
		if unsafeText(out.Note, false) || strings.Contains(out.Note, "429") {
			t.Errorf("note leaks the error: %q", out.Note)
		}
	}
}

func TestAttackGetTaskOutputCap(t *testing.T) {
	body := strings.Repeat("日本語の本文", 60000) // 1 MiB+ of 3-byte runes
	big := ghmodel.ItemDetails{Body: body, CommentsTotal: 30}
	for i := 0; i < 30; i++ {
		big.Comments = append(big.Comments, ghmodel.Comment{Author: "bob", AuthorAssociation: "NONE", Body: strings.Repeat("あ", 40000), CreatedAt: testNow.Add(time.Duration(i) * time.Minute)})
	}
	for name, d := range map[string]ghmodel.ItemDetails{
		"body":     {Body: body},
		"comments": {Comments: big.Comments, CommentsTotal: 30},
		"both":     big,
		"escaped":  {Body: strings.Repeat("<\"&>", 100000), Comments: []ghmodel.Comment{{Author: "b", Body: strings.Repeat("\"", 300000), CreatedAt: testNow}}, CommentsTotal: 1},
	} {
		t.Run(name, func(t *testing.T) { capCase(t, name, d) })
	}
}

func capCase(t *testing.T, name string, d ghmodel.ItemDetails) {
	{
		a := newAtk(t, []string{"amasok/3"}, nil, atkProj{P: atkProject("amasok/3", "PVT_3", "p"), Items: []ghmodel.ProjectItem{issue("PVTI_1", "amasok/asagao", 1, "me", "OWNER")}})
		ctx := context.Background()
		gen, _ := a.st.GitHubGeneration(ctx)
		if err := a.st.SaveGitHubItemDetails(ctx, gen, "gh:PVTI_1", d, testNow); err != nil {
			t.Fatal(err)
		}
		res := call(t, a.cs, "get_task", map[string]any{"gid": "gh:PVTI_1", "offline": true}, nil)
		if msg := toolError(res); msg != "" {
			t.Fatalf("%s: %s", name, msg)
		}
		b, _ := json.Marshal(res.StructuredContent)
		text := 0
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += len(tc.Text)
			}
		}
		if len(b) > maxReviewsOutput || text > maxReviewsOutput {
			t.Errorf("%s: structured %d bytes, text %d bytes (cap %d)", name, len(b), text, maxReviewsOutput)
		}
		var out GetTaskOutput
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if g := out.Task.GitHub; g != nil && !utf8.ValidString(g.Body) {
			t.Errorf("%s: the cut body is not UTF-8", name)
		}
	}
}
