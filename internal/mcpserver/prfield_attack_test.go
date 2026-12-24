package mcpserver

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

type prSpec struct {
	repo  string
	n     int
	state string
}

// prEnvSpec is what a case puts in the cache: linked go to t1 (the task read), cached are
// in the cache linked to t3 only (so not to t1), pending is a link whose pull request is not
// in the cache yet.
type prEnvSpec struct {
	login   bool
	linked  []prSpec
	cached  []prSpec
	pending bool
	// fields: name, type, value (a JSON string value is made of text)
	fields []prFieldSpec
	prName string // [github] pr_field ("" = the default)
}

type prFieldSpec struct {
	gid, name, typ, text string
	noValue              bool
}

func prExec(t *testing.T, st *store.Store, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatal(q, err)
	}
}

func prServer(t *testing.T, e prEnvSpec) (*Server, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st := seed(t)
	if e.login {
		gen, err := st.LoginGitHub(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var pulls []readmodel.PulledPR
		add := func(p prSpec, task string) {
			pulls = append(pulls, readmodel.PulledPR{Pull: ghmodel.Pull{ID: fmt.Sprintf("PR_%s_%d", strings.ReplaceAll(p.repo, "/", "_"), p.n),
				Repo: p.repo, Number: p.n, Title: "t", State: p.state, UpdatedAt: testNow}, Refs: []readmodel.PullRef{{TaskGID: task}}})
		}
		for _, p := range e.linked {
			add(p, "t1")
		}
		for _, p := range e.cached {
			add(p, "t3")
		}
		state := map[string]string{"viewer_login": "me", "viewer_id": "U_me", "fetched_at": testNow.UTC().Format("2006-01-02T15:04:05Z")}
		if _, err := st.SaveGitHub(ctx, gen, readmodel.GitHubSave{Pulls: pulls, State: state}, testNow); err != nil {
			t.Fatal(err)
		}
		// as a sync's second step: the references read become links
		open, err := st.GitHubOpenRefs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range open {
			var tasks []string
			for _, r := range o.Refs {
				tasks = append(tasks, r.TaskGID)
			}
			if err := st.SetGitHubRefs(ctx, o.ID, o.Version, tasks, false, "", testNow); err != nil {
				t.Fatal(err)
			}
		}
		if e.pending {
			if err := st.LinkManual(ctx, "gh:PR_not_yet", "t1", "tui", testNow); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, f := range e.fields {
		prExec(t, st, `INSERT INTO custom_fields(gid, name, type) VALUES(?,?,?)`, f.gid, f.name, f.typ)
		if f.noValue {
			prExec(t, st, `INSERT INTO project_custom_fields(project_gid, field_gid, position) VALUES('p1',?,?)`, f.gid, i)
			continue
		}
		v, _ := json.Marshal(f.text)
		prExec(t, st, `INSERT INTO task_custom_fields(task_gid, field_gid, position, value) VALUES('t1',?,?,?)`, f.gid, i, string(v))
	}
	return &Server{app: wire.UseCases(st).WithPRField(e.prName).ForAgents()}, st
}

func prGet(t *testing.T, s *Server, gid string) (*readmodel.PRFieldMismatch, string) {
	t.Helper()
	cs := connect(t, s)
	var out GetTaskOutput
	var raw map[string]any
	call(t, cs, "get_task", map[string]any{"gid": gid, "offline": true}, &raw)
	b, _ := json.Marshal(raw)
	call(t, cs, "get_task", map[string]any{"gid": gid, "offline": true}, &out)
	if out.Task == nil {
		t.Fatalf("no task: %s", b)
	}
	return out.Task.PRFieldMismatch, string(b)
}

func u(repo string, n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", repo, n) }

func f1(text string) []prFieldSpec {
	return []prFieldSpec{{gid: "901", name: "PR", typ: "text", text: text}}
}

// The spec's scenarios and the limits of what is compared, through get_task.
func TestPRFieldAttackGetTask(t *testing.T) {
	open := func(r string, n int) prSpec { return prSpec{r, n, "open"} }
	var thirty, thirtyCached []string
	var cached30 []prSpec
	for i := 1; i <= 30; i++ {
		thirty = append(thirty, u("o/r", 100+i))
		cached30 = append(cached30, open("o/r", 100+i))
	}
	_ = thirtyCached
	pad := func(n int) string { return strings.Repeat(" ", n) }
	cut77 := pad(4096-len("o/r#7")) + "o/r#77"
	for _, tc := range []struct {
		name string
		env  prEnvSpec
		want *readmodel.PRFieldMismatch
	}{
		{"forgot the field", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: f1("")},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{u("owner/repo", 12)}}},
		{"field has null value", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: []prFieldSpec{{gid: "901", name: "PR", typ: "text", noValue: true}}},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{u("owner/repo", 12)}}},
		{"forgot the body", prEnvSpec{login: true, cached: []prSpec{open("owner/repo", 13)}, fields: f1(u("owner/repo", 13))},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{u("owner/repo", 13)}}},
		{"written otherwise: url", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: f1("https://GitHub.com/Owner/Repo/pull/12/files")}, nil},
		{"written otherwise: short", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: f1("Owner/Repo#12")}, nil},
		{"linked spelled in capitals", prEnvSpec{login: true, linked: []prSpec{open("Owner/Repo", 12)}, fields: f1("owner/repo#12")}, nil},
		{"no PR field", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: []prFieldSpec{{gid: "901", name: "Other", typ: "text", text: ""}}}, nil},
		{"PR field of a number type", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}, fields: []prFieldSpec{{gid: "901", name: "PR", typ: "number"}}}, nil},
		{"no field at all", prEnvSpec{login: true, linked: []prSpec{open("owner/repo", 12)}}, nil},
		{"github not in use", prEnvSpec{login: false, fields: f1(u("owner/repo", 13))}, nil},
		{"unknown pull request", prEnvSpec{login: true, fields: f1(u("other/repo", 7))}, nil},
		{"closed without merge", prEnvSpec{login: true, linked: []prSpec{{"owner/repo", 12, "closed"}}, fields: f1("")}, nil},
		{"merged is shown", prEnvSpec{login: true, linked: []prSpec{{"owner/repo", 12, "merged"}}, fields: f1("")},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{u("owner/repo", 12)}}},
		{"look-alike hosts", prEnvSpec{login: true,
			cached: []prSpec{open("owner/repo", 1), open("owner/repo", 2), open("owner/repo", 3), open("owner/repo", 4)},
			fields: f1("https://github.com.example.net/owner/repo/pull/1 https://evilgithub.com/owner/repo/pull/2 https://x.github.com/owner/repo/pull/3 https://evil.example/github.com/owner/repo/pull/4")}, nil},
		{"tail and issue", prEnvSpec{login: true, cached: []prSpec{open("owner/repo", 12), open("owner/repo", 14)},
			fields: f1("https://github.com/owner/repo/pull/12x https://github.com/owner/repo/issues/14 #14")}, nil},
		{"control characters", prEnvSpec{login: true, cached: []prSpec{open("owner/repo", 5)},
			fields: f1("https://github.com/owner/repo/pull/5\x1b[31m\x07\x9b‮\x1b]0;x\x07")},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{u("owner/repo", 5)}}},
		{"control character inside the url", prEnvSpec{login: true, cached: []prSpec{open("owner/repo", 5)},
			fields: f1("https://github.com/own\x1ber/repo/pull/5")},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{u("owner/repo", 5)}}},
		{"thirty in the field, one linked more", prEnvSpec{login: true, cached: cached30, linked: []prSpec{open("x/y", 1)}, fields: f1(strings.Join(thirty, " "))},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: thirty[:20]}},
		{"cut inside a number", prEnvSpec{login: true, cached: []prSpec{open("o/r", 7), open("o/r", 77)}, fields: f1(cut77)}, nil},
		{"pending link hides only-in-field", prEnvSpec{login: true, pending: true, cached: []prSpec{open("o/r", 13)}, fields: f1("o/r#13")}, nil},
		{"pending link still shows only-linked", prEnvSpec{login: true, pending: true, linked: []prSpec{open("o/r", 1)}, cached: []prSpec{open("o/r", 13)}, fields: f1("o/r#13")},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{u("o/r", 1)}}},
		{"huge value", prEnvSpec{login: true, linked: []prSpec{open("o/r", 1)}, cached: []prSpec{open("o/r", 2)},
			fields: f1("o/r#2 " + strings.Repeat("あ", 256<<10))},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: nil}},
		{"two fields joined by a line break", prEnvSpec{login: true, cached: []prSpec{open("o/r", 1), open("o/r", 2), open("o/r", 12)},
			fields: []prFieldSpec{{gid: "901", name: "PR", typ: "text", text: "o/r#1"}, {gid: "902", name: " pr ", typ: "text", text: "2"}, {gid: "903", name: "Pr", typ: "text", text: "o/r#"}}},
			&readmodel.PRFieldMismatch{Field: "PR", OnlyInField: []string{u("o/r", 1)}}},
		{"by gid", prEnvSpec{login: true, prName: "904", cached: []prSpec{open("o/r", 1), open("o/r", 2)},
			fields: []prFieldSpec{{gid: "901", name: "PR", typ: "text", text: "o/r#1"}, {gid: "904", name: "Links", typ: "text", text: "o/r#2"}, {gid: "905", name: "904", typ: "text", text: "o/r#1"}}},
			&readmodel.PRFieldMismatch{Field: "Links", OnlyInField: []string{u("o/r", 2)}}},
		{"by gid, a number field", prEnvSpec{login: true, prName: "904", cached: []prSpec{open("o/r", 1)},
			fields: []prFieldSpec{{gid: "904", name: "Links", typ: "number", text: "o/r#1"}}}, nil},
		{"by name, case and spaces", prEnvSpec{login: true, prName: "  Pull Requests ", cached: []prSpec{open("o/r", 1)},
			fields: []prFieldSpec{{gid: "901", name: "pull requests", typ: "text", text: "o/r#1"}}},
			&readmodel.PRFieldMismatch{Field: "pull requests", OnlyInField: []string{u("o/r", 1)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := prServer(t, tc.env)
			got, raw := prGet(t, s, "t1")
			if tc.name == "huge value" {
				// 20 of the cache's: o/r#2 is read; o/r#1 is only linked but the value was cut.
				if got == nil || len(got.OnlyLinked) != 0 {
					t.Errorf("huge: %+v", got)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
			if tc.want == nil && strings.Contains(raw, "pr_field_mismatch") {
				t.Errorf("a key came out: %s", raw)
			}
			for _, bad := range []string{`\u001b`, `\u0007`, `\u009b`, `‮`, `\u0000`} {
				if strings.Contains(raw, bad) {
					t.Errorf("control character %s in the output", bad)
				}
			}
		})
	}
}

// The twenty-first only-linked is counted, not listed; closed ones are not counted.
func TestPRFieldAttackMoreLinked(t *testing.T) {
	var linked []prSpec
	for i := 1; i <= 25; i++ {
		linked = append(linked, prSpec{"o/r", i, "open"})
	}
	linked = append(linked, prSpec{"o/r", 99, "closed"})
	s, _ := prServer(t, prEnvSpec{login: true, linked: linked, fields: f1("")})
	got, _ := prGet(t, s, "t1")
	if got == nil || len(got.OnlyLinked) != 20 || got.MoreLinked != 5 {
		t.Fatalf("got %+v", got)
	}
	// exactly 20: no more_linked
	s, _ = prServer(t, prEnvSpec{login: true, linked: linked[:20], fields: f1("")})
	got, _ = prGet(t, s, "t1")
	if got == nil || len(got.OnlyLinked) != 20 || got.MoreLinked != 0 {
		t.Fatalf("20: %+v", got)
	}
}

// 20 and 21 in the field: a 21st (cut) says nothing of only-linked; exactly 20 does.
func TestPRFieldAttackTwentyFirst(t *testing.T) {
	var cached []prSpec
	var parts []string
	for i := 1; i <= 21; i++ {
		cached = append(cached, prSpec{"o/r", i, "open"})
		parts = append(parts, fmt.Sprintf("o/r#%d", i))
	}
	for n, wantLinked := range map[int]bool{20: true, 21: false} {
		s, _ := prServer(t, prEnvSpec{login: true, linked: []prSpec{{"x/y", 1, "open"}}, cached: cached, fields: f1(strings.Join(parts[:n], " "))})
		got, _ := prGet(t, s, "t1")
		if got == nil || len(got.OnlyInField) != 20 || (len(got.OnlyLinked) == 1) != wantLinked {
			t.Errorf("%d in the field: %+v", n, got)
		}
	}
}

// list_tasks (also grouped, and with subtasks) and search_tasks: the key is in the lists'
// rows, never in search_tasks, and it does not change with redact.
func TestPRFieldAttackListTasks(t *testing.T) {
	s, _ := prServer(t, prEnvSpec{login: true, linked: []prSpec{{"o/r", 12, "open"}}, cached: []prSpec{{"o/r", 13, "open"}}, fields: f1("o/r#13")})
	cs := connect(t, s)
	check := func(label string, args map[string]any, wantKey bool) {
		t.Helper()
		var out TasksOutput
		res := call(t, cs, "list_tasks", args, &out)
		if res.IsError {
			t.Fatalf("%s: %s", label, toolError(res))
		}
		var rows []readmodel.TaskSummary
		rows = append(rows, out.Tasks...)
		for _, g := range out.Groups {
			rows = append(rows, g.Tasks...)
		}
		seen := false
		for _, r := range rows {
			if r.GID == "t1" {
				seen = true
				if (r.PRFieldMismatch != nil) != wantKey {
					t.Errorf("%s: t1 %+v", label, r.PRFieldMismatch)
				}
				if wantKey && !reflect.DeepEqual(r.PRFieldMismatch, &readmodel.PRFieldMismatch{Field: "PR", OnlyLinked: []string{u("o/r", 12)}, OnlyInField: []string{u("o/r", 13)}}) {
					t.Errorf("%s: %+v", label, r.PRFieldMismatch)
				}
			} else if r.PRFieldMismatch != nil {
				t.Errorf("%s: %s got %+v", label, r.GID, r.PRFieldMismatch)
			}
		}
		if !seen {
			t.Errorf("%s: t1 not listed", label)
		}
	}
	check("plain", map[string]any{"assignee": "any"}, true)
	check("group_by section", map[string]any{"assignee": "any", "project": "p1", "group_by": "section"}, true)
	check("include_subtasks", map[string]any{"assignee": "any", "project": "p1", "include_subtasks": true}, true)
	check("limit 1 (t1 first or not)", map[string]any{"assignee": "me", "project": "p1", "limit": 5}, true)

	var sr TasksOutput
	call(t, cs, "search_tasks", map[string]any{"query": "ソファ"}, &sr)
	b, _ := json.Marshal(sr)
	if len(sr.Tasks) == 0 || strings.Contains(string(b), "pr_field_mismatch") {
		t.Errorf("search_tasks: %s", b)
	}
}
