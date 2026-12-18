package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/store"
)

// task create --quick reads type:<種類> (Issue #280 段 2), and task due / task type --start
// change the dates (Issue #280, promised in #278).

func addCustomTypes(t *testing.T, path string) {
	t.Helper()
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.ReplaceProjectCustomTypes(context.Background(), "p1", []model.CustomType{{GID: "ct1", Name: "バグ"}}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateQuickType(t *testing.T) {
	path := writeCLIEnv(t)
	out, err := runCLI(t, "task", "create", "--quick", "β版リリース 2026-12-25 type:milestone")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "読み取り: 期日: 2026-12-25 / 種類: マイルストーン") {
		t.Errorf("output:\n%s", out)
	}
	d, _ := createdTask(t, path)
	if d.Name != "β版リリース" || d.DueOn != "2026-12-25" || d.ResourceSubtype != "milestone" {
		t.Errorf("task %+v", d)
	}
	if ops := cliOps(t, path); ops[0].Payload["resource_subtype"] != "milestone" {
		t.Errorf("payload %v", ops[0].Payload)
	}
}

// A custom type is read by its name when --project says where the task goes.
func TestCreateQuickCustomType(t *testing.T) {
	path := writeCLIEnv(t)
	addCustomTypes(t, path)
	out, err := runCLI(t, "--json", "task", "create", "--project", "新居", "--quick", "直す type:バグ")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var r struct {
		Quick quickAddJSON `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if r.Quick.Name != "直す" || r.Quick.Subtype != "custom" || r.Quick.CustomType != "ct1" {
		t.Errorf("quick %+v", r.Quick)
	}
	d, _ := createdTask(t, path)
	if d.Name != "直す" || d.ResourceSubtype != "custom" || d.CustomType == nil || d.CustomType.GID != "ct1" {
		t.Errorf("task %+v", d)
	}
}

// Without a project the name of a custom type is not read: it stays in the name.
func TestCreateQuickTypeNotRead(t *testing.T) {
	for _, line := range []string{"直す type:バグ", "β版 type:foo"} {
		t.Run(line, func(t *testing.T) {
			path := writeCLIEnv(t)
			addCustomTypes(t, path)
			out, err := runCLI(t, "task", "create", "--quick", line)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if !strings.Contains(out, "は読めませんでした（種類として読めません") {
				t.Errorf("output:\n%s", out)
			}
			d, _ := createdTask(t, path)
			if d.Name != line || (d.ResourceSubtype != "" && d.ResourceSubtype != "default_task") {
				t.Errorf("task %+v", d)
			}
		})
	}
}

// A subtask is in no project: with --parent, --project does not make type: read its
// custom types.
func TestCreateQuickTypeSubtaskNoCustom(t *testing.T) {
	path := writeCLIEnv(t)
	addCustomTypes(t, path)
	out, err := runCLI(t, "task", "create", "--parent", "t1", "--project", "新居", "--quick", "調べる type:バグ")
	if err != nil || !strings.Contains(out, "「type:バグ」は読めませんでした") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, op := range cliOps(t, path) {
		if op.Payload["resource_subtype"] != nil || op.Payload["custom_type"] != nil {
			t.Errorf("a type was set: %v", op.Payload)
		}
	}
}

// A local-only task keeps @, # and a type: other than a task or a milestone (Issue #293) in
// its name, as the TUI does, and says so.
func TestCreateQuickLocalKeepsMarks(t *testing.T) {
	path := writeCLIEnv(t)
	out, err := runCLI(t, "task", "create", "--local-only", "--quick", "メモ @me #急ぎ 2026-12-25 type:approval")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"読み取り: 期日: 2026-12-25", "@ と # は名前に残しました", "type: は名前に残しました"} {
		if !strings.Contains(out, want) {
			t.Errorf("output should say %q:\n%s", want, out)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("a local-only task queued %v", opKinds(ops))
	}
}

// type: and --type together are refused, as the due date and --due are.
func TestCreateQuickTypeAndFlag(t *testing.T) {
	path := writeCLIEnv(t)
	out, err := runCLI(t, "task", "create", "--quick", "β版 type:milestone", "--type", "approval")
	if err == nil || !strings.Contains(err.Error(), "--type と名前の両方") {
		t.Fatalf("err %v\n%s", err, out)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("queued %v", opKinds(ops))
	}
}

func TestTaskDueCommand(t *testing.T) {
	path := writeCLIEnv(t) // t1 has no due date
	out, err := runCLI(t, "task", "due", "t1", "2026-12-10")
	if err != nil || !strings.Contains(out, "期日を 2026-12-10 にしました") {
		t.Fatalf("%v\n%s", err, out)
	}
	if ops := cliOps(t, path); len(ops) != 1 || ops[0].Kind != store.OpUpdateTask || ops[0].Payload["due_on"] != "2026-12-10" {
		t.Fatalf("ops %+v", ops)
	}
	out, err = runCLI(t, "task", "due", "t1", "2026-12-20", "--start", "2026-12-01")
	if err != nil || !strings.Contains(out, "期日を 2026-12-20 にしました（開始日 2026-12-01）") {
		t.Fatalf("with --start: %v\n%s", err, out)
	}
	// clearing the due date alone is refused while the start date is there (the use case's check)
	if out, err := runCLI(t, "task", "due", "t1", ""); err == nil || !strings.Contains(err.Error(), "期日だけを消す") {
		t.Errorf("clearing the due date: %v\n%s", err, out)
	}
	// both together are not
	out, err = runCLI(t, "task", "due", "t1", "", "--start", "")
	if err != nil || !strings.Contains(out, "期日を外しました（開始日も外しました）") {
		t.Fatalf("clear both: %v\n%s", err, out)
	}
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if d, _ := st.GetTask(context.Background(), "t1"); d == nil || d.DueOn != "" || d.StartOn != "" {
		t.Errorf("t1 %+v", d)
	}
}

func TestTaskDueRefused(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"task", "due", "t1", "そのうち"}, "そのうち"},
		{[]string{"task", "due", "t1", "2026-12-10", "--start", "そのうち"}, "--start:"},
		{[]string{"task", "due", "t1", "2026-12-10", "--start", "2026-12-11"}, "より後です"},
		{[]string{"task", "due", "t1", "", "--start", "2026-12-01"}, "期日だけを消す"},
		{[]string{"task", "due", "no-such-task", "2026-12-10"}, ""},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			path := writeCLIEnv(t)
			out, err := runCLI(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q\n%s", err, tc.want, out)
			}
			if strings.HasPrefix(err.Error(), "due:") || strings.HasPrefix(err.Error(), "start_on:") {
				t.Errorf("the use case's field name leaked: %v", err)
			}
			if ops := cliOps(t, path); len(ops) != 0 {
				t.Fatalf("queued %v", opKinds(ops))
			}
		})
	}
}

// A task with a start date becomes a milestone with --start "" in one change; without it
// the change is refused.
func TestTaskTypeWithStart(t *testing.T) {
	path := writeCLIEnv(t)
	if out, err := runCLI(t, "task", "start", "t1", "2026-12-01", "--due", "2026-12-10"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCLI(t, "task", "type", "t1", "milestone"); err == nil {
		t.Errorf("a milestone with a start date: no error\n%s", out)
	}
	if ops := cliOps(t, path); len(ops) != 1 {
		t.Fatalf("the refused change queued: %v", opKinds(ops))
	}
	out, err := runCLI(t, "task", "type", "t1", "milestone", "--start", "")
	if err != nil || !strings.Contains(out, "種類を「マイルストーン」にしました（開始日も外しました）") {
		t.Fatalf("%v\n%s", err, out)
	}
	ops := cliOps(t, path) // (merged into the queued change of task start)
	if len(ops) != 1 {
		t.Fatalf("ops %v", opKinds(ops))
	}
	if p := ops[0].Payload; p["resource_subtype"] != "milestone" || p["due_on"] != "2026-12-10" {
		t.Fatalf("payload %v", p)
	}
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := st.GetTask(context.Background(), "t1")
	st.Close()
	if d == nil || d.ResourceSubtype != "milestone" || d.StartOn != "" || d.DueOn != "2026-12-10" {
		t.Fatalf("t1 %+v", d)
	}
	if out, err := runCLI(t, "task", "type", "t1", "approval", "--start", "そのうち"); err == nil || !strings.Contains(err.Error(), "--start:") {
		t.Errorf("a bad --start: %v\n%s", err, out)
	}
}
