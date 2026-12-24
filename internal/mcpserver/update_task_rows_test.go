package mcpserver

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// What an update of a task queues (Issue #387, openspec/changes/archive/2026-12-25-outbox-core/design-task.md
// 2 章): the entries' kinds, order, payloads and bases, the same however the store writes them.

// editStore is confirmFields with what an update with every argument needs: t1 has the tag
// 古い, the follower u2, is in the projects p1 and p3 and waits for t3, and t2 waits for t1.
func editStore(t *testing.T) *store.Store {
	t.Helper()
	st := confirmFields(t)
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ref := func(g string) *asana.Ref { return &asana.Ref{GID: g} }
	mid, a := "中", "A"
	must(st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "Partner"}, {GID: "u3", Name: "花子"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p2", Name: "家計"}, {GID: "p3", Name: "旅行"}}, "me"))
	must(st.ReplaceSections(ctx, "p2", []asana.Section{{GID: "s21", Name: "先頭"}, {GID: "s22", Name: "次"}}))
	must(st.ReplaceSections(ctx, "p3", []asana.Section{{GID: "s31", Name: "準備"}}))
	must(st.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "急ぎ"}, {GID: "g2", Name: "古い"}}))
	must(st.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", ModifiedAt: time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC),
		Workspace: ref("w1"), Assignee: ref("me"), Tags: []asana.Ref{{GID: "g2", Name: "古い"}}, Followers: []asana.Ref{{GID: "u2", Name: "Partner"}},
		Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}, {Project: ref("p3"), Section: ref("s31")}},
		CustomFields: []asana.CustomField{
			{GID: "cf1", Name: "優先度", ResourceSubtype: "enum", EnumValue: &asana.EnumOption{GID: "o2", Name: mid}, DisplayValue: &mid},
			{GID: "cf4", Name: "PR", ResourceSubtype: "text", TextValue: &a, DisplayValue: &a}}}}))
	for _, d := range [][2]string{{"t1", "t3"}, {"t2", "t1"}} {
		must(st.SetDependencyLocal(ctx, d[0], d[1], true, testNow))
	}
	editSQL(t, st, "DELETE FROM outbox")
	return st
}

func editSQL(t *testing.T, st *store.Store, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

var rowGIDRe = regexp.MustCompile(`local:[0-9A-Za-z-]+`)

// queuedRows are the outbox's entries in order, their local gids numbered as they appear.
func queuedRows(t *testing.T, st *store.Store) []string {
	t.Helper()
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT kind, task_gid, payload, COALESCE(base, ''), COALESCE(base_modified_at, ''), state FROM outbox ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]string{}
	var out []string
	for rows.Next() {
		var kind, task, payload, base, modified, state string
		if err := rows.Scan(&kind, &task, &payload, &base, &modified, &state); err != nil {
			t.Fatal(err)
		}
		line := strings.Join([]string{kind, task, payload, base, modified, state}, " | ")
		out = append(out, rowGIDRe.ReplaceAllStringFunc(line, func(g string) string {
			if seen[g] == "" {
				seen[g] = fmt.Sprintf("local#%d", len(seen)+1)
			}
			return seen[g]
		}))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantRows(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("rows\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// everyArg is an update of t1 with every argument that queues an entry of its own.
func everyArg() map[string]any {
	return map[string]any{"gid": "t1", "name": "新しい名前", "notes": "**説明**", "due_on": "2026-11-25", "start_on": "2026-11-18",
		"assignee": "花子", "completed": true, "liked": true, "resource_subtype": "approval", "approval_status": "approved",
		"add_tags": []string{"急ぎ", "新タグ"}, "remove_tags": []string{"古い"},
		"custom_fields": map[string]any{"優先度": "至急"}, "add_missing_options": true, "append_custom_fields": map[string]string{"PR": "B"},
		"add_dependencies": []string{"t2x"}, "remove_dependencies": []string{"t3"},
		"add_dependents": []string{"t3"}, "remove_dependents": []string{"t2"},
		"add_followers": []string{"me"}, "remove_followers": []string{"Partner"},
		"add_projects": []string{"家計"}, "remove_projects": []string{"旅行"}}
}

func everyArgServer(t *testing.T, requireApproval bool) (*Server, *store.Store, string) {
	t.Helper()
	st := editStore(t)
	if err := st.UpsertTasks(t.Context(), []asana.Task{{GID: "t2x", Name: "先にやること", Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "audit.log")
	log := audit.New("mcp", func() (settings.AuditConfig, error) { return settings.AuditConfig{File: path}, nil })
	st.SetAudit(log)
	return &Server{app: wire.AgentUseCases(st), RequireApproval: requireApproval, Audit: log,
		BackupDir: filepath.Join(t.TempDir(), "backups")}, st, path
}

func TestUpdateTaskWithEveryArgumentQueues(t *testing.T) {
	for _, c := range []struct {
		state   string
		approve bool
	}{{"pending", false}, {"awaiting_approval", true}} {
		t.Run(c.state, func(t *testing.T) {
			s, st, path := everyArgServer(t, c.approve)
			cs := connectEn(t, s)
			var w WriteOutput
			mustCall(t, cs, "update_task", everyArg(), &w)
			if w.AwaitingApproval != c.approve {
				t.Fatalf("answer = %+v", w)
			}
			want := []string{
				`update_task | t1 | {"approval_status":"approved","assignee":"u3","completed":true,"due_on":"2026-11-25","html_notes":"\u003cbody\u003e\u003cstrong\u003e説明\u003c/strong\u003e\u003c/body\u003e","liked":true,"name":"新しい名前","notes":"説明","resource_subtype":"approval","start_on":"2026-11-18"} | {"approval_status":"","assignee":"me","completed":false,"custom_type":"","custom_type_status_option":"","due_on":"2026-11-20","html_notes":"","liked":false,"name":"ソファを買う","notes":"","resource_subtype":"default_task","start_on":""} | 2026-11-13T00:00:00Z`,
				`add_tag | t1 | {"tag":"g1","tag_name":"急ぎ","workspace":"w1"} | {} | `,
				`add_tag | t1 | {"tag":"local#1","tag_name":"新タグ","workspace":"w1"} | {} | `,
				`remove_tag | t1 | {"tag":"g2","tag_name":"古い"} | {} | `,
				`create_enum_option | local#2 | {"field":"cf1","field_name":"優先度","name":"至急","workspace":"w1"} | {} | `,
				`set_custom_field | t1 | {"display":"至急","field":"cf1","field_name":"優先度","type":"enum","value":"local#2"} | {"display":"中","value":"o2"} | 2026-11-13T00:00:00Z`,
				`set_custom_field | t1 | {"append":["B"],"display":"A B","field":"cf4","field_name":"PR","type":"text","value":"A B"} | {"display":"A","value":"A"} | 2026-11-13T00:00:00Z`,
				`add_dependency | t1 | {"dependency":"t2x","dependency_name":"先にやること"} | {} | `,
				`remove_dependency | t1 | {"dependency":"t3","dependency_name":"電気の契約"} | {} | `,
				`add_dependency | t3 | {"dependency":"t1","dependency_name":"新しい名前"} | {} | `,
				`remove_dependency | t2 | {"dependency":"t1","dependency_name":"新しい名前"} | {} | `,
				`add_follower | t1 | {"user":"me","user_name":"Me"} | {} | `,
				`remove_follower | t1 | {"user":"u2","user_name":"Partner"} | {} | `,
				`add_project | t1 | {"project":"p2","project_name":"家計","section":"s21"} | {} | `,
				`remove_project | t1 | {"project":"p3","project_name":"旅行","section":"s31"} | {} | `,
			}
			var wantLines []string // the record: one queued line an entry, in order
			for i := range want {
				wantLines = append(wantLines, fmt.Sprint("queued ", i))
				want[i] += " | " + c.state
			}
			wantRows(t, queuedRows(t, st), want)
			var lines []string
			first := 0.0
			for _, l := range auditLines(t, path) {
				op, _ := l["op"].(float64)
				if first == 0 {
					first = op
				}
				lines = append(lines, fmt.Sprint(l["event"], " ", op-first))
			}
			wantRows(t, lines, wantLines)
			if !c.approve {
				return
			}
			rec, err := st.GetApprovalRecord(t.Context(), w.ApprovalID)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Summary != "approval_status, assignee, complete…: 新しい名前 ほか 3 件" || rec.Fingerprint == "" {
				t.Errorf("summary %q, fingerprint %q", rec.Summary, rec.Fingerprint)
			}
		})
	}
}

// A batch's update queues the same entries as update_task does for its fields.
func TestBatchUpdateQueues(t *testing.T) {
	s, st, _ := everyArgServer(t, false)
	cs := connectEn(t, s)
	mustCall(t, cs, "write_batch", map[string]any{"writes": []any{map[string]any{"op": "update_task", "args": map[string]any{
		"gid": "t1", "name": "新しい名前", "due_on": "2026-11-25", "completed": true,
		"custom_fields": map[string]any{"優先度": "高"}, "append_custom_fields": map[string]any{"PR": "B"}}}}}, nil)
	wantRows(t, queuedRows(t, st), []string{
		`update_task | t1 | {"completed":true,"due_on":"2026-11-25","name":"新しい名前"} | {"completed":false,"due_on":"2026-11-20","name":"ソファを買う"} | 2026-11-13T00:00:00Z | pending`,
		`set_custom_field | t1 | {"display":"高","field":"cf1","field_name":"優先度","type":"enum","value":"o1"} | {"display":"中","value":"o2"} | 2026-11-13T00:00:00Z | pending`,
		`set_custom_field | t1 | {"append":["B"],"display":"A B","field":"cf4","field_name":"PR","type":"text","value":"A B"} | {"display":"A","value":"A"} | 2026-11-13T00:00:00Z | pending`,
	})
}
