package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #313 (design-tests.md 5・7・8・18): the references through list_tasks and update_task
// when things go wrong.

func TestListLinksMissingOnlyWhenTheFilterIsTheState(t *testing.T) {
	ctx := context.Background()
	st := seed(t)
	p, _ := linkProject(t, st)
	cs := connectAsEn(t, deskServer(t, st), "test")
	var w WriteOutput
	for _, g := range []string{"t1", "t2", "t3"} {
		mustCall(t, cs, "update_task", map[string]any{"gid": g, "add_local_projects": []string{p}}, &w)
	}
	// without an assignee, the default (me) does not narrow the references: t3 is u2's
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "asana"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"ソファを買う", "転居届を出す", "電気の契約"}) {
		t.Fatalf("where asana = %v", got)
	}
	// an assignee asked for does narrow them
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "asana", "assignee": "me"}, &list)
	if got := taskNames(list.Tasks); !slices.Equal(got, []string{"ソファを買う", "転居届を出す"}) {
		t.Errorf("assignee me = %v", got)
	}
	// limit counts the local tasks and the references together
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "limit": 3}, &list)
	if len(list.Tasks) != 3 {
		t.Errorf("limit 3 gave %v", taskNames(list.Tasks))
	}
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "limit": 1}, &list)
	if len(list.Tasks) != 1 {
		t.Errorf("limit 1 gave %v", taskNames(list.Tasks))
	}

	// t3 leaves the cache
	if _, err := st.DeleteGoneTasks(ctx, []string{"t3"}); err != nil {
		t.Fatal(err)
	}
	find := func(args map[string]any) (readmodel.TaskSummary, bool) {
		args["project"], args["where"] = "窓口", "asana"
		mustCall(t, cs, "list_tasks", args, &list)
		for _, tk := range list.Tasks {
			if tk.GID == "t3" {
				return tk, true
			}
		}
		return readmodel.TaskSummary{}, false
	}
	tk, ok := find(map[string]any{})
	if !ok || !tk.Missing || !tk.Linked || tk.Link == nil || tk.Name != "電気の契約" {
		t.Fatalf("missing reference = %+v, listed %v", tk, ok)
	}
	if _, ok := find(map[string]any{"completion": "all"}); !ok {
		t.Error("completion all: the missing reference is gone")
	}
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "g1", Name: "急ぎ"}}); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]map[string]any{
		"due_before": {"due_before": "2030-01-01"},
		"due_after":  {"due_after": "2000-01-01"},
		"tag":        {"tag": "急ぎ"},
		"assignee":   {"assignee": "u2"},
		"overdue":    {"overdue": true},
	} {
		res := call(t, cs, "list_tasks", mergeArgs(args, map[string]any{"project": "窓口", "where": "asana"}), &list)
		if res.IsError {
			t.Errorf("%s: %s", name, toolError(res))
			continue
		}
		if slices.ContainsFunc(list.Tasks, func(x readmodel.TaskSummary) bool { return x.GID == "t3" || x.Missing }) {
			t.Errorf("%s: the missing reference is listed", name)
		}
	}
	// where local never has it
	mustCall(t, cs, "list_tasks", map[string]any{"project": "窓口", "where": "local"}, &list)
	if slices.ContainsFunc(list.Tasks, func(x readmodel.TaskSummary) bool { return x.GID == "t3" }) {
		t.Error("where local lists a reference")
	}
	// the task comes back with the cache: the row is the task again
	if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t3", Name: "電気の契約 (新)", Assignee: &asana.Ref{GID: "u2"}, Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
		t.Fatal(err)
	}
	tk, ok = find(map[string]any{})
	if !ok || tk.Missing || tk.Name != "電気の契約 (新)" || tk.Link == nil || tk.Link.ProjectGID != p {
		t.Errorf("after the task is back: %+v listed %v", tk, ok)
	}
}

// The writer that needs approval: the name waits, the references are written at once and
// nothing reaches Asana.
func TestUpdateTaskLinksUnderApproval(t *testing.T) {
	s, st, writes := approvalServer(t)
	p, _ := linkProject(t, st)
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t1", "name": "新しい名前", "add_local_projects": []string{"窓口"}}, &w)
	if w.Sent || !w.AwaitingApproval || !slices.Equal(w.LocalProjectsAdded, []string{p}) {
		t.Errorf("update = %+v", w)
	}
	awaiting, _, err := st.ApprovalCounts(context.Background())
	if err != nil || awaiting != 1 {
		t.Errorf("awaiting = %d, %v", awaiting, err)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, &got)
	if len(got.Task.LocalProjects) != 1 || got.Task.LocalProjects[0].GID != p {
		t.Errorf("local_projects = %+v", got.Task.LocalProjects)
	}
	// only a reference: nothing waits for approval either
	mustCall(t, cs, "update_task", map[string]any{"gid": "t2", "add_local_projects": []string{"窓口"}}, &w)
	if w.AwaitingApproval || !w.LocalOnly {
		t.Errorf("reference only = %+v", w)
	}
	awaiting, _, _ = st.ApprovalCounts(context.Background())
	if awaiting != 1 {
		t.Errorf("awaiting = %d after a reference only, want 1", awaiting)
	}
	if *writes != 0 {
		t.Errorf("Asana got %d writes", *writes)
	}
}

// A reference-only update_task does not push what is waiting in the outbox (design-tests 18).
func TestUpdateTaskLinksOnlyDoesNotPush(t *testing.T) {
	s, st, writes := approvalServer(t)
	s.RequireApproval = false
	linkProject(t, st)
	if err := st.UpdateTaskLocal(context.Background(), "t1", map[string]any{"due_on": "2026-12-24"}, testNow); err != nil {
		t.Fatal(err)
	}
	cs := connectAsEn(t, s, "claude-code")
	var w WriteOutput
	mustCall(t, cs, "update_task", map[string]any{"gid": "t2", "add_local_projects": []string{"窓口"}}, &w)
	if w.Sent || !w.LocalOnly {
		t.Errorf("update = %+v", w)
	}
	if *writes != 0 {
		t.Errorf("Asana got %d writes from a reference-only update", *writes)
	}
	if n := pendingCount(t, st); n != 1 {
		t.Errorf("%d ops pending, want the one that was waiting", n)
	}
	mustCall(t, cs, "update_task", map[string]any{"gid": "t2", "remove_local_projects": []string{"窓口"}}, &w)
	if *writes != 0 || pendingCount(t, st) != 1 {
		t.Errorf("remove pushed: %d writes, %d pending", *writes, pendingCount(t, st))
	}
}

// --read-only refuses it; a refused call writes no reference.
func TestUpdateTaskLinksInputBounds(t *testing.T) {
	st := seed(t)
	p, _ := linkProject(t, st)
	cs := connectAsEn(t, deskServer(t, st), "test")

	many := make([]string, 21)
	for i := range many {
		many[i] = p
	}
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "add_local_projects": many}, "20")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "remove_local_projects": many}, "20")
	wantError(t, cs, "update_task", map[string]any{"gid": "t1", "add_local_projects": []string{p}, "remove_local_projects": []string{p}}, "both")
	for _, g := range []string{"gh:PVTI_1", "local:abc"} {
		wantError(t, cs, "update_task", map[string]any{"gid": g, "add_local_projects": []string{p}})
	}

	// a long name with control characters is cut and cleaned in the error
	evil := strings.Repeat("あ", 100) + "\x1b[2J\x07" + strings.Repeat("x", 100)
	for _, key := range []string{"add_local_projects", "remove_local_projects"} {
		msg := wantError(t, cs, "update_task", map[string]any{"gid": "t1", key: []string{evil}}, "local project not found")
		if strings.ContainsAny(msg, "\x1b\x07") {
			t.Errorf("%s: the error has control characters: %q", key, msg)
		}
		if strings.Contains(msg, strings.Repeat("x", 20)) || len(msg) > 400 {
			t.Errorf("%s: the name is not cut (%d bytes): %q", key, len(msg), msg)
		}
	}
	long := strings.Repeat("y", 500)
	msg := wantError(t, cs, "update_task", map[string]any{"gid": "t1", "add_local_projects": []string{long}})
	if strings.Contains(msg, strings.Repeat("y", 65)) {
		t.Errorf("a name longer than 64 bytes is repeated: %q", msg)
	}
	var got GetTaskOutput
	mustCall(t, cs, "get_task", map[string]any{"gid": "t1", "offline": true}, &got)
	if len(got.Task.LocalProjects) != 0 {
		t.Errorf("a refused call listed it: %+v", got.Task.LocalProjects)
	}
}
