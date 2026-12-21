package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for the references with the other features (Issue #313 stage 2,
// design-tests.md 11・12・17): a project's list by where, send --dry-run with and without
// --include-links, and the hook through `asagao hook allow-local-only`.

func listGIDs(t *testing.T, args ...string) []string {
	t.Helper()
	out, _ := mustRun(t, append([]string{"--json", "task", "list"}, args...)...)
	var gids []string
	for _, s := range decode[[]readmodel.TaskSummary](t, out) {
		gids = append(gids, s.GID)
	}
	return gids
}

func has(gids []string, g string) bool {
	for _, x := range gids {
		if x == g {
			return true
		}
	}
	return false
}

// A local project's list shows the references with where asana (and all, and by default),
// not with where local; github is refused.
func TestLinksListWhere(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "窓口", "--local-only")
	mustRun(t, "task", "create", "手元のメモ", "--local-only", "--project", "窓口")
	mustRun(t, "task", "link", "t1", "--project", "窓口")

	for _, c := range []struct {
		where         []string
		link, own, ok bool
	}{
		{nil, true, true, true},
		{[]string{"--where", "asana"}, true, false, true},
		{[]string{"--where", "ASANA"}, true, false, true},
		{[]string{"--where", "all"}, true, true, true},
		{[]string{"--where", "local"}, false, true, true},
	} {
		args := append([]string{"--project", "窓口"}, c.where...)
		out, _, err := runCLISplit(t, append([]string{"--json", "task", "list"}, args...)...)
		if err != nil {
			if c.ok {
				t.Errorf("%v: %v", c.where, err)
			}
			continue
		}
		var gids []string
		for _, s := range decode[[]readmodel.TaskSummary](t, out) {
			gids = append(gids, s.GID)
		}
		if has(gids, "t1") != c.link {
			t.Errorf("where %v: reference listed = %v, want %v (%v)", c.where, has(gids, "t1"), c.link, gids)
		}
		if (len(gids) > 1 || (len(gids) == 1 && gids[0] != "t1")) != c.own {
			t.Errorf("where %v: own task listed = %v, want %v (%v)", c.where, !c.own, c.own, gids)
		}
	}
	if _, _, err := runCLISplit(t, "task", "list", "--project", "窓口", "--where", "github"); err == nil {
		t.Error("where github was taken for a local project")
	}
	// a reference is never a local task: where local with a filter that only local ones have
	if has(listGIDs(t, "--project", "窓口", "--where", "local"), "t1") {
		t.Error("where local listed the reference")
	}
}

// project send --dry-run changes nothing (links stay, no queued write), with and without
// --include-links, and says what it would do with the references.
func TestLinksSendDryRunCLI(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "窓口", "--local-only")
	mustRun(t, "task", "create", "手元のメモ", "--local-only", "--project", "窓口")
	mustRun(t, "task", "link", "t1", "t2", "--project", "窓口")
	for _, include := range []bool{false, true} {
		args := []string{"--json", "project", "send", "窓口", "--dry-run"}
		if include {
			args = append(args, "--include-links")
		}
		out, errOut, err := runCLISplit(t, args...)
		if err != nil {
			t.Fatalf("include=%v: %v\n%s%s", include, err, out, errOut)
		}
		if !strings.Contains(out, `"links":2`) && !strings.Contains(out, `"links": 2`) {
			t.Errorf("include=%v: the preview does not count 2 references:\n%s", include, out)
		}
		if got := strings.Contains(out, `"links_included":true`) || strings.Contains(out, `"links_included": true`); got != include {
			t.Errorf("include=%v: links_included = %v\n%s", include, got, out)
		}
		if got := strings.Contains(out, `"add_project"`); got != include {
			t.Errorf("include=%v: add_project planned = %v\n%s", include, got, out)
		}
		if !has(listGIDs(t, "--project", "窓口", "--where", "asana"), "t1") ||
			!has(listGIDs(t, "--project", "窓口", "--where", "asana"), "t2") {
			t.Errorf("include=%v: a dry run took the references off", include)
		}
	}
	// the text form says so too
	text, _ := mustRun(t, "project", "send", "窓口", "--dry-run", "--include-links")
	if !strings.Contains(text, "add_project") && !strings.Contains(text, "2") {
		t.Errorf("text preview:\n%s", text)
	}
	// offline (no token), the real send fails and the references stay
	if _, _, err := runCLISplit(t, "project", "send", "窓口", "--include-links"); err == nil {
		t.Log("project send succeeded offline?")
	}
	if !has(listGIDs(t, "--project", "窓口", "--where", "asana"), "t1") {
		t.Error("a failed send took the references off")
	}
}

// The hook with update_task of local projects only (design-tests.md 17), through the command.
func TestLinksHookViaCommand(t *testing.T) {
	const asana = "1209000000000001"
	allowed := func(tool, raw string) bool {
		out := runHook(t, `{"hook_event_name":"PreToolUse","tool_name":"`+tool+`","tool_input":`+raw+`}`)
		return strings.Contains(out, `"allow"`)
	}
	tool := "mcp__asana__update_task"
	for raw, want := range map[string]bool{
		`{"gid":"` + asana + `","add_local_projects":["窓口"]}`:                                    true,
		`{"gid":"` + asana + `","remove_local_projects":["窓口"],"add_local_projects":["x"]}`:      true,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"completed":true}`:                   false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"name":"x"}`:                         false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"Completed":true}`:                   false,
		`{"gid":"` + asana + `","ADD_LOCAL_PROJECTS":["窓口"]}`:                                    false,
		`{"gid":"` + asana + `","Add_Local_Projects":["窓口"]}`:                                    false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"add_local_projects":["x"]}`:         false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"completed":false,"completed":true}`: false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"completed":true,"completed":false}`: false,
		`{"gid":"` + asana + `","add_local_projects":"窓口"}`:                                      false,
		`{"gid":"` + asana + `","add_local_projects":[1]}`:                                       false,
		`{"gid":"` + asana + `","add_local_projects":null}`:                                      false,
		`{"gid":"` + asana + `"}`:                false,
		`{"add_local_projects":["窓口"]}`:          false,
		`{"gid":"","add_local_projects":["窓口"]}`: false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"custom_fields":{"a":"b"}}`: false,
		`{"gid":"` + asana + `","add_local_projects":["窓口"],"dry_run":false}`:           false,
	} {
		if got := allowed(tool, raw); got != want {
			t.Errorf("%s: allowed = %v, want %v", raw, got, want)
		}
	}
	// the name of the tool in another spelling or by another server is not the rule's
	for _, name := range []string{"mcp__asana__UPDATE_TASK", "mcp__ASANA__update_task", "mcp__other__update_task",
		"mcp__asana__update_task ", "mcp__asana__update_tasks"} {
		if allowed(name, `{"gid":"`+asana+`","add_local_projects":["窓口"]}`) {
			t.Errorf("%q was allowed", name)
		}
	}
}
