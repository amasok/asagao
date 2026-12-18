package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The CLI on the local-only (desk:) data of Issue #99 (design.md 6 章).

// deskCLIEnv is writeCLIEnv (offline, no login; t1 and t2 in 新居) for the desk: the CLI
// writes as a person, whatever agent runs the tests: its variables (CLAUDECODE) are
// cleared, since ASAGAO_ACTOR=cli does not override them.
func deskCLIEnv(t *testing.T) string {
	t.Helper()
	path := writeCLIEnv(t)
	t.Setenv(desk.ActorEnv, "cli")
	for _, k := range desk.AgentEnvs {
		t.Setenv(k, "")
	}
	return path
}

// decode reads the --json output of a command into a T.
func decode[T any](t *testing.T, stdout string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(stdout), &v); err != nil {
		t.Fatalf("json %q: %v", stdout, err)
	}
	return v
}

// mustRun runs a command that must succeed, and returns its output and error output.
func mustRun(t *testing.T, args ...string) (string, string) {
	t.Helper()
	out, errOut, err := runCLISplit(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
	}
	return out, errOut
}

// deskTasks reads the local-only tasks of the store at path (completed ones too).
func deskTasks(t *testing.T, path string) []readmodel.TaskSummary {
	t.Helper()
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ts, err := st.DeskTasks(context.Background(), readmodel.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// Offline and without a login, a local project and local tasks are made, sent nowhere, and
// nothing is queued.
func TestDeskCreateOfflineWithoutLogin(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "project", "create", "ブログ下書き", "--local-only")
	p := decode[projectWriteResult](t, out)
	if !gid.IsDesk(p.ProjectGID) || !p.LocalOnly || p.Sent || p.Note != tNoteLocalOnly.In(i18n.Ja) {
		t.Fatalf("project create --local-only = %+v", p)
	}
	text, _ := mustRun(t, "project", "create", "旅行の下調べ", "--local-only")
	if !strings.Contains(text, "ローカルのプロジェクトを作りました: 旅行の下調べ") || !strings.Contains(text, tLocalOnlyDone.In(i18n.Ja)) {
		t.Errorf("text = %q", text)
	}
	if _, _, err := runCLISplit(t, "project", "create", "x", "--local-only", "--team", "家族"); err == nil {
		t.Error("--local-only with --team should be refused")
	}

	out, _ = mustRun(t, "--json", "task", "create", "#123 を直す手順", "--local-only")
	w := decode[writeResult](t, out)
	if !gid.IsDesk(w.TaskGID) || !w.LocalOnly || w.Sent || w.Error != "" || w.Push != nil {
		t.Fatalf("task create --local-only = %+v", w)
	}
	text, _ = mustRun(t, "task", "create", "記事の構成", "--local-only", "--project", "ブログ下書き", "--due", "2026-12-24")
	if !strings.Contains(text, "タスクを作成しました: 記事の構成"+tLocalOnlyDone.In(i18n.Ja)) {
		t.Errorf("text = %q", text)
	}
	out, _ = mustRun(t, "--json", "task", "create", "再現テスト", "--parent", w.TaskGID) // a local parent: local
	if sub := decode[writeResult](t, out); !gid.IsDesk(sub.TaskGID) || !sub.LocalOnly {
		t.Errorf("a subtask of a local task = %+v", sub)
	}
	// An Asana project's name places it there, still local-only (Issue #151 段 2).
	text, _ = mustRun(t, "task", "create", "x", "--local-only", "--project", "新居")
	if !strings.Contains(text, "Asana のプロジェクト「新居」") || !strings.Contains(text, "にローカルのタスクとして置きました（Asana には送りません）") {
		t.Errorf("placed in an Asana project: %q", text)
	}
	// Asana-only fields and an Asana parent not synced are refused.
	for _, args := range [][]string{
		{"task", "create", "x", "--local-only", "--assignee", "Partner"},
		{"task", "create", "x", "--local-only", "--parent", "local:x"},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v should be refused", args)
		}
	}

	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("local-only writes queued %v", opKinds(ops))
	}
	ts := deskTasks(t, path)
	var names []string
	for _, x := range ts {
		names = append(names, x.Name)
		if x.ChangedBy != desk.ByCLI {
			t.Errorf("%s changed_by %q, want cli", x.Name, x.ChangedBy)
		}
	}
	slices.Sort(names)
	if want := []string{"#123 を直す手順", "x", "再現テスト", "記事の構成"}; !slices.Equal(names, want) {
		t.Errorf("local tasks %q, want %q", names, want)
	}
}

// .asana.json names an Asana project: --local-only does not use it.
// Issue #144: with no Asana user in the cache (never logged in to Asana), the local-only
// tasks are still listed; a list of Asana's tasks still asks for a sync.
func TestDeskListWithoutMe(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "task", "create", "ローカルだけのタスク", "--local-only")
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	err = st.SetMeGID(context.Background(), "")
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"task", "list", "--where", "local"},
		{"--json", "task", "list", "--where", "local"},
	} {
		out, _ := mustRun(t, args...)
		if !strings.Contains(out, "ローカルだけのタスク") {
			t.Errorf("%v = %q", args, out)
		}
	}
	if _, _, err := runCLISplit(t, "task", "list"); err == nil {
		t.Error("task list (Asana's) without me passed")
	}
}

func TestDeskCreateIgnoresContextProject(t *testing.T) {
	deskCLIEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".asana.json"), []byte(`{"project": "新居"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := getwd
	getwd = func() (string, error) { return dir, nil }
	t.Cleanup(func() { getwd = old })
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	w := decode[writeResult](t, out)
	r, _ := mustRun(t, "--json", "task", "show", w.TaskGID)
	if d := decode[readmodel.TaskDetail](t, r); len(d.Memberships) != 1 || d.Memberships[0].ProjectName != desk.DefaultProjectName(i18n.Ja) {
		t.Errorf("made in %+v, want %s", d.Memberships, desk.DefaultProjectName(i18n.Ja))
	}
}

// Who writes: ASAGAO_ACTOR=agent (or an agent's environment) makes the CLI cli:agent.
func TestDeskActorAgent(t *testing.T) {
	path := deskCLIEnv(t)
	t.Setenv(desk.ActorEnv, "agent")
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	list, _ := mustRun(t, "--json", "task", "list", "--where", "local")
	ts := decode[[]readmodel.TaskSummary](t, list)
	if len(ts) != 1 || ts[0].GID != g || ts[0].ChangedBy != desk.ByCLIAgent || ts[0].CreatedBy != desk.ByCLIAgent || ts[0].ChangedAt == "" {
		t.Fatalf("list = %+v, want the task by %s", ts, desk.ByCLIAgent)
	}
	t.Setenv(desk.ActorEnv, "")
	t.Setenv("CLAUDECODE", "1")
	mustRun(t, "task", "complete", g)
	if ts := deskTasks(t, path); len(ts) != 1 || ts[0].ChangedBy != desk.ByCLIAgent || !ts[0].Completed {
		t.Errorf("CLAUDECODE=1: %+v, want changed by %s", ts, desk.ByCLIAgent)
	}
	// An agent asking to be a person is still an agent (#115).
	t.Setenv(desk.ActorEnv, "human")
	mustRun(t, "task", "reopen", g)
	if ts := deskTasks(t, path); len(ts) != 1 || ts[0].ChangedBy != desk.ByCLIAgent || ts[0].Completed {
		t.Errorf("CLAUDECODE=1 ASAGAO_ACTOR=human: %+v, want changed by %s", ts, desk.ByCLIAgent)
	}
}

// task list reads Asana's tasks by default; --where local the local-only ones (without the
// default assignee), --where all both. search reads both by default. The text marks the
// local ones with ⌂, the JSON with local_only.
func TestDeskWhere(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "task", "create", "ソファの寸法メモ", "--local-only")

	byName := func(stdout string) map[string]readmodel.TaskSummary {
		t.Helper()
		m := map[string]readmodel.TaskSummary{}
		for _, x := range decode[[]readmodel.TaskSummary](t, stdout) {
			m[x.Name] = x
		}
		return m
	}
	for _, tc := range []struct {
		args       []string
		asana, loc bool
	}{
		{[]string{"task", "list"}, true, false},
		{[]string{"task", "list", "--where", "asana"}, true, false},
		{[]string{"task", "list", "--where", "local"}, false, true},
		{[]string{"task", "list", "--where", "all"}, true, true},
		{[]string{"task", "list", "--project", desk.DefaultProjectName(i18n.Ja)}, false, true}, // a local project's name
		{[]string{"search", "ソファ"}, true, true},
		{[]string{"search", "ソファ", "--where", "asana"}, true, false},
		{[]string{"search", "ソファ", "--where", "local"}, false, true},
	} {
		out, _ := mustRun(t, append([]string{"--json"}, tc.args...)...)
		m := byName(out)
		_, a := m["ソファを買う"]
		l, ok := m["ソファの寸法メモ"]
		if a != tc.asana || ok != tc.loc {
			t.Errorf("%v: Asana's %v, local %v; want %v, %v", tc.args, a, ok, tc.asana, tc.loc)
		}
		if ok && (!l.Place.IsDesk() || l.ChangedBy != desk.ByCLI || l.ChangedAt == "") {
			t.Errorf("%v: the local task = %+v, want local_only, changed_by, changed_at", tc.args, l)
		}
		if raw := out; ok && !strings.Contains(raw, `"local_only": true`) {
			t.Errorf("%v: no local_only in %s", tc.args, raw)
		}
	}
	text, _ := mustRun(t, "task", "list", "--where", "all")
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.Contains(line, "ソファの寸法メモ") && !strings.HasPrefix(line, localMark):
			t.Errorf("the local task's line does not start with %s: %q", localMark, line)
		case strings.Contains(line, "ソファを買う") && strings.HasPrefix(line, localMark):
			t.Errorf("an Asana task's line starts with %s: %q", localMark, line)
		}
	}
	if text, _ := mustRun(t, "task", "list"); strings.Contains(text, localMark) {
		t.Errorf("Asana's list has %s:\n%s", localMark, text)
	}
	if _, _, err := runCLISplit(t, "task", "list", "--where", "both"); err == nil || !strings.Contains(err.Error(), "--where") {
		t.Errorf("a bad --where: %v", err)
	}
	if _, _, err := runCLISplit(t, "task", "list", "--project", desk.DefaultProjectName(i18n.Ja), "--group-by", "section"); err == nil {
		t.Error("--group-by on a local project should be refused")
	}
}

// The commands that change tasks, comments and sections take local-only gids and
// projects as they are, sent nowhere.
func TestDeskExistingCommands(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "project", "create", "下書き", "--local-only")
	pg := decode[projectWriteResult](t, out).ProjectGID
	out, _ = mustRun(t, "--json", "task", "create", "記事", "--local-only", "--project", "下書き")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "図", "--parent", g)
	sub := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "別の記事", "--local-only", "--project", pg)
	other := decode[writeResult](t, out).TaskGID

	local := func(args ...string) string {
		t.Helper()
		out, _ := mustRun(t, append([]string{"--json"}, args...)...)
		w := decode[writeResult](t, out)
		if !w.LocalOnly || w.Sent || w.Note != tNoteLocalOnly.In(i18n.Ja) {
			t.Errorf("%v = %+v, want local_only and not sent", args, w)
		}
		return out
	}
	local("task", "complete", g)
	local("task", "reopen", g)
	local("task", "start", g, "2026-12-01", "--due", "2026-12-24")
	out = local("section", "create", "公開済み", "--project", "下書き")
	if sg := decode[writeResult](t, out).SectionGID; !gid.IsDesk(sg) {
		t.Errorf("section create on a local project: %q", sg)
	}
	local("section", "rename", "公開済み", "公開", "--project", "下書き")
	local("task", "move", g, "--section", "公開")
	local("section", "move", "公開", "--project", pg, "--before", desk.FirstSectionName(i18n.Ja))
	local("task", "move", other, "--after", g)
	local("task", "parent", sub, "--none")
	local("task", "parent", sub, other)
	out = local("comment", "add", g, "**下書き** の メモ")
	cg := decode[writeResult](t, out).CommentID
	local("comment", "edit", cg, "書き直した")
	if _, _, err := runCLISplit(t, "comment", "delete", cg); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("comment delete without --yes: %v", err)
	}
	local("comment", "delete", cg, "--yes")
	local("project", "edit", "下書き", "--notes", "# 方針", "--name", "ブログ")

	text, _ := mustRun(t, "task", "show", g)
	for _, want := range []string{localMark + " ☐ 記事", "ローカル", "Asana には送りません", "公開"} {
		if !strings.Contains(text, want) {
			t.Errorf("task show lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "コメントはまだ取得していません") {
		t.Errorf("task show of a local task says the comments are not fetched:\n%s", text)
	}
	if text, _ := mustRun(t, "project", "show", "ブログ"); !strings.Contains(text, "ローカルだけのプロジェクト") || !strings.Contains(text, "方針") {
		t.Errorf("project show of a local project:\n%s", text)
	}

	// task rm and section rm ask for --yes, as for Asana.
	if _, _, err := runCLISplit(t, "task", "rm", other); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("task rm without --yes: %v", err)
	}
	local("task", "rm", sub, "--yes")
	local("task", "rm", other, "--yes")
	local("task", "move", g, "--section", desk.FirstSectionName(i18n.Ja))
	if _, _, err := runCLISplit(t, "section", "rm", "公開", "--project", "ブログ"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("section rm without --yes: %v", err)
	}
	local("section", "rm", "公開", "--project", "ブログ", "--yes")
	local("project", "archive", "ブログ")
	local("project", "archive", "ブログ", "--undo")

	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("local-only writes queued %v", opKinds(ops))
	}
	if ts := deskTasks(t, path); len(ts) != 1 || ts[0].GID != g || ts[0].DueOn != "2026-12-24" || ts[0].StartOn != "2026-12-01" {
		t.Errorf("local tasks = %+v, want 記事 alone with its dates", ts)
	}
}

// What a local-only task does not have is the application's ErrDeskUnsupported, before
// anything is asked of Asana or written.
func TestDeskUnsupportedCommands(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	// A local task's own assignee is me, agent or none (Issue #296): a person is not one.
	if _, _, err := runCLISplit(t, "task", "assign", g, "Partner"); !errors.Is(err, desk.ErrAssignee) {
		t.Errorf("task assign Partner: %v, want desk.ErrAssignee", err)
	}
	for _, args := range [][]string{
		{"task", "tag", g, "--add", "急ぎ"},
		{"task", "like", g},
		{"task", "follow", g, "--add", "Partner"},
		{"task", "project", g, "--add", "新居"},
		{"task", "field", g, "優先度", "高"},
		{"task", "approve", g},
		{"task", "duplicate", g},
		{"task", "move", g, "--section", "今日やる", "--my-tasks"},
		{"time", "add", g, "30m"},
	} {
		_, _, err := runCLISplit(t, args...)
		if !errors.Is(err, usecase.ErrDeskUnsupported) {
			t.Errorf("%v: %v, want ErrDeskUnsupported", args, err)
		}
	}
	// an Asana task is not a local task's dependency (Issue #296)
	if _, _, err := runCLISplit(t, "task", "depend", g, "--add", "t1"); !errors.Is(err, desk.ErrDependency) {
		t.Errorf("task depend --add t1: %v, want desk.ErrDependency", err)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("refused commands queued %v", opKinds(ops))
	}
}

// task depend links local tasks; the list marks and selects them, task show says them
// (Issue #296, design.md 5.2・5.4).
func TestDeskDependCLI(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "組み立てる", "--local-only")
	a := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "部品を買う", "--local-only")
	b := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "depend", a, "--add", b)
	out, _ = mustRun(t, "task", "list", "--where", "local", "--assignee", "any")
	if !strings.Contains(out, "[待ち1]") {
		t.Errorf("list has no mark:\n%s", out)
	}
	out, _ = mustRun(t, "--json", "task", "list", "--where", "local", "--assignee", "any", "--blocked")
	if ts := decode[[]readmodel.TaskSummary](t, out); len(ts) != 1 || ts[0].GID != a {
		t.Errorf("--blocked %+v", ts)
	}
	out, _ = mustRun(t, "--json", "task", "list", "--assignee", "any", "--blocking")
	if ts := decode[[]readmodel.TaskSummary](t, out); len(ts) != 1 || ts[0].GID != b {
		t.Errorf("--blocking %+v", ts)
	}
	for _, args := range [][]string{
		{"task", "list", "--blocking", "--blocking-agent"},
		{"task", "list", "--blocking", "--where", "asana"},
		{"task", "list", "--blocked", "--awaiting-reply"},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	out, _ = mustRun(t, "task", "show", a)
	if !strings.Contains(out, "部品を買う ("+b+")") {
		t.Errorf("show:\n%s", out)
	}
	mustRun(t, "task", "depend", b, "--remove-dependent", a)
	out, _ = mustRun(t, "--json", "task", "list", "--where", "local", "--assignee", "any", "--blocked")
	if ts := decode[[]readmodel.TaskSummary](t, out); len(ts) != 0 {
		t.Errorf("still blocked %+v", ts)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("a local link queued %v", opKinds(ops))
	}
}

// --dry-run shows a change to the desk as planned (desk_…, local_only), and changes
// neither the desk nor the outbox.
func TestDeskDryRun(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only", "--dry-run")
	r := decode[dryRunResult](t, out)
	if !r.DryRun || r.TaskGID != "" {
		t.Fatalf("dry run = %+v", r)
	}
	var kinds []string
	for _, p := range r.Planned {
		kinds = append(kinds, p.Kind)
		if !p.LocalOnly || strings.HasPrefix(p.TaskGID, gid.DeskPrefix) {
			t.Errorf("planned %+v, want local_only and no gid of the copy", p)
		}
	}
	// 作業メモ is made along with its first task
	if want := []string{"desk_create_project", "desk_create_task"}; !slices.Equal(kinds, want) {
		t.Errorf("planned kinds %q, want %q", kinds, want)
	}
	if !strings.Contains(out, `"kind": "desk_create_task"`) || !strings.Contains(out, `"local_only": true`) {
		t.Errorf("json:\n%s", out)
	}
	if ts := deskTasks(t, path); len(ts) != 0 {
		t.Fatalf("a dry run made %+v", ts)
	}

	out, _ = mustRun(t, "--json", "task", "create", "手順", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "complete", g, "t1", "--dry-run")
	r = decode[dryRunResult](t, out)
	var desks, outbox int
	for _, p := range r.Planned {
		switch {
		case p.Kind == "desk_complete_task" && p.TaskGID == g && p.LocalOnly:
			desks++
		case p.Kind == "update_task" && p.TaskGID == "t1" && !p.LocalOnly:
			outbox++
		}
	}
	if desks != 1 || outbox != 1 {
		t.Errorf("planned %+v, want the desk's completion and t1's", r.Planned)
	}
	text, _ := mustRun(t, "task", "rm", g, "--dry-run")
	if !strings.Contains(text, "ローカルのタスクを消す: 手順") {
		t.Errorf("text:\n%s", text)
	}
	if ts := deskTasks(t, path); len(ts) != 1 || ts[0].Completed {
		t.Errorf("after the dry runs: %+v", ts)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("dry runs queued %v", opKinds(ops))
	}
	if files, _ := os.ReadDir(backupDir()); len(files) != 0 {
		t.Errorf("a dry run wrote the real backups: %v", files)
	}
}

// task send: one destination exactly; the dry run tells what would be sent (and the first
// characters of the comments); offline it is queued, and a second send queues nothing.
func TestDeskTaskSendOffline(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "家具を選ぶ", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "create", "寸法を測る", "--parent", g)
	mustRun(t, "comment", "add", g, "/Users/me/memo.txt を見た")

	for _, args := range [][]string{
		{"task", "send", g},
		{"task", "send", g, "--project", "新居", "--my-tasks"},
		{"task", "send", "t1", "--project", "新居"},
		{"task", "send", g, "--project", desk.DefaultProjectName(i18n.Ja)},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v should be refused", args)
		}
	}

	out, _ = mustRun(t, "--json", "task", "send", g, "--project", "新居", "--section", "家具", "--dry-run")
	r := decode[dryRunResult](t, out)
	if r.Send == nil || len(r.Send.Tasks) != 2 || len(r.Send.Comments) != 1 || r.Send.CommentsSent ||
		!strings.Contains(r.Send.Comments[0].Head, "memo.txt") {
		t.Fatalf("dry run = %+v", r)
	}
	text, _ := mustRun(t, "task", "send", g, "--project", "新居", "--dry-run")
	for _, want := range []string{"Asana にタスク「家具を選ぶ」を作る", "Asana にタスク「寸法を測る」を作る", "コメントはローカルに残す", "memo.txt"} {
		if !strings.Contains(text, want) {
			t.Errorf("dry run text lacks %q:\n%s", want, text)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Fatalf("the dry run queued %v", opKinds(ops))
	}

	out, _ = mustRun(t, "--json", "task", "send", g, "--project", "新居", "--section", "家具")
	s := decode[sendResult](t, out)
	if s.Sent || !gid.IsLocal(s.TaskGID) || len(s.Moved) != 2 || len(s.Kept) != 1 || s.Error == "" {
		t.Fatalf("offline send = %+v", s)
	}
	ops := cliOps(t, path)
	if len(ops) != 2 {
		t.Fatalf("queued %v, want the task and its subtask", opKinds(ops))
	}
	out, _ = mustRun(t, "--json", "task", "send", g, "--project", "新居")
	again := decode[sendResult](t, out)
	if !again.Already || again.TaskGID != s.TaskGID {
		t.Errorf("second send = %+v, want the first one", again)
	}
	if ops := cliOps(t, path); len(ops) != 2 {
		t.Errorf("the second send queued again: %v", opKinds(ops))
	}
	for _, op := range ops {
		if b, _ := json.Marshal(op); bytes.Contains(b, []byte(gid.DeskPrefix)) {
			t.Errorf("an outbox entry names local-only data: %s", b)
		}
	}
}

// deskCLIAsana is a fake Asana for the sends and moves of the CLI: it makes tasks,
// subtasks and comments, deletes tasks, and records every request.
type deskCLIAsana struct {
	mu   gosync.Mutex
	reqs []string
	next atomic.Int64
}

func (f *deskCLIAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.String()+" "+string(b))
	f.mu.Unlock()
	var body struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(b, &body)
	switch {
	case r.URL.Path == "/users/me":
		fmt.Fprint(w, `{"data":{"gid":"me","name":"Me"}}`)
	case r.Method == http.MethodPost && (r.URL.Path == "/tasks" || strings.HasSuffix(r.URL.Path, "/subtasks")):
		fmt.Fprintf(w, `{"data":{"gid":"%d","name":%q,"workspace":{"gid":"w1"}}}`, f.next.Add(1), body.Data["name"])
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stories"):
		fmt.Fprintf(w, `{"data":{"gid":"%d","type":"comment","text":"x"}}`, f.next.Add(1))
	case r.Method == http.MethodDelete:
		fmt.Fprint(w, `{"data":{}}`)
	case r.Method == http.MethodGet && r.URL.Path == "/tasks/t1":
		fmt.Fprint(w, `{"data":{"gid":"t1","name":"ソファを買う","notes":"3 人掛け","assignee":{"gid":"me"},"workspace":{"gid":"w1"},
			"memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}]}}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/") && strings.Count(r.URL.Path, "/") == 2:
		fmt.Fprintf(w, `{"data":{"gid":%q,"name":"task","workspace":{"gid":"w1"}}}`, strings.TrimPrefix(r.URL.Path, "/tasks/"))
	case r.Method == http.MethodGet:
		fmt.Fprint(w, `{"data":[]}`)
	default:
		fmt.Fprint(w, `{"data":{}}`)
	}
}

func (f *deskCLIAsana) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

// noDesk fails the test when a request to Asana named something local-only.
func (f *deskCLIAsana) noDesk(t *testing.T) {
	t.Helper()
	for _, r := range f.requests() {
		if strings.Contains(r, gid.DeskPrefix) {
			t.Errorf("a request to Asana names local-only data: %s", r)
		}
	}
}

// onlineDesk is deskCLIEnv logged in, with deskCLIAsana as Asana.
func onlineDesk(t *testing.T) (string, *deskCLIAsana, func(args ...string) (string, string, error)) {
	t.Helper()
	path := deskCLIEnv(t)
	t.Setenv(auth.EnvToken, "test-pat")
	fake := &deskCLIAsana{}
	fake.next.Store(7000)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return path, fake, func(args ...string) (string, string, error) {
		cmd := newTestRoot(srv.URL)
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		return out.String(), errOut.String(), err
	}
}

// Online, task send sends right away: Asana gids come back; a second send says it was sent
// and makes nothing more in Asana; the old gid shows the Asana task.
func TestDeskTaskSendOnline(t *testing.T) {
	path, fake, run := onlineDesk(t)
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	g := decode[writeResult](t, must("--json", "task", "create", "家具を選ぶ", "--local-only")).TaskGID
	must("task", "create", "寸法を測る", "--parent", g)
	if n := len(fake.requests()); n != 0 {
		t.Fatalf("local-only writes asked Asana: %v", fake.requests())
	}
	s := decode[sendResult](t, must("--json", "task", "send", g, "--project", "新居"))
	if !s.Sent || !gid.IsServer(s.TaskGID) || len(s.Moved) != 2 {
		t.Fatalf("send = %+v", s)
	}
	for _, m := range s.Moved {
		if !gid.IsServer(m.To) {
			t.Errorf("moved %s to %s, want an Asana gid", m.From, m.To)
		}
	}
	creates := func() int {
		n := 0
		for _, r := range fake.requests() {
			if strings.HasPrefix(r, "POST /tasks?") || strings.HasPrefix(r, "POST /tasks ") || (strings.HasPrefix(r, "POST ") && strings.Contains(r, "/subtasks")) {
				n++
			}
		}
		return n
	}
	if n := creates(); n != 2 {
		t.Fatalf("made %d tasks in Asana: %v", n, fake.requests())
	}
	again := decode[sendResult](t, must("--json", "task", "send", g, "--project", "新居"))
	if !again.Already || again.TaskGID != s.TaskGID || !again.Sent {
		t.Errorf("second send = %+v, want the first one's task", again)
	}
	if text := must("task", "send", g, "--project", "新居"); !strings.Contains(text, "もう Asana に上げてあります: "+s.TaskGID) {
		t.Errorf("second send text: %q", text)
	}
	if n := creates(); n != 2 {
		t.Errorf("the second send made more tasks: %v", fake.requests())
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("left in the outbox: %v", opKinds(ops))
	}
	_, errOut, err := run("--json", "task", "show", g, "--offline")
	if err != nil || !strings.Contains(errOut, "was sent to Asana as "+s.TaskGID) {
		t.Errorf("task show of the old gid: %v\n%s", err, errOut)
	}
	fake.noDesk(t)
}

// copy-local copies an Asana task to 作業メモ and tells what could not be copied; moving
// it (--remove-from-asana) needs --yes and Asana, and queues the Asana task's delete.
func TestDeskCopyLocal(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "copy-local", "t1")
	c := decode[copyResult](t, out)
	if !gid.IsDesk(c.TaskGID) || !c.LocalOnly || c.Sent || c.Tasks != 1 || !slices.Contains(c.Dropped, "assignee") || c.Removed {
		t.Fatalf("copy-local = %+v", c)
	}
	text, _ := mustRun(t, "task", "copy-local", "t2")
	if !strings.Contains(text, "ローカルに写しました") || !strings.Contains(text, "写せなかったもの:") {
		t.Errorf("text = %q", text)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("a copy queued %v", opKinds(ops))
	}
	if _, _, err := runCLISplit(t, "task", "copy-local", c.TaskGID); err == nil {
		t.Error("copying a local task should be refused")
	}
	if _, _, err := runCLISplit(t, "task", "copy-local", "t1", "--project", "新居"); err == nil {
		t.Error("an Asana project as the copy's project should be refused")
	}

	if _, _, err := runCLISplit(t, "task", "copy-local", "t1", "--remove-from-asana"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("--remove-from-asana without --yes: %v", err)
	}
	if _, _, err := runCLISplit(t, "task", "copy-local", "t1", "--remove-from-asana", "--yes"); err == nil || !strings.Contains(err.Error(), "オンライン") {
		t.Errorf("--remove-from-asana offline: %v", err)
	}
	out, _ = mustRun(t, "--json", "task", "copy-local", "t1", "--remove-from-asana", "--dry-run")
	r := decode[dryRunResult](t, out)
	var kinds []string
	for _, p := range r.Planned {
		kinds = append(kinds, p.Kind)
	}
	if !slices.Contains(kinds, "delete_task") || !slices.Contains(kinds, "desk_move_in") {
		t.Errorf("dry run of a move: %q", kinds)
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("refused moves queued %v", opKinds(ops))
	}
	if ts := deskTasks(t, path); len(ts) != 2 {
		t.Errorf("local tasks %d, want the 2 copies", len(ts))
	}
}

// copy-local of a task being sent from the desk (local:) is refused, in Japanese, naming
// the desk task it is sent from; with --remove-from-asana too.
func TestDeskCopyLocalBeingSent(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", "上げ中", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "send", g, "--project", "新居")
	local := decode[sendResult](t, out).TaskGID
	if !gid.IsLocal(local) {
		t.Fatalf("send = %s", out)
	}
	for _, args := range [][]string{
		{"task", "copy-local", local},
		{"task", "copy-local", local, "--remove-from-asana", "--yes", "--dry-run"},
	} {
		_, _, err := runCLISplit(t, args...)
		if err == nil || !strings.Contains(err.Error(), "上げている途中") || !strings.Contains(err.Error(), g) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if ts := deskTasks(t, path); len(ts) != 1 {
		t.Errorf("local tasks %d, want the one being sent", len(ts))
	}
}

func TestDeskMoveFromAsanaOnline(t *testing.T) {
	path, fake, run := onlineDesk(t)
	out, errOut, err := run("--json", "task", "copy-local", "t1", "--remove-from-asana", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	c := decode[copyResult](t, out)
	if !gid.IsDesk(c.TaskGID) || !c.Removed || c.RemovedFrom != "t1" || !c.Sent {
		t.Fatalf("move = %+v", c)
	}
	if !slices.ContainsFunc(fake.requests(), func(r string) bool { return strings.HasPrefix(r, "DELETE /tasks/t1") }) {
		t.Errorf("t1 not deleted in Asana: %v", fake.requests())
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("left in the outbox: %v", opKinds(ops))
	}
	fake.noDesk(t)
}

// project rm deletes a local project only with --yes, keeps it in the backups, and never
// looks at Asana's projects.
func TestDeskProjectRm(t *testing.T) {
	path := deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	mustRun(t, "task", "create", "記事", "--local-only", "--project", "下書き")
	if _, _, err := runCLISplit(t, "project", "rm", "下書き"); err == nil || !strings.Contains(err.Error(), "--yes") ||
		!strings.Contains(err.Error(), "タスク 1 件") {
		t.Errorf("project rm without --yes: %v", err)
	}
	if _, _, err := runCLISplit(t, "project", "rm", "新居", "--yes"); err == nil {
		t.Error("an Asana project should not be found by project rm")
	}
	out, _ := mustRun(t, "--json", "project", "rm", "下書き", "--dry-run")
	if r := decode[dryRunResult](t, out); len(r.Planned) == 0 || r.Planned[0].Kind != "desk_delete_project" {
		t.Errorf("dry run = %+v", r)
	}
	if ts := deskTasks(t, path); len(ts) != 1 {
		t.Fatalf("the dry run deleted: %+v", ts)
	}
	out, _ = mustRun(t, "--json", "project", "rm", "下書き", "--yes")
	r := decode[projectDeleteResult](t, out)
	if r.Name != "下書き" || r.Tasks != 1 || !r.LocalOnly || r.Sent || r.Backup == "" {
		t.Fatalf("project rm = %+v", r)
	}
	if fi, err := os.Stat(r.Backup); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("backup %s: %v %v", r.Backup, fi, err)
	}
	if ts := deskTasks(t, path); len(ts) != 0 {
		t.Errorf("left %+v", ts)
	}
	if text, _ := mustRun(t, "project", "list"); strings.Contains(text, "下書き") {
		t.Errorf("project list after rm:\n%s", text)
	}
}

// project list shows the local projects after Asana's, marked; project send needs Asana.
func TestDeskProjectListAndSendOffline(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "下書き", "--local-only")
	text, _ := mustRun(t, "project", "list")
	i, j := strings.Index(text, "新居"), strings.Index(text, localMark+" 下書き")
	if i < 0 || j < 0 || j < i {
		t.Errorf("project list:\n%s", text)
	}
	out, _ := mustRun(t, "--json", "project", "list")
	ps := decode[[]readmodel.ProjectView](t, out)
	if len(ps) < 2 || !ps[len(ps)-1].Place.IsDesk() || ps[0].Place.IsDesk() {
		t.Errorf("project list --json = %+v", ps)
	}
	if _, _, err := runCLISplit(t, "project", "send", "下書き"); err == nil || !strings.Contains(err.Error(), "Asana") {
		t.Errorf("project send offline: %v", err)
	}
	out, _ = mustRun(t, "--json", "project", "send", "下書き", "--dry-run")
	if r := decode[dryRunResult](t, out); len(r.Planned) == 0 || r.Planned[0].Kind != "create_project" {
		t.Errorf("project send --dry-run = %+v", r)
	}
}

// local export writes the desk as JSON, to stdout or to a file only the user reads; what
// was sent to Asana is left out.
func TestDeskLocalExport(t *testing.T) {
	_, _, run := onlineDesk(t)
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	g := decode[writeResult](t, must("--json", "task", "create", "残すメモ", "--local-only")).TaskGID
	must("comment", "add", g, "調べたこと")
	sent := decode[writeResult](t, must("--json", "task", "create", "上げるタスク", "--local-only")).TaskGID
	must("task", "send", sent, "--project", "新居")

	v := decode[usecase.DeskExport](t, must("local", "export"))
	if len(v.Projects) != 1 || v.Projects[0].Project.Name != desk.DefaultProjectName(i18n.Ja) {
		t.Fatalf("export = %+v", v)
	}
	p := v.Projects[0]
	if len(p.Tasks) != 1 || p.Tasks[0].GID != g || len(p.Comments) != 1 || p.Comments[0].TextMD != "調べたこと" {
		t.Errorf("export: tasks %+v, comments %+v; want 残すメモ and its comment, not the task sent", p.Tasks, p.Comments)
	}

	file := filepath.Join(t.TempDir(), "desk.json")
	if err := os.WriteFile(file, []byte("old"), 0o644); err != nil { // there before, readable by others
		t.Fatal(err)
	}
	if out := must("local", "export", "--output", file); out != "" {
		t.Errorf("export to a file printed %q", out)
	}
	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("export file: %v %v", fi, err)
	}
	b, _ := os.ReadFile(file)
	if got := decode[usecase.DeskExport](t, string(b)); len(got.Projects) != 1 || len(got.Projects[0].Tasks) != 1 {
		t.Errorf("export file = %s", b)
	}
	if strings.Contains(string(b), sent) {
		t.Errorf("the export has the task sent to Asana:\n%s", b)
	}
}

// --section desk:… alone makes the task in that section's local-only project: no Asana
// request, local_only, and .asana.json's Asana project is not used. With an Asana project
// or parent it is refused.
func TestDeskCreateInDeskSection(t *testing.T) {
	path, fake, run := onlineDesk(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".asana.json"), []byte(`{"project": "新居"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := getwd
	getwd = func() (string, error) { return dir, nil }
	t.Cleanup(func() { getwd = old })
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	must("project", "create", "下書き", "--local-only")
	sg := decode[writeResult](t, must("--json", "section", "create", "公開済み", "--project", "下書き")).SectionGID
	if !gid.IsDesk(sg) {
		t.Fatalf("section = %q", sg)
	}
	w := decode[writeResult](t, must("--json", "task", "create", "記事", "--section", sg))
	if !gid.IsDesk(w.TaskGID) || !w.LocalOnly || w.Sent {
		t.Fatalf("task create --section desk: = %+v", w)
	}
	d := decode[readmodel.TaskDetail](t, must("--json", "task", "show", w.TaskGID, "--offline"))
	if len(d.Memberships) != 1 || d.Memberships[0].ProjectName != "下書き" || d.Memberships[0].SectionName != "公開済み" {
		t.Errorf("made in %+v, want 下書き / 公開済み", d.Memberships)
	}
	for _, args := range [][]string{
		{"task", "create", "x", "--section", sg, "--project", "新居"},
		{"task", "create", "x", "--section", sg, "--parent", "t1"},
	} {
		if _, _, err := run(args...); err == nil {
			t.Errorf("%v should be refused", args)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("queued %v", opKinds(ops))
	}
	if n := len(fake.requests()); n != 0 {
		t.Errorf("asked Asana: %v", fake.requests())
	}
	fake.noDesk(t)
}

// local export --output does not follow a symbolic link that is there: the file it
// points at is left as it was.
func TestDeskLocalExportRefusesSymlink(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "task", "create", "メモ", "--local-only")
	dir := t.TempDir()
	target := filepath.Join(dir, "important.txt")
	if err := os.WriteFile(target, []byte("大事な中身"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "desk.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	_, _, err := runCLISplit(t, "local", "export", "--output", link)
	if err == nil || !strings.Contains(err.Error(), "シンボリックリンク") {
		t.Errorf("export to a symlink: %v", err)
	}
	if b, _ := os.ReadFile(target); string(b) != "大事な中身" {
		t.Errorf("the link's target became %q", b)
	}
}

// The text list shows a local-only subtask with its parent's local-only project, as its
// parent (a sub-subtask too), not with an empty project.
func TestDeskListSubtaskProject(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "ブログ", "--local-only")
	out, _ := mustRun(t, "--json", "task", "create", "記事", "--local-only", "--project", "ブログ")
	parent := decode[writeResult](t, out).TaskGID
	out, _ = mustRun(t, "--json", "task", "create", "構成を考える", "--parent", parent)
	sub := decode[writeResult](t, out).TaskGID
	mustRun(t, "task", "create", "見出しを並べる", "--parent", sub)
	for _, args := range [][]string{{"task", "list", "--where", "local"}, {"search", "見出し", "--where", "local"}} {
		text, _ := mustRun(t, args...)
		for _, line := range strings.Split(text, "\n") {
			if (strings.Contains(line, "構成を考える") || strings.Contains(line, "見出しを並べる")) && !strings.Contains(line, "ブログ") {
				t.Errorf("%v: the subtask's line lacks its project: %q", args, line)
			}
		}
	}
}

// An Asana task named into a local project (no --local-only) is told to use --local-only,
// the CLI's flag, not MCP's local_only: true.
func TestDeskCreateInLocalProjectNamesTheFlag(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "project", "create", "ブログ下書き", "--local-only")
	_, _, err := runCLISplit(t, "task", "create", "記事の構成", "--project", "ブログ下書き")
	if err == nil || !strings.Contains(err.Error(), "--local-only") || strings.Contains(err.Error(), "local_only") {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("not a not-found any more: %v", err)
	}
}
