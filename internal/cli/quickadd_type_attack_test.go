package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Attack tests for task create --quick type:, task due and task type --start
// (Issue #280 段 2).

func quickJSON(t *testing.T, out string) quickAddJSON {
	t.Helper()
	var r struct {
		Quick quickAddJSON `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r.Quick
}

// A local-only task is a task or a milestone (Issue #293, design.md 3.3): type:milestone and
// type:task are read and leave the name; any other type: must not make the create fail, and
// stays in the name with a word that says so.
func TestCreateQuickTypeLocalOnlyAttack(t *testing.T) {
	for _, tc := range []struct{ line, name, subtype string }{
		{"メモ type:milestone", "メモ", "milestone"},
		{"メモ type:task", "メモ", "default_task"},
		{"メモ 2026-12-25 type:approval", "メモ type:approval", "default_task"},
	} {
		t.Run(tc.line, func(t *testing.T) {
			path := writeCLIEnv(t)
			out, errOut, err := runCLISplit(t, "task", "create", "--local-only", "--quick", tc.line)
			if err != nil {
				t.Fatalf("%v\n%s%s", err, out, errOut)
			}
			kept := strings.Contains(tc.name, "type:")
			if said := strings.Contains(out+errOut, "type: は名前に残しました"); said != kept {
				t.Errorf("says type: kept = %v, want %v\n%s%s", said, kept, out, errOut)
			}
			ds := deskTasks(t, path)
			if len(ds) != 1 || ds[0].Name != tc.name || ds[0].ResourceSubtype != tc.subtype {
				t.Errorf("want %q (%s), got %+v", tc.name, tc.subtype, ds)
			}
		})
	}
}

// A local-only task in an Asana project (--project with --local-only) has no custom type either.
func TestCreateQuickTypeLocalOnlyInProjectAttack(t *testing.T) {
	path := writeCLIEnv(t)
	addCustomTypes(t, path)
	out, errOut, err := runCLISplit(t, "task", "create", "--local-only", "--project", "新居", "--quick", "直す type:バグ")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	for _, d := range deskTasks(t, path) {
		if d.Name != "直す type:バグ" {
			t.Errorf("name %q", d.Name)
		}
	}
}

// --dry-run reads type: and shows it, and queues nothing.
func TestCreateQuickTypeDryRunAttack(t *testing.T) {
	path := writeCLIEnv(t)
	addCustomTypes(t, path)
	out, err := runCLI(t, "--json", "task", "create", "--dry-run", "--project", "新居", "--quick", "直す type:バグ")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if q := quickJSON(t, out); q.Subtype != "custom" || q.CustomType != "ct1" || q.Name != "直す" {
		t.Errorf("quick %+v", q)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("dry-run queued %v", opKinds(ops))
	}
}

func TestCreateQuickTypeEdgesAttack(t *testing.T) {
	for _, tc := range []struct {
		name, line, project string
		wantName, wantSub   string
		wantCustom          string
		wantUnread          bool
	}{
		{name: "empty", line: "a type:", wantName: "a type:", wantUnread: true},
		{name: "custom keyword", line: "a type:custom", project: "新居", wantName: "a type:custom", wantUnread: true},
		{name: "fullwidth colon", line: "a type：milestone", wantName: "a type：milestone"},
		{name: "fullwidth word", line: "a type:ｍｉｌｅｓｔｏｎｅ", wantName: "a type:ｍｉｌｅｓｔｏｎｅ", wantUnread: true},
		{name: "upper prefix", line: "a TYPE:milestone", wantName: "a TYPE:milestone"},
		{name: "by gid", line: "a type:ct1", project: "新居", wantName: "a", wantSub: "custom", wantCustom: "ct1"},
		{name: "by name", line: "a type:バグ", project: "新居", wantName: "a", wantSub: "custom", wantCustom: "ct1"},
		{name: "project given by gid", line: "a type:バグ", project: "p1", wantName: "a", wantSub: "custom", wantCustom: "ct1"},
		{name: "type then due", line: "a type:milestone 2026-12-25", wantName: "a", wantSub: "milestone"},
		{name: "due then type", line: "a 2026-12-25 type:milestone", wantName: "a", wantSub: "milestone"},
		{name: "due: then type", line: "a due:2026-12-25 type:approval", wantName: "a", wantSub: "approval"},
		{name: "type then assignee", line: "a type:milestone @me", wantName: "a", wantSub: "milestone"},
		{name: "type in the middle", line: "a type:milestone b", wantName: "a type:milestone b"},
		{name: "two", line: "a type:task type:milestone", wantName: "a type:task", wantSub: "milestone", wantUnread: true},
		{name: "type only", line: "type:milestone", wantName: "type:milestone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeCLIEnv(t)
			addCustomTypes(t, path)
			args := []string{"--json", "task", "create", "--quick", tc.line}
			if tc.project != "" {
				args = append(args[:3:3], append([]string{"--project", tc.project}, args[3:]...)...)
			}
			out, err := runCLI(t, args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			q := quickJSON(t, out)
			if q.Name != tc.wantName || q.Subtype != tc.wantSub || q.CustomType != tc.wantCustom || (q.Unread != "") != tc.wantUnread {
				t.Errorf("quick %+v", q)
			}
			d, _ := createdTask(t, path)
			if d.Name != tc.wantName {
				t.Errorf("task name %q, want %q", d.Name, tc.wantName)
			}
			if tc.wantSub != "" && d.ResourceSubtype != tc.wantSub {
				t.Errorf("subtype %q, want %q", d.ResourceSubtype, tc.wantSub)
			}
		})
	}
}

// A custom type with control characters in its name is shown without them, and a name
// with spaces is not offered as typeable.
func TestCreateQuickTypeTermsafeAttack(t *testing.T) {
	path := writeCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceProjectCustomTypes(context.Background(), "p1", []model.CustomType{
		{GID: "ct-evil", Name: "evil\x1b[2Jx"}, {GID: "ct-sp", Name: "Two Words"}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	out, err := runCLI(t, "task", "create", "--project", "新居", "--quick", "a type:ct-evil")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.ContainsAny(out, "\x1b") {
		t.Errorf("control characters in %q", out)
	}
	out, err = runCLI(t, "task", "create", "--project", "新居", "--quick", "a type:nope")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.ContainsAny(out, "\x1b") || strings.Contains(out, "Two Words") {
		t.Errorf("unsafe or untypeable name offered: %q", out)
	}
	// the name with spaces cannot be typed, and a half of it is not read
	out, err = runCLI(t, "task", "create", "--project", "新居", "--quick", "a type:Two Words")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "種類: Two") {
		t.Errorf("a half of a name read: %q", out)
	}
}

// type: with a subtask (--parent) or without --project reads the three task types only.
func TestCreateQuickTypeParentAttack(t *testing.T) {
	path := writeCLIEnv(t)
	addCustomTypes(t, path)
	out, err := runCLI(t, "--json", "task", "create", "--parent", "t1", "--project", "新居", "--quick", "a type:バグ")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if q := quickJSON(t, out); q.CustomType != "" || q.Name != "a type:バグ" {
		t.Errorf("quick %+v", q)
	}
}

// A project that does not resolve: the error is Create's, and nothing is queued.
func TestCreateQuickTypeBadProjectAttack(t *testing.T) {
	path := writeCLIEnv(t)
	out, err := runCLI(t, "task", "create", "--project", "no-such-project", "--quick", "a type:milestone")
	if err == nil {
		t.Fatalf("no error\n%s", out)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
}

// type: with --type is refused whatever the type is, before anything is written.
func TestCreateQuickTypeAndFlagAttack(t *testing.T) {
	for _, line := range []string{"a type:milestone", "a type:task"} {
		path := writeCLIEnv(t)
		out, err := runCLI(t, "task", "create", "--quick", line, "--type", "milestone")
		if err == nil || !strings.Contains(err.Error(), "--type") {
			t.Errorf("%q: err %v\n%s", line, err, out)
		}
		if ops := cliOps(t, path); len(ops) != 0 {
			t.Errorf("queued %v", opKinds(ops))
		}
	}
	// an unreadable type: with --type is not a conflict: it stays in the name
	path := writeCLIEnv(t)
	if out, err := runCLI(t, "task", "create", "--quick", "a type:foo", "--type", "milestone"); err != nil {
		t.Errorf("unread type: with --type: %v\n%s", err, out)
	}
	_ = path
}

// Without --quick, type: is just a name.
func TestCreateNoQuickTypeAttack(t *testing.T) {
	path := writeCLIEnv(t)
	if out, err := runCLI(t, "task", "create", "a type:milestone"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	d, _ := createdTask(t, path)
	if d.Name != "a type:milestone" || d.ResourceSubtype == "milestone" {
		t.Errorf("task %+v", d)
	}
}

// task due on a task that is local-only (desk:) changes it, and sends nothing to Asana.
func TestTaskDueLocalOnlyAttack(t *testing.T) {
	path := writeCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "メモ", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	if o, e, err := runCLISplit(t, "task", "due", g, "2026-12-10"); err != nil {
		t.Fatalf("%v\n%s%s", err, o, e)
	}
	if o, e, err := runCLISplit(t, "task", "due", g, "2026-12-20", "--start", "2026-12-01"); err != nil {
		t.Fatalf("%v\n%s%s", err, o, e)
	}
	if o, e, err := runCLISplit(t, "task", "due", g, "そのうち"); err == nil {
		t.Errorf("bad date accepted\n%s%s", o, e)
	}
	for _, d := range deskTasks(t, path) {
		if d.GID == g && (d.DueOn != "2026-12-20") {
			t.Errorf("task %+v", d)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
}

func TestTaskDueEdgesAttack(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"fullwidth digits", []string{"task", "due", "t1", "２０２６-１２-１０"}},
		{"impossible date", []string{"task", "due", "t1", "2026-02-30"}},
		{"control char", []string{"task", "due", "t1", "2026-12-10\x1b[2J"}},
		{"spaces", []string{"task", "due", "t1", "  "}},
		{"start fullwidth", []string{"task", "due", "t1", "2026-12-10", "--start", "２０２６-１２-０１"}},
		{"too few args", []string{"task", "due", "t1"}},
		{"too many args", []string{"task", "due", "t1", "2026-12-10", "x"}},
		{"nonexistent", []string{"task", "due", "nope", "2026-12-10", "--start", "2026-12-01"}},
		{"desk nonexistent", []string{"task", "due", "desk:0123456789abcdef", "2026-12-10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeCLIEnv(t)
			out, err := runCLI(t, tc.args...)
			if err == nil {
				// spaces may clear the due date; that is a change, not an error
				if tc.name == "spaces" {
					return
				}
				t.Fatalf("no error\n%s", out)
			}
			if strings.ContainsAny(err.Error(), "\x1b") {
				t.Errorf("control character in the error %q", err)
			}
			if ops := cliOps(t, path); len(ops) != 0 {
				t.Errorf("queued %v", opKinds(ops))
			}
		})
	}
}

// A milestone has no start date: --start with a date is refused, nothing is queued, and the
// task is unchanged.
func TestTaskTypeMilestoneStartAttack(t *testing.T) {
	path := writeCLIEnv(t)
	out, err := runCLI(t, "task", "type", "t1", "milestone", "--start", "2026-12-01")
	if err == nil {
		t.Fatalf("no error\n%s", out)
	}
	if strings.HasPrefix(err.Error(), "start_on:") {
		t.Errorf("field name leaked: %v", err)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("queued %v", opKinds(ops))
	}
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if d, _ := st.GetTask(context.Background(), "t1"); d == nil || d.ResourceSubtype == "milestone" || d.StartOn != "" {
		t.Errorf("t1 %+v", d)
	}
}

// task type to a local-only task and to a missing task.
func TestTaskTypeRefusedAttack(t *testing.T) {
	path := writeCLIEnv(t)
	if out, err := runCLI(t, "task", "type", "nope", "milestone", "--start", ""); err == nil {
		t.Errorf("missing task: no error\n%s", out)
	}
	if out, err := runCLI(t, "task", "type", "t1", "nonsense", "--start", ""); err == nil {
		t.Errorf("unknown type: no error\n%s", out)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
}
