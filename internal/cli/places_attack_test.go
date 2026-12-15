package cli

import (
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"slices"
	"strings"
	"testing"
)

// Issue #108 through the CLI: whether a write is sent is decided by what the use cases say
// of each write, not by the shape of a gid. These cases mix local-only and Asana tasks.

func requestsNamingDesk(reqs []string) []string {
	var out []string
	for _, r := range reqs {
		if strings.Contains(r, "desk:") {
			out = append(out, r)
		}
	}
	return out
}

func countReq(reqs []string, prefix string) int {
	n := 0
	for _, r := range reqs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// task complete with local-only and Asana tasks together, online: the Asana ones are sent
// (one request each, in the order given), the local-only ones are not, and the output is
// not local-only; with only local-only ones it is.
func TestPlacesCLICompleteMixedOnline(t *testing.T) {
	_, fake, run := onlineDesk(t)
	must := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return out
	}
	d1 := decode[writeResult](t, must("--json", "task", "create", "ローカル1", "--local-only")).TaskGID
	d2 := decode[writeResult](t, must("--json", "task", "create", "ローカル2", "--local-only")).TaskGID

	for i, tc := range []struct {
		args    []string
		asana   []string // the Asana tasks sent, in order
		wantGID string
	}{
		{[]string{d1, "t1"}, []string{"t1"}, d1 + ",t1"},
		{[]string{"t1", d1}, []string{"t1"}, "t1," + d1},
		{[]string{"t1", d1, "t2", d2}, []string{"t1", "t2"}, "t1," + d1 + ",t2," + d2},
		{[]string{d1, "t1", d2}, []string{"t1"}, d1 + ",t1," + d2},
		{[]string{d1, d1, "t1"}, []string{"t1"}, d1 + "," + d1 + ",t1"},
	} {
		verb := "complete" // alternates, so that each call changes the Asana tasks it names
		if i%2 == 1 {
			verb = "reopen"
		}
		before := len(fake.requests())
		w := decode[writeResult](t, must(append([]string{"--json", "task", verb}, tc.args...)...))
		if w.LocalOnly || !w.Sent || w.Note != "" || w.TaskGID != tc.wantGID || w.Error != "" {
			t.Errorf("%s %v = %+v, want sent, not local-only, task_gid %q", verb, tc.args, w, tc.wantGID)
		}
		reqs := fake.requests()[before:]
		if got := countReq(reqs, "PUT /tasks/"); got != len(tc.asana) {
			t.Errorf("complete %v made %d task updates, want %d: %v", tc.args, got, len(tc.asana), reqs)
		}
		for _, g := range tc.asana {
			if countReq(reqs, "PUT /tasks/"+g) == 0 {
				t.Errorf("complete %v: no update of %s: %v", tc.args, g, reqs)
			}
		}
		if bad := requestsNamingDesk(reqs); len(bad) != 0 {
			t.Errorf("complete %v told Asana of local-only data: %v", tc.args, bad)
		}
	}
	// the text output of a mix says it was sent; of local-only ones only, that it stayed
	if out := must("task", "reopen", d1, "t1"); !strings.Contains(out, "（Asana に送信しました）") || strings.Contains(out, "ローカルだけ") {
		t.Errorf("mixed text = %q", out)
	}
	before := len(fake.requests())
	if out := must("task", "reopen", d1, d2); !strings.Contains(out, "2 件を更新しました（ローカルだけ。Asana には送りません）") {
		t.Errorf("local-only text = %q", out)
	}
	w := decode[writeResult](t, must("--json", "task", "complete", d1, d2))
	if !w.LocalOnly || w.Sent || w.Note != tNoteLocalOnly.In(i18n.Ja) || w.TaskGID != d1+","+d2 {
		t.Errorf("local-only complete = %+v", w)
	}
	if got := fake.requests()[before:]; len(got) != 0 {
		t.Errorf("local-only tasks asked Asana: %v", got)
	}
}

// Offline, the same mix queues the Asana task only, is not local-only, and is not sent.
func TestPlacesCLICompleteMixedOffline(t *testing.T) {
	path := deskCLIEnv(t)
	d := decode[writeResult](t, func() string {
		o, _ := mustRun(t, "--json", "task", "create", "ローカル", "--local-only")
		return o
	}()).TaskGID
	for _, args := range [][]string{{d, "t1"}, {"t1", d}} {
		out, _ := mustRun(t, append([]string{"--json", "task", "complete"}, args...)...)
		w := decode[writeResult](t, out)
		if w.LocalOnly || w.Sent || w.Note != "" || w.Error == "" || w.TaskGID != strings.Join(args, ",") {
			t.Errorf("offline complete %v = %+v", args, w)
		}
	}
	ops := cliOps(t, path)
	if kinds := opKinds(ops); len(kinds) == 0 || slices.ContainsFunc(kinds, func(k string) bool { return k != "update_task:t1" }) {
		t.Errorf("queued %v, want only updates of t1", kinds)
	}
	for _, k := range opKinds(ops) {
		if strings.Contains(k, "desk:") {
			t.Errorf("queued a local-only task: %s", k)
		}
	}
}

// The writes of Asana data through the CLI are sent at once, and say so, while the same
// writes on local-only data are not (Issue #108: the section, comment, parent, move and
// project commands).
func TestPlacesCLIWritesSendOrStay(t *testing.T) {
	_, fake, run := onlineDesk(t)
	must := func(args ...string) writeResult {
		t.Helper()
		out, errOut, err := run(append([]string{"--json"}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return decode[writeResult](t, out)
	}
	pg := decode[projectWriteResult](t, func() string { o, _, _ := run("--json", "project", "create", "下書", "--local-only"); return o }()).ProjectGID
	d := must("task", "create", "ローカル", "--local-only", "--project", "下書").TaskGID
	d2 := must("task", "create", "ローカル2", "--local-only", "--project", "下書").TaskGID
	if len(fake.requests()) != 0 {
		t.Fatalf("local-only creates asked Asana: %v", fake.requests())
	}
	local := func(args ...string) writeResult {
		t.Helper()
		before := len(fake.requests())
		w := must(args...)
		if !w.LocalOnly || w.Sent || w.Note != tNoteLocalOnly.In(i18n.Ja) || w.Push != nil {
			t.Errorf("%v = %+v, want local-only", args, w)
		}
		if got := fake.requests()[before:]; len(got) != 0 {
			t.Errorf("%v asked Asana: %v", args, got)
		}
		return w
	}
	sent := func(want string, args ...string) writeResult {
		t.Helper()
		before := len(fake.requests())
		w := must(args...)
		if w.LocalOnly || !w.Sent || w.Note != "" || w.Error != "" {
			t.Errorf("%v = %+v, want sent", args, w)
		}
		if got := strings.Join(fake.requests()[before:], "\n"); !strings.Contains(got, want) {
			t.Errorf("%v: requests %q lack %q", args, got, want)
		}
		return w
	}

	// sections
	sg := local("section", "create", "段", "--project", "下書").SectionGID
	local("section", "rename", sg, "段2", "--project", "下書")
	local("section", "rename", "段2", "段3", "--project", "下書")
	local("section", "move", "段3", "--project", pg, "--before", desk.FirstSectionName(i18n.Ja))
	local("task", "move", d, "--section", "段3")
	local("task", "move", d, "--section", desk.FirstSectionName(i18n.Ja))
	local("section", "rm", "段3", "--project", "下書", "--yes")
	asg := sent("/projects/p1/sections", "section", "create", "倉庫", "--project", "p1").SectionGID
	if asg == "" {
		t.Error("section create on Asana returned no section")
	}
	sent("/sections/s2/addTask", "task", "move", "t1", "--section", "s2")
	// comments
	c := local("comment", "add", d, "メモ")
	if c.CommentID == "" {
		t.Error("comment add on the desk returned no comment")
	}
	local("comment", "edit", c.CommentID, "直した")
	local("comment", "delete", c.CommentID, "--yes")
	ac := sent("/tasks/t1/stories", "comment", "add", "t1", "こんにちは")
	if ac.CommentID == "" {
		t.Error("comment add on Asana returned no comment")
	}
	// parent, delete, complete
	local("task", "parent", d2, d)
	local("task", "parent", d2, "--none")
	sent("/tasks/t2/setParent", "task", "parent", "t2", "t1")
	local("task", "complete", d)
	sent("PUT /tasks/t1", "task", "complete", "t1")
	local("task", "rm", d2, "--yes")
	sent("DELETE /tasks/t2", "task", "rm", "t2", "--yes")
	// project edits
	local("project", "edit", "下書", "--notes", "説明")
	local("project", "archive", "下書")
	local("project", "archive", "下書", "--undo")
	if bad := requestsNamingDesk(fake.requests()); len(bad) != 0 {
		t.Errorf("a request to Asana named local-only data: %v", bad)
	}
}

// What a local-only task or project does not have is refused with the words it always had,
// from every command that sets it, and nothing is queued or asked.
func TestPlacesCLIUnsupportedWords(t *testing.T) {
	path, fake, run := onlineDesk(t)
	out, _, err := run("--json", "task", "create", "ローカル", "--local-only")
	if err != nil {
		t.Fatal(err)
	}
	d := decode[writeResult](t, out).TaskGID
	out, _, err = run("--json", "project", "create", "下書", "--local-only")
	if err != nil {
		t.Fatal(err)
	}
	pg := decode[projectWriteResult](t, out).ProjectGID

	const taskTail = " cannot be set on a local-only task (supported: name, notes, completed, due_on, start_on); send_to_asana it first"
	const projTail = " cannot be set on a local-only project (supported: name, notes, color, archived); send_to_asana it first"
	for _, tc := range []struct {
		args  []string
		field string
	}{
		{[]string{"task", "field", d, "優先度", "高"}, "custom_fields"},
		{[]string{"task", "field", d, "優先度", "--clear"}, "custom_fields"},
		{[]string{"task", "assign", d, "none"}, "assignee"},
		{[]string{"task", "assign", d, "Partner"}, "assignee"},
		{[]string{"task", "like", d}, "liked"},
		{[]string{"task", "like", d, "--off"}, "liked"},
		{[]string{"task", "tag", d, "--add", "急ぎ"}, "tags"},
		{[]string{"task", "tag", d, "--remove", "急ぎ"}, "tags"},
		{[]string{"task", "follow", d, "--add", "me"}, "followers"},
		{[]string{"task", "project", d, "--add", "p1"}, "projects"},
		{[]string{"task", "depend", d, "--add", "t1"}, "dependencies"},
		{[]string{"task", "depend", d, "--add-dependent", "t1"}, "dependents"},
		{[]string{"task", "type", d, "milestone"}, "resource_subtype"},
		{[]string{"task", "approve", d}, "approval_status"},
	} {
		_, _, err := run(append([]string{"--json"}, tc.args...)...)
		want := "task " + d + ": " + tc.field + taskTail
		if err == nil || err.Error() != want {
			t.Errorf("%v:\n got %v\nwant %s", tc.args, err, want)
		}
	}
	for _, tc := range []struct {
		args  []string
		field string
	}{
		{[]string{"project", "edit", pg, "--owner", "me"}, "owner"},
		{[]string{"project", "edit", pg, "--due", "2026-12-01"}, "due_on"},
		{[]string{"project", "edit", pg, "--start", "2026-11-01", "--due", "2026-12-01"}, "start_on, due_on"},
	} {
		_, _, err := run(append([]string{"--json"}, tc.args...)...)
		want := "project " + pg + ": " + tc.field + projTail
		if err == nil || err.Error() != want {
			t.Errorf("%v:\n got %v\nwant %s", tc.args, err, want)
		}
	}
	if ops := cliOps(t, path); len(ops) != 0 {
		t.Errorf("a refusal queued %v", opKinds(ops))
	}
	for _, r := range fake.requests() {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("a refusal wrote to Asana: %s", r)
		}
	}
}

// project create / archive: a local-only project is made and archived without Asana, even
// offline and without a login; an Asana one needs Asana and is sent through it online.
func TestPlacesCLIProjectsOnlineAndOffline(t *testing.T) {
	deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "project", "create", "ローカル", "--local-only")
	pw := decode[projectWriteResult](t, out)
	if !pw.LocalOnly || pw.Sent || pw.Note != tNoteLocalOnly.In(i18n.Ja) || !strings.HasPrefix(pw.ProjectGID, "desk:") {
		t.Errorf("local project create = %+v", pw)
	}
	for _, args := range [][]string{{"project", "archive", "ローカル"}, {"project", "archive", "ローカル", "--undo"}} {
		out, _ := mustRun(t, append([]string{"--json"}, args...)...)
		if w := decode[writeResult](t, out); !w.LocalOnly || w.Sent {
			t.Errorf("%v = %+v", args, w)
		}
	}
	for _, args := range [][]string{{"project", "create", "新規"}, {"project", "archive", "新居"}} {
		if _, _, err := runCLISplit(t, args...); err == nil || !strings.Contains(err.Error(), "Asana に接続できません") {
			t.Errorf("offline %v: %v", args, err)
		}
	}
	// online: the Asana ones are written at once
	_, fake, run := onlineDesk(t)
	if _, _, err := run("project", "create", "新規"); err != nil {
		t.Fatal(err)
	}
	if countReq(fake.requests(), "POST /projects") == 0 {
		t.Errorf("project create did not ask Asana: %v", fake.requests())
	}
}
