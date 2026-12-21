package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// send_to_asana of a local project with references (Issue #313 stage 2, design-tests.md
// 11): dry_run counts them, says whether include_links would put them in the new project,
// and writes nothing; a send that cannot reach Asana leaves them where they are.
func TestAttackSendToAsanaLinksDryRun(t *testing.T) {
	st := seed(t)
	p, _ := linkProject(t, st)
	ctx := context.Background()
	if _, err := st.DeskLink(ctx, []string{"t1", "t2"}, p, "", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, deskServer(t, st), "test")
	before := pendingCount(t, st)
	for _, include := range []bool{false, true, false} {
		var out SendToAsanaOutput
		mustCall(t, cs, "send_to_asana", map[string]any{"gid": p, "dry_run": true, "include_links": include}, &out)
		if out.DryRun == nil || out.DryRun.Links != 2 || out.DryRun.LinksIncluded != include {
			t.Fatalf("include_links=%v: dry run = %+v", include, out.DryRun)
		}
		if out.Sent || len(out.LinksAdded) != 0 || out.LinksDropped != 0 {
			t.Errorf("include_links=%v: a dry run reports a send: %+v", include, out)
		}
		links, err := st.DeskLinksOf(ctx, p)
		if err != nil || len(links) != 2 {
			t.Fatalf("include_links=%v: references after the dry run: %+v, %v", include, links, err)
		}
		if n := pendingCount(t, st); n != before {
			t.Errorf("include_links=%v: a dry run queued %d write(s)", include, n-before)
		}
	}
	// the wrong type is refused before anything is read
	for _, v := range []any{"true", 1, []any{true}, map[string]any{}} {
		res := call(t, cs, "send_to_asana", map[string]any{"gid": p, "dry_run": true, "include_links": v}, nil)
		if !res.IsError {
			t.Errorf("include_links=%v (%T) was taken", v, v)
		}
	}
	// no Asana to reach: the send fails, the references stay
	call(t, cs, "send_to_asana", map[string]any{"gid": p, "include_links": true}, nil)
	if links, err := st.DeskLinksOf(ctx, p); err != nil || len(links) != 2 {
		t.Errorf("references after a send that could not go: %+v, %v", links, err)
	}
	// include_links with a task: it means nothing there, and must not make it do more
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "手元", "local_only": true}, &w)
	res := call(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "project": "p1", "dry_run": true, "include_links": true}, nil)
	_ = res
	if n := pendingCount(t, st); n != before {
		t.Errorf("a task's dry run queued %d write(s)", n-before)
	}
	var _ app.DeskSendPreview
}

// list_tasks of a local project: where asana shows the references, where local does not
// (design-tests.md 12).
func TestAttackListTasksLocalProjectWhere(t *testing.T) {
	st := seed(t)
	p, _ := linkProject(t, st)
	if _, err := st.DeskLink(context.Background(), []string{"t1"}, p, "", desk.ByTUI, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, deskServer(t, st), "test")
	type listed struct {
		Tasks []struct {
			GID string `json:"gid"`
		} `json:"tasks"`
	}
	contains := func(where string) (link bool, n int) {
		args := map[string]any{"project": p}
		if where != "" {
			args["where"] = where
		}
		var out listed
		res := call(t, cs, "list_tasks", args, &out)
		if res.IsError {
			return false, -1
		}
		for _, x := range out.Tasks {
			if x.GID == "t1" {
				link = true
			}
		}
		return link, len(out.Tasks)
	}
	if l, n := contains("asana"); !l || n != 1 {
		t.Errorf("where asana: reference %v, %d tasks; want only the reference", l, n)
	}
	if l, n := contains("local"); l || n != 2 {
		t.Errorf("where local: reference %v, %d tasks; want the 2 local tasks only", l, n)
	}
	if l, n := contains("all"); !l || n != 3 {
		t.Errorf("where all: reference %v, %d tasks; want 3", l, n)
	}
	if l, n := contains("github"); n != -1 || l {
		t.Errorf("where github was taken for a local project (%d tasks)", n)
	}
}
