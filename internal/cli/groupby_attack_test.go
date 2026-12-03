package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/store"
)

// editGroupByStore opens the store groupByCLIEnv made, lets fn change it, and closes it.
func editGroupByStore(t *testing.T, fn func(ctx context.Context, st *store.Store)) {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	fn(ctx, st)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func hasRawControl(s string) bool {
	for _, r := range s {
		if r == '\x1b' || r == '\x07' || r == '\x00' || r == '\r' || (r < 0x20 && r != '\n' && r != '\t') || (r >= 0x7f && r < 0xa0) {
			return true
		}
	}
	return false
}

// Names with terminal control characters (field, option, assignee, section) never reach the
// text output or the error message raw.
func TestGroupByControlCharsSanitized(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		evil := "\x1b]0;pwn\x07\x1b[31m"
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		must(st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具" + evil}, {GID: "s2", Name: "手続き"}}))
		f := asana.CustomField{GID: "cf", Name: "作業" + evil, ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{
			{GID: "a", Name: "未着手" + evil, Color: "red"}, {GID: "b", Name: "進行中"},
		}}
		ro := asana.CustomField{GID: "ro", Name: "承認" + evil, ResourceSubtype: "enum", IsValueReadOnly: true, EnumOptions: []asana.EnumOption{{GID: "y", Name: "済"}}}
		must(st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}, {CustomField: ro}}))
		must(st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: "Partner" + evil}}))
		// an option the project does not know: its name comes from the task's display value
		ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
		must(st.UpsertTasks(ctx, []asana.Task{{GID: "t9", Name: "謎", Workspace: ref("w1"), Assignee: ref("u2"),
			Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s1")}},
			CustomFields: []asana.CustomField{{GID: "cf", Name: "作業", ResourceSubtype: "enum",
				EnumValue: &asana.EnumOption{GID: "zz", Name: "不明" + evil}}}}}))
	})
	for _, by := range []string{"section", "assignee", "cf", "承認", "存在しない\x1b[2J", "\x1b[2J"} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by)
		text := out
		if err != nil {
			text += err.Error()
		}
		if hasRawControl(text) {
			t.Errorf("--group-by %q: control characters in the output: %q", by, text)
		}
	}
}

// A project with an archived flag still groups; --limit and --completed apply before grouping,
// and the total is the number of tasks kept.
func TestGroupByWithLimitCompletedArchived(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		ref := func(gid string) *asana.Ref { return &asana.Ref{GID: gid} }
		if err := st.UpsertTasks(ctx, []asana.Task{{GID: "t5", Name: "終わった", Completed: true, Workspace: ref("w1"), Assignee: ref("me"),
			Memberships: []asana.Membership{{Project: ref("p1"), Section: ref("s2")}}}}); err != nil {
			t.Fatal(err)
		}
	})
	// --completed: only t5, in 手続き; the other sections are still shown (empty)
	stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--completed", "--offline", "--group-by", "section")
	if err != nil {
		t.Fatal(err)
	}
	var groups []struct {
		Name  string
		Count int
		Tasks []struct{ GID string }
	}
	if err := json.Unmarshal([]byte(stdout), &groups); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	total := 0
	for _, g := range groups {
		if g.Count != len(g.Tasks) {
			t.Errorf("%s: count %d vs %d tasks", g.Name, g.Count, len(g.Tasks))
		}
		total += g.Count
		if g.Tasks == nil {
			t.Errorf("%s: tasks is null", g.Name)
		}
	}
	if total != 1 {
		t.Errorf("--completed: %d tasks in groups, want 1: %s", total, stdout)
	}
	// --limit 2 with --all: 2 tasks in all
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--limit", "2", "--offline", "--group-by", "assignee")
	if err != nil || !strings.Contains(out, "\n2 件") {
		t.Errorf("--limit 2: %v\n%s", err, out)
	}
	// archived project: still groups
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		if err := st.SetProjectArchivedLocal(ctx, "p1", true); err != nil {
			t.Fatal(err)
		}
	})
	out, err = runCLI(t, "task", "list", "--project", "p1", "--all", "--offline", "--group-by", "section")
	if err != nil {
		// refusing an archived project is the same as without --group-by
		out2, err2 := runCLI(t, "task", "list", "--project", "p1", "--all", "--offline")
		if err2 == nil {
			t.Fatalf("archived project lists without --group-by but not with it: %v\n%s", err, out2)
		}
		return
	}
	if len(headings(out)) == 0 {
		t.Errorf("archived project: no groups\n%s", out)
	}
}

// Two fields of the same name: a gid picks the one wanted, a name picks the first the
// project has, and both resolve to something that can group (not an error).
func TestGroupByDuplicateFieldNames(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		a := asana.CustomField{GID: "f1", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{{GID: "x", Name: "高"}}}
		b := asana.CustomField{GID: "f2", Name: "優先度", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{{GID: "y", Name: "低"}}}
		if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: a}, {CustomField: b}}); err != nil {
			t.Fatal(err)
		}
	})
	for by, want := range map[string]string{"f2": "低", "f1": "高"} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by)
		if err != nil || !slices.ContainsFunc(headings(out), func(h string) bool { return strings.HasPrefix(h, want+" ") }) {
			t.Errorf("%s: %v\n%s", by, err, out)
		}
	}
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "優先度")
	if err != nil || len(headings(out)) == 0 {
		t.Errorf("by name: %v\n%s", err, out)
	}
}

// A field named "section" / "assignee" does not beat the keywords; whitespace around the
// argument is ignored; a whitespace-only argument is refused with the choices (not "no group").
func TestGroupByKeywordsAndBlank(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		f := asana.CustomField{GID: "sx", Name: "Section", ResourceSubtype: "enum", EnumOptions: []asana.EnumOption{{GID: "x", Name: "高"}}}
		if err := st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{{CustomField: f}}); err != nil {
			t.Fatal(err)
		}
	})
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", " section ")
	if err != nil || !slices.Contains(headings(out), "家具 4") {
		t.Errorf("keyword should win: %v\n%s", err, out)
	}
	for _, blank := range []string{" ", "\t", "  \n"} {
		out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", blank)
		if err == nil {
			t.Errorf("blank %q: should be refused\n%s", blank, out)
		} else if !strings.Contains(err.Error(), `"section"`) {
			t.Errorf("blank %q: error should name the choices: %v", blank, err)
		}
	}
}

// The project comes from .asana.json when --project is not given.
func TestGroupByFromAsanaJSON(t *testing.T) {
	groupByCLIEnv(t)
	inRepo(t, `{"project": "新居"}`)
	out, err := runCLI(t, "task", "list", "--all", "--offline", "--group-by", "assignee")
	if err != nil || !slices.Contains(headings(out), "未割り当て 1") {
		t.Errorf("%v\n%s", err, out)
	}
	// --project "" turns the file off, so --group-by has no project
	if out, err := runCLI(t, "task", "list", "--project", "", "--offline", "--group-by", "assignee"); err == nil {
		t.Errorf("no project: should be refused\n%s", out)
	}
}

// A project that has no tasks fetched, with --offline or not (the fake Asana is down): grouping
// does not crash and does not invent tasks; an unknown project is an error either way.
func TestGroupByUnfetchedProject(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		if err := st.UpsertWorkspaces(ctx, []asana.Workspace{{GID: "w1", Name: "WS"}}); err != nil {
			t.Fatal(err)
		}
		if err := st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p2", Name: "未取得", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
			t.Fatal(err)
		}
	})
	for _, off := range []bool{true, false} {
		args := []string{"task", "list", "--project", "未取得", "--all", "--group-by", "assignee"}
		if off {
			args = append(args, "--offline")
		}
		out, err := runCLI(t, args...)
		if err == nil && !strings.Contains(out, "0 件") && !strings.Contains(out, "該当するタスクはありません") {
			t.Errorf("offline=%v: tasks invented\n%s", off, out)
		}
		t.Logf("offline=%v err=%v\n%s", off, err, out)
	}
	if out, err := runCLI(t, "task", "list", "--project", "nonexistent", "--offline", "--group-by", "section"); err == nil {
		t.Errorf("unknown project: should fail\n%s", out)
	}
}

// With the TUI's remembered grouping stored, the CLI without --group-by is unchanged, and
// --group-by section is sections (not the remembered one).
func TestGroupByIgnoresStoredTUIGrouping(t *testing.T) {
	groupByCLIEnv(t)
	editGroupByStore(t, func(ctx context.Context, st *store.Store) {
		if err := st.SetSyncState(ctx, "ui:group_by:p1", "assignee"); err != nil {
			t.Fatal(err)
		}
	})
	out, err := runCLI(t, "task", "list", "--project", "新居", "--all", "--offline")
	if err != nil || strings.Contains(out, "■") {
		t.Errorf("%v\n%s", err, out)
	}
	out, err = runCLI(t, "task", "list", "--project", "新居", "--all", "--offline", "--group-by", "section")
	if err != nil || !slices.Contains(headings(out), "家具 4") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Every task is in exactly one group, and an empty result is a JSON array (not null).
func TestGroupByJSONPartitionsTasks(t *testing.T) {
	groupByCLIEnv(t)
	for _, by := range []string{"section", "assignee", "作業ステータス"} {
		stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--all", "--offline", "--group-by", by)
		if err != nil {
			t.Fatal(err)
		}
		var groups []struct {
			Count int
			Tasks []struct{ GID string }
		}
		if err := json.Unmarshal([]byte(stdout), &groups); err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		for _, g := range groups {
			if g.Tasks == nil || g.Count != len(g.Tasks) {
				t.Errorf("%s: bad group %+v", by, g)
			}
			for _, tk := range g.Tasks {
				seen[tk.GID]++
			}
		}
		if len(seen) != 4 {
			t.Errorf("%s: tasks seen %v", by, seen)
		}
		for gid, n := range seen {
			if n != 1 {
				t.Errorf("%s: %s in %d groups", by, gid, n)
			}
		}
	}
	// no tasks at all (--completed finds none): still valid JSON
	stdout, _, err := runCLISplit(t, "--json", "task", "list", "--project", "新居", "--completed", "--offline", "--group-by", "assignee")
	if err != nil || strings.TrimSpace(stdout) == "null" {
		t.Errorf("%v: %s", err, stdout)
	}
}
