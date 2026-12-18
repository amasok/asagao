package cli

import (
	"strings"
	"testing"
)

// A local task's kind through the CLI (Issue #293, design.md 9 章 11・12, 5.2).

func localKind(t *testing.T, g string) (kind string, start string) {
	t.Helper()
	out, _ := mustRun(t, "--json", "task", "show", g)
	var v struct {
		ResourceSubtype string `json:"resource_subtype"`
		StartOn         string `json:"start_on"`
	}
	v = decode[struct {
		ResourceSubtype string `json:"resource_subtype"`
		StartOn         string `json:"start_on"`
	}](t, out)
	return v.ResourceSubtype, v.StartOn
}

func TestDeskMilestoneCLICreateAndType(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "設計の合意", "--local-only", "--type", "milestone")
	m := decode[writeResult](t, out).TaskGID
	if k, _ := localKind(t, m); k != "milestone" {
		t.Fatalf("created as %q", k)
	}
	// refused: nothing is made, the words name the flag
	for _, args := range [][]string{
		{"task", "create", "x", "--local-only", "--type", "approval"},
		{"task", "create", "x", "--local-only", "--type", "バグ"},
		{"task", "create", "x", "--local-only", "--type", "milestone", "--start", "2026-12-01", "--due", "2026-12-05"},
	} {
		_, _, err := runCLISplit(t, args...)
		if err == nil {
			t.Errorf("%v was taken", args)
		}
	}
	list, _ := mustRun(t, "--json", "task", "list", "--where", "local")
	if strings.Count(list, `"gid"`) != 1 {
		t.Errorf("a refused create made a task: %s", list)
	}

	// task type: back and forth; approval refused; a start date needs --start ""
	mustRun(t, "task", "type", m, "task")
	if k, _ := localKind(t, m); k != "default_task" {
		t.Fatalf("type task -> %q", k)
	}
	out, _ = mustRun(t, "--json", "task", "create", "開始つき", "--local-only", "--start", "2026-12-01", "--due", "2026-12-09")
	g := decode[writeResult](t, out).TaskGID
	if _, _, err := runCLISplit(t, "task", "type", g, "milestone"); err == nil {
		t.Fatal("a task with a start date became a milestone")
	}
	if k, s := localKind(t, g); k != "default_task" || s != "2026-12-01" {
		t.Fatalf("refused but %q %q", k, s)
	}
	mustRun(t, "task", "type", g, "milestone", "--start", "")
	if k, s := localKind(t, g); k != "milestone" || s != "" {
		t.Fatalf("type milestone --start \"\": %q %q", k, s)
	}
	for _, a := range []string{"approval", "承認", "custom"} {
		if _, _, err := runCLISplit(t, "task", "type", g, a); err == nil {
			t.Errorf("type %q taken", a)
		}
	}
	if _, _, err := runCLISplit(t, "task", "start", g, "2026-12-03"); err == nil {
		t.Error("a milestone took a start date")
	}
	if k, _ := localKind(t, g); k != "milestone" {
		t.Errorf("kind %q after refusals", k)
	}
}

// 5.2: the dry runs of task send and project send mark a milestone with ◆ in the line and
// say the kind in the JSON; an ordinary task has no mark.
func TestDeskMilestoneCLIDryRunMark(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "設計の合意", "--local-only", "--type", "milestone")
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "create", "モックを作る", "--parent", g)
	mustRun(t, "task", "create", "節目の子", "--parent", g, "--type", "milestone")

	text, _ := mustRun(t, "task", "send", g, "--project", "新居", "--dry-run")
	for _, want := range []string{"◆ 設計の合意", "◆ 節目の子", "「モックを作る」"} {
		if !strings.Contains(text, want) {
			t.Errorf("dry run lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "◆ モックを作る") {
		t.Errorf("an ordinary task is marked:\n%s", text)
	}
	js, _ := mustRun(t, "--json", "task", "send", g, "--project", "新居", "--dry-run")
	r := decode[dryRunResult](t, js)
	kinds := map[string]string{}
	for _, p := range r.Send.Tasks {
		kinds[p.Name] = p.ResourceSubtype
	}
	if kinds["設計の合意"] != "milestone" || kinds["モックを作る"] != "default_task" || kinds["節目の子"] != "milestone" {
		t.Errorf("kinds %v", kinds)
	}
	// the planned task_name stays the plain name (no mark in what a script reads)
	for _, p := range r.Planned {
		if strings.Contains(p.TaskName, "◆") {
			t.Errorf("the mark is in task_name %q", p.TaskName)
		}
	}

	// project send --dry-run
	mustRun(t, "project", "create", "--local-only", "ブログ")
	mustRun(t, "task", "create", "公開日", "--local-only", "--project", "ブログ", "--type", "milestone")
	mustRun(t, "task", "create", "下書き", "--local-only", "--project", "ブログ")
	text, _ = mustRun(t, "project", "send", "ブログ", "--dry-run")
	if !strings.Contains(text, "◆ 公開日") || strings.Contains(text, "◆ 下書き") {
		t.Errorf("project dry run:\n%s", text)
	}
	js, _ = mustRun(t, "--json", "project", "send", "ブログ", "--dry-run")
	pr := decode[dryRunResult](t, js)
	got := map[string]string{}
	for _, p := range pr.Send.Tasks {
		got[p.Name] = p.ResourceSubtype
	}
	if got["公開日"] != "milestone" || got["下書き"] != "default_task" {
		t.Errorf("project kinds %v", got)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("dry runs queued %v", opKinds(ops))
	}
}

// --quick on a local-only create reads type:milestone and keeps other type: words in the name.
func TestDeskMilestoneCLIQuick(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "設計の合意 type:milestone", "--local-only", "--quick")
	g := decode[writeResult](t, out).TaskGID
	if k, _ := localKind(t, g); k != "milestone" {
		t.Errorf("kind %q", k)
	}
	shown, _ := mustRun(t, "--json", "task", "show", g)
	if strings.Contains(shown, "type:milestone") {
		t.Errorf("the type: word stays in the name: %s", shown)
	}
	out, _ = mustRun(t, "--json", "task", "create", "承認待ち type:approval", "--local-only", "--quick")
	g = decode[writeResult](t, out).TaskGID
	shown, _ = mustRun(t, "--json", "task", "show", g)
	if k, _ := localKind(t, g); k != "default_task" || !strings.Contains(shown, "type:approval") {
		t.Errorf("approval: kind %q %s", k, shown)
	}
}
