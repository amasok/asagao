package mcpserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

const mcpBriefTable = `<table><tr><td>予算</td><td>100万</td></tr></table>`

// getBrief is get_project's brief (Issue #314: get_project_brief was merged into it).
func getBrief(t *testing.T, cs *mcp.ClientSession, project string) BriefOutput {
	t.Helper()
	var p ProjectOutput
	if msg := toolError(call(t, cs, "get_project", map[string]any{"project": project}, &p)); msg != "" {
		t.Fatal(msg)
	}
	if p.Brief == nil {
		t.Fatalf("get_project has no brief: %+v", p)
	}
	return *p.Brief
}

// #60: get_project's brief gives the body with its table as an asana-html block; giving
// it back unchanged queues nothing, an edit around the block keeps the table, and delete
// queues the delete.
func TestProjectBriefTools(t *testing.T) {
	st := seedProjects(t)
	ctx := context.Background()
	if err := st.SaveProjectOverview(ctx, "p1", nil, store.BriefAvailable,
		&asana.ProjectBrief{GID: "b1", Title: "目的", Text: "年内", HTMLText: "<body>年内\n" + mcpBriefTable + "</body>"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	b := getBrief(t, cs, "新居")
	// the body as get_project_brief made it (markdowns.brief, asana-html kept)
	if b.State != "available" || b.Title != "目的" || b.Pending || !strings.Contains(b.Markdown, "```asana-html\n"+mcpBriefTable+"\n```") ||
		b.Markdown != newMarkdowns().brief("", "<body>年内\n"+mcpBriefTable+"</body>", "年内") {
		t.Fatalf("brief = %+v", b)
	}
	var w ProjectWriteOutput
	call(t, cs, "update_project_brief", map[string]any{"project": "新居", "markdown": b.Markdown}, &w)
	if ops, _ := st.ListOps(ctx); len(ops) != 0 || w.Note != "no change" {
		t.Fatalf("unchanged body queued: %+v %+v", ops, w)
	}
	md := strings.Replace(b.Markdown, "年内", "春まで", 1)
	if msg := toolError(call(t, cs, "update_project_brief", map[string]any{"project": "新居", "markdown": md, "title": "計画"}, &w)); msg != "" {
		t.Fatal(msg)
	}
	ops, _ := st.ListOps(ctx)
	if len(ops) != 1 || ops[0].Kind != store.OpUpdateBrief || ops[0].Payload["title"] != "計画" ||
		!strings.Contains(ops[0].Payload["html_text"].(string), mcpBriefTable) || w.Sent == nil || *w.Sent {
		t.Fatalf("ops = %+v out %+v", ops, w)
	}
	if b := getBrief(t, cs, "新居"); b.State != "available" || !b.Pending || !strings.Contains(b.Markdown, "春まで") {
		t.Fatalf("edited brief = %+v", b)
	}
	call(t, cs, "update_project_brief", map[string]any{"project": "新居", "delete": true}, &w)
	if ops, _ := st.ListOps(ctx); len(ops) != 1 || ops[0].Payload["delete"] != true {
		t.Fatalf("after delete: %+v", ops)
	}
	if b := getBrief(t, cs, "新居"); b.State != "none" || !b.Pending || b.Markdown != "" {
		t.Fatalf("after delete: %+v", b)
	}
}

// Issue #314: get_project's brief has a state whatever the project has: none, available,
// unavailable, or empty when the overview was not fetched.
func TestGetProjectBriefState(t *testing.T) {
	for _, tc := range []struct {
		state string // "" not fetched
		want  string
	}{
		{"", "empty"},
		{store.BriefNone, "none"},
		{store.BriefUnavailable, "unavailable"},
		{store.BriefAvailable, "available"},
	} {
		st := seedProjects(t)
		ctx := context.Background()
		if tc.state != "" {
			var brief *asana.ProjectBrief
			if tc.state == store.BriefAvailable {
				brief = &asana.ProjectBrief{GID: "b1", Title: "目的", Text: "年内"}
			}
			if err := st.SaveProjectOverview(ctx, "p1", nil, tc.state, brief, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
		b := getBrief(t, cs, "新居")
		if b.State != tc.want || (tc.want == "available") != (b.Markdown == "年内") {
			t.Errorf("%q: brief = %+v", tc.state, b)
		}
	}
}

// Issue #314: get_project_brief is no tool any more: a call of it says where its brief is
// (get_project), also by its name with --tool-prefix, and --tools refuses its name.
func TestGetProjectBriefRetired(t *testing.T) {
	st := seedProjects(t)
	for _, prefix := range []string{"", "asagao_"} {
		p, err := ParseToolPrefix(prefix)
		if err != nil {
			t.Fatal(err)
		}
		cs := connectEn(t, &Server{app: wire.AgentUseCases(st), ToolPrefix: p})
		msg := toolError(call(t, cs, prefix+"get_project_brief", map[string]any{"project": "新居"}, nil))
		if !strings.Contains(msg, "merged into "+prefix+"get_project:") || !strings.Contains(msg, "brief.state") {
			t.Errorf("%q: %q", prefix, msg)
		}
	}
	if _, err := ParseToolSet([]string{"core,get_project_brief"}); err == nil || !strings.Contains(err.Error(), "get_project") {
		t.Errorf("--tools get_project_brief: %v", err)
	}
}

// Refused: nothing to do, delete with a body, a broken asana-html block, and the brief
// while Asana refuses it in the workspace.
func TestProjectBriefToolRefuses(t *testing.T) {
	st := seedProjects(t)
	ctx := context.Background()
	_ = st.SaveProjectOverview(ctx, "p1", nil, store.BriefNone, nil, time.Now())
	cs := connectEn(t, &Server{app: wire.AgentUseCases(st)})
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"project": "新居"}, "nothing to update"},
		{map[string]any{"project": "新居", "delete": true, "title": "x"}, "delete"},
		{map[string]any{"project": "新居", "markdown": "```asana-html\n<script></script>\n```"}, "asana-html"},
		{map[string]any{"project": "新居", "delete": true}, "has no brief"},
	} {
		if msg := toolError(call(t, cs, "update_project_brief", tc.args, nil)); !strings.Contains(msg, tc.want) {
			t.Errorf("%v: %q, want %q", tc.args, msg, tc.want)
		}
	}
	_ = st.RecordPlanRefusal(ctx, plan.ProjectBrief, "w1", testNow)
	if msg := toolError(call(t, cs, "update_project_brief", map[string]any{"project": "新居", "title": "x"}, nil)); !strings.Contains(msg, "project briefs") {
		t.Errorf("refused workspace: %q", msg)
	}
	if ops, _ := st.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued: %+v", ops)
	}
}
