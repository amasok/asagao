package mcpserver

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// The dry runs of delete_tag, delete_section, delete_time_entry and delete_attachment
// (Issue #216, design.md 5 章).

// seedDeletes is seed with what the four tools delete: tag g1 on t1 and t2 (t2 is done),
// an empty section s3 in p1, project p2 with its only section s9, an entry e1 on t1 and
// attachment a1 of t1 (downloaded). A second workspace w2 keeps the tools offered while a
// 402 is recorded in w1.
func seedDeletes(t *testing.T) *store.Store {
	t.Helper()
	st := seed(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w1 := &asana.Ref{GID: "w1"}
	must(st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}, {GID: "w2", Name: "WS2"}}))
	must(st.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "急ぎ", Color: "dark-red", Workspace: w1}}))
	tag := []asana.Ref{{GID: "g1", Name: "急ぎ"}}
	in := func(sec string) []asana.Membership {
		return []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: sec}}}
	}
	must(st.UpsertTasks(ctx, []asana.Task{
		{GID: "t1", Name: "ソファを買う", DueOn: "2026-11-20", Assignee: &asana.Ref{GID: "me"}, Workspace: w1, Memberships: in("s1"), Tags: tag},
		{GID: "t2", Name: "転居届を出す", Completed: true, Assignee: &asana.Ref{GID: "me"}, Workspace: w1, Memberships: in("s2"), Tags: tag},
	}))
	must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}, {GID: "s3", Name: "保留"}}))
	must(st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p2", Name: "小さな", Members: []asana.Ref{{GID: "me"}}}}, "me"))
	must(st.ReplaceSections(ctx, "p2", []asana.Section{{GID: "s9", Name: "ひとつ"}}))
	must(st.ReplaceTimeEntries(ctx, "t1", []asana.TimeEntry{{GID: "e1", DurationMinutes: 90, EnteredOn: "2026-11-12",
		CreatedBy: &asana.Ref{GID: "me", Name: "Me"}}}, testNow))
	must(st.ReplaceAttachments(ctx, "t1", []asana.Attachment{{GID: "a1", Name: "見積もり.pdf", Host: "asana", Size: 120345,
		CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}}))
	must(st.SetAttachmentPath(ctx, "a1", "/tmp/secret/a1-見積もり.pdf"))
	return st
}

// dbDump is every row of every table of the store at path, to tell that nothing was
// written (the outbox, the cache, the desk and its activity alike).
func dbDump(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	var b strings.Builder
	for _, tb := range tables {
		rs, err := db.Query(`SELECT * FROM "` + tb + `"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rs.Columns()
		for rs.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rs.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%s %v\n", tb, vals)
		}
		rs.Close()
	}
	return b.String()
}

// deleteDryRunServer is a server over st online with a made-up Asana that records every
// request.
func deleteDryRunServer(t *testing.T, st *store.Store) (*Server, *deskAsana) {
	a := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(a.syncer(st), nil)
	return s, a
}

// A dry run writes nothing (no row of the store changes, nothing is queued) and asks
// Asana nothing, and returns what would be deleted in the shape of design.md 5.1.
func TestDeleteDryRunsWriteNothing(t *testing.T) {
	st := seedDeletes(t)
	s, a := deleteDryRunServer(t, st)
	cs := connectAsEn(t, s, "claude-code")
	before := dbDump(t, st.Path())
	reqs := len(a.requests())
	check := func(tool string) {
		t.Helper()
		if after := dbDump(t, st.Path()); after != before {
			t.Errorf("%s dry run changed the store", tool)
		}
		if got := a.requests(); len(got) != reqs {
			t.Errorf("%s dry run asked Asana: %v", tool, got[reqs:])
		}
	}

	var tg DeleteTagOutput
	mustCall(t, cs, "delete_tag", map[string]any{"tag": "急ぎ", "dry_run": true}, &tg)
	check("delete_tag")
	if !tg.DryRun || tg.Sent || tg.Tag == nil || tg.Tag.GID != "g1" || tg.Tag.Name != "急ぎ" || tg.Tag.Total != 2 || tg.Tag.Open != 1 ||
		!strings.Contains(tg.Note, "Nothing was deleted") || !strings.Contains(tg.Note, "2 tasks in the cache (1 open)") {
		t.Errorf("delete_tag dry run = %+v (tag %+v)", tg, tg.Tag)
	}

	var sec DeleteSectionOutput
	mustCall(t, cs, "delete_section", map[string]any{"project": "新居", "section": "保留", "dry_run": true}, &sec)
	check("delete_section")
	if !sec.DryRun || sec.Sent || sec.LocalOnly || sec.Section == nil || sec.Section.GID != "s3" || sec.Section.Name != "保留" ||
		sec.Section.ProjectGID != "p1" || sec.Section.Project != "[家族]新居プロジェクト" || !strings.Contains(sec.Note, "Nothing was deleted") {
		t.Errorf("delete_section dry run = %+v (section %+v)", sec, sec.Section)
	}

	var te DeleteTimeEntryOutput
	mustCall(t, cs, "delete_time_entry", map[string]any{"gid": "e1", "dry_run": true}, &te)
	check("delete_time_entry")
	if !te.DryRun || te.Sent || te.TaskGID != "t1" || te.TimeEntry == nil || te.TimeEntry.GID != "e1" || te.TimeEntry.TaskGID != "t1" ||
		te.TimeEntry.DurationMinutes != 90 || te.TimeEntry.Duration != "1h30m" || te.TimeEntry.EnteredOn != "2026-11-12" ||
		!strings.Contains(te.Note, "Nothing was deleted") {
		t.Errorf("delete_time_entry dry run = %+v (entry %+v)", te, te.TimeEntry)
	}

	var at DeleteAttachmentOutput
	res := call(t, cs, "delete_attachment", map[string]any{"gid": "a1", "dry_run": true}, &at)
	check("delete_attachment")
	if res.IsError || !at.DryRun || at.Sent || at.TaskGID != "t1" || at.Attachment == nil || at.Attachment.GID != "a1" ||
		at.Attachment.Name != "見積もり.pdf" || at.Attachment.Size != 120345 || at.Attachment.Host != "asana" ||
		!strings.Contains(at.Note, "Nothing was deleted") {
		t.Errorf("delete_attachment dry run = %+v (attachment %+v)", at, at.Attachment)
	}
	// Where the file was downloaded is not told (get_task's attachments without local_path).
	if b := fmt.Sprint(res.StructuredContent); strings.Contains(b, "local_path") || strings.Contains(b, "/tmp/secret") {
		t.Errorf("delete_attachment dry run tells the local path: %s", b)
	}

	// The same calls without dry_run delete, as before.
	mustCall(t, cs, "delete_tag", map[string]any{"tag": "急ぎ"}, &tg)
	if tg.DryRun || tg.Tag != nil {
		t.Errorf("delete_tag = %+v, want no dry run output", tg)
	}
	mustCall(t, cs, "delete_section", map[string]any{"project": "新居", "section": "保留"}, &sec)
	mustCall(t, cs, "delete_time_entry", map[string]any{"gid": "e1"}, &te)
	mustCall(t, cs, "delete_attachment", map[string]any{"gid": "a1"}, &at)
	if dbDump(t, st.Path()) == before {
		t.Error("the deletes changed nothing")
	}
}

// A dry run checks what the delete checks, with the same error, and writes nothing either
// (design.md 5.2).
func TestDeleteDryRunsFailAsTheDelete(t *testing.T) {
	st := seedDeletes(t)
	ctx := context.Background()
	for _, f := range []string{plan.Tags, plan.Sections, plan.TimeTracking} {
		if err := st.RecordPlanRefusal(ctx, f, "w1", testNow.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	s, a := deleteDryRunServer(t, st)
	cs := connectAsEn(t, s, "claude-code")
	// A local project whose send to Asana is under way cannot be written.
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "送り中", "local_only": true}, &p)
	var w WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": p.ProjectGID, "name": "二つ目"}, &w)
	if _, err := st.DeskClaimProjectSend(ctx, p.ProjectGID, desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	before := dbDump(t, st.Path())
	reqs := len(a.requests())

	for _, c := range []struct {
		name, tool string
		args       map[string]any
		want       string
	}{
		{"no tag", "delete_tag", map[string]any{"tag": "ない"}, ""},
		{"tag plan", "delete_tag", map[string]any{"tag": "急ぎ"}, "plan"},
		{"no section", "delete_section", map[string]any{"project": "新居", "section": "ない"}, ""},
		{"local project being sent", "delete_section", map[string]any{"project": p.ProjectGID, "section": w.SectionGID}, ""},
		{"no entry", "delete_time_entry", map[string]any{"gid": "e9"}, ""},
		{"no attachment", "delete_attachment", map[string]any{"gid": "a9"}, ""},
	} {
		dry := map[string]any{"dry_run": true}
		for k, v := range c.args {
			dry[k] = v
		}
		got := wantError(t, cs, c.tool, dry, c.want)
		real := wantError(t, cs, c.tool, c.args, c.want)
		if got != real {
			t.Errorf("%s: dry run error %q, delete error %q", c.name, got, real)
		}
	}
	// The section of p1 is refused by the plan once it is empty: s3 is.
	got := wantError(t, cs, "delete_section", map[string]any{"project": "新居", "section": "保留", "dry_run": true}, "plan")
	if real := wantError(t, cs, "delete_section", map[string]any{"project": "新居", "section": "保留"}, "plan"); got != real {
		t.Errorf("section plan: dry run error %q, delete error %q", got, real)
	}
	got = wantError(t, cs, "delete_time_entry", map[string]any{"gid": "e1", "dry_run": true}, "plan")
	if real := wantError(t, cs, "delete_time_entry", map[string]any{"gid": "e1"}, "plan"); got != real {
		t.Errorf("entry plan: dry run error %q, delete error %q", got, real)
	}
	if dbDump(t, st.Path()) != before {
		t.Error("a refused delete or dry run changed the store")
	}
	if got := a.requests(); len(got) != reqs {
		t.Errorf("asked Asana: %v", got[reqs:])
	}
}

// An Asana section with a task, or the last of its project, is refused by the dry run as
// by the delete (no 402 recorded, so the plan check passes and the store's check decides).
func TestDeleteSectionDryRunNotEmptyAndLast(t *testing.T) {
	st := seedDeletes(t)
	s, a := deleteDryRunServer(t, st)
	cs := connectAsEn(t, s, "claude-code")
	before := dbDump(t, st.Path())
	reqs := len(a.requests())
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"section with tasks", map[string]any{"project": "新居", "section": "家具"}, `section "家具" (1 task)`},
		{"last section", map[string]any{"project": "小さな", "section": "ひとつ"}, "last section"},
	} {
		dry := map[string]any{"dry_run": true}
		for k, v := range c.args {
			dry[k] = v
		}
		got := wantError(t, cs, "delete_section", dry, c.want)
		if real := wantError(t, cs, "delete_section", c.args, c.want); got != real {
			t.Errorf("%s: dry run error %q, delete error %q", c.name, got, real)
		}
	}
	if dbDump(t, st.Path()) != before {
		t.Error("a refused delete or dry run changed the store")
	}
	if got := a.requests(); len(got) != reqs {
		t.Errorf("asked Asana: %v", got[reqs:])
	}
}

// The dry run of a section of a local project says it is local-only, and writes nothing
// on the desk (no activity, no change of its revision).
func TestDeleteSectionDryRunLocalOnly(t *testing.T) {
	st := seed(t)
	cs := connectAsEn(t, deskServer(t, st), "claude-code")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": "ブログ", "local_only": true}, &p)
	var w WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": "ブログ", "name": "下書き"}, &w)
	before := dbDump(t, st.Path())
	var out DeleteSectionOutput
	mustCall(t, cs, "delete_section", map[string]any{"project": "ブログ", "section": "下書き", "dry_run": true}, &out)
	if !out.DryRun || !out.LocalOnly || out.Sent || out.Section == nil || out.Section.GID != w.SectionGID || !gid.IsDesk(out.Section.GID) ||
		out.Section.Name != "下書き" || out.Section.ProjectGID != p.ProjectGID || out.Section.Project != "ブログ" ||
		!strings.Contains(out.Note, "local-only") {
		t.Errorf("dry run = %+v (section %+v)", out, out.Section)
	}
	if dbDump(t, st.Path()) != before {
		t.Error("the dry run changed the store")
	}
	// Its only section left is refused as the delete refuses it.
	mustCall(t, cs, "delete_section", map[string]any{"project": "ブログ", "section": "下書き"}, &out)
	if out.DryRun || !out.LocalOnly {
		t.Errorf("delete = %+v", out)
	}
	var sections struct {
		Project struct {
			Sections []struct{ Name string } `json:"sections"`
		} `json:"project"`
	}
	mustCall(t, cs, "get_project", map[string]any{"project": p.ProjectGID}, &sections)
	if len(sections.Project.Sections) != 1 {
		t.Fatalf("sections = %+v", sections.Project.Sections)
	}
	last := sections.Project.Sections[0].Name
	got := wantError(t, cs, "delete_section", map[string]any{"project": "ブログ", "section": last, "dry_run": true})
	if real := wantError(t, cs, "delete_section", map[string]any{"project": "ブログ", "section": last}); got != real {
		t.Errorf("last local section: dry run error %q, delete error %q", got, real)
	}
}

// require_confirm does not take the four deletes: they are deleted without a confirm
// token, and their dry runs return none (design.md 5.3).
func TestDeletesNeedNoConfirmToken(t *testing.T) {
	st := seedDeletes(t)
	s := deskServer(t, st)
	s.RequireConfirm = true
	cs := connectAsEn(t, s, "claude-code")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"delete_tag", map[string]any{"tag": "急ぎ"}},
		{"delete_section", map[string]any{"project": "新居", "section": "保留"}},
		{"delete_time_entry", map[string]any{"gid": "e1"}},
		{"delete_attachment", map[string]any{"gid": "a1"}},
	} {
		dry := map[string]any{"dry_run": true}
		for k, v := range c.args {
			dry[k] = v
		}
		var out struct {
			Confirm string `json:"confirm"`
			DryRun  bool   `json:"dry_run"`
		}
		mustCall(t, cs, c.tool, dry, &out)
		if !out.DryRun || out.Confirm != "" {
			t.Errorf("%s dry run = %+v, want no confirm token", c.tool, out)
		}
		mustCall(t, cs, c.tool, c.args, nil)
	}
	want := []string{"delete_tag:g1", "delete_section:s3", "delete_time_entry:t1", "delete_attachment:t1"}
	if got := mcpOpKinds(t, st); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("outbox = %v, want %v", got, want)
	}
}

// The four tools say dry_run in their input and their description.
func TestDeleteDryRunDescribed(t *testing.T) {
	cs := connect(t, &Server{app: wire.AgentUseCases(seedDeletes(t))})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		tools[tool.Name] = tool
	}
	for _, name := range []string{"delete_tag", "delete_section", "delete_time_entry", "delete_attachment"} {
		tool := tools[name]
		if tool == nil {
			t.Fatalf("%s not offered", name)
		}
		if !strings.Contains(tool.Description, "dry_run") {
			t.Errorf("%s description lacks dry_run: %s", name, tool.Description)
		}
		if b := fmt.Sprint(tool.InputSchema); !strings.Contains(b, "dry_run") {
			t.Errorf("%s input lacks dry_run: %s", name, b)
		}
	}
}
