package cli

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// Issue #367 stage 3, attacks on the reading commands of asagao chrome host over a real
// store.

// chromeExec runs the statements on the store at path, as no asagao command would.
func chromeExec(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// answerData is the data of a successful answer to cmd.
func (h *chromeHost) data(cmd, args string, v any) string {
	h.t.Helper()
	b := h.askWith(cmd, args)
	var m struct {
		OK   bool
		Data json.RawMessage
	}
	if err := json.Unmarshal(b, &m); err != nil || !m.OK || json.Unmarshal(m.Data, v) != nil {
		h.t.Fatalf("%s %s: %.500s", cmd, args, b)
	}
	return string(b)
}

type chromeTasks struct {
	Name  string
	Tasks []struct {
		GID, Name string
		Completed bool
		Subtasks  int
		Awaiting  bool
	}
}

func (c chromeTasks) names() string {
	var out []string
	for _, t := range c.Tasks {
		out = append(out, t.Name)
	}
	return c.Name + ":" + strings.Join(out, "+")
}

func sectionNames(ss []chromeTasks) string {
	var out []string
	for _, s := range ss {
		out = append(out, s.names())
	}
	return strings.Join(out, " ")
}

type chromePage struct {
	Kind    string
	Project *struct {
		Sections []chromeTasks
		Total    int `json:"tasks_total"`
		Anchored []struct {
			GID, Name string
			Completed bool
		}
		AnchoredTotal int `json:"anchored_total"`
	}
}

// Sections, subtasks, what is in two projects and what was completed, as the real store
// reads them.
func TestChromeHostAttackListsOfProjects(t *testing.T) {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "tui", Tool: "test"})
	c := newApprovalCLI(t, "", 0o600, "")
	k := keepLocal(t, c.dbPath)
	chromeExec(t, c.dbPath,
		`INSERT INTO projects(gid, workspace_gid, name) VALUES('2002', 'w1', '別のプロジェクト')`,
		// 1003 is in both projects, and completed
		`INSERT INTO task_memberships(task_gid, project_gid, section_gid) VALUES('1003', '2002', '')`,
		`UPDATE tasks SET completed = 1 WHERE gid = '1003'`,
		`INSERT INTO sections(gid, project_gid, name, position) VALUES('2999', '2001', 'あとから', 0)`,
		`UPDATE sections SET position = 1 WHERE gid = '3001'`,
	)
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	me := wire.UseCases(st).WithDesk(desk.ByTUI, t.TempDir()).Desk(time.Now)
	id := func(g string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2001", Name: "節なし"}))
	id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2001", SectionGID: "2999", Name: "先の節"}))
	placed := id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2001", SectionGID: "3001", Name: "親"}))
	id(me.CreateTask(ctx, desk.NewTask{ParentGID: placed, Name: "置いた子"}))
	id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2001", SectionGID: "3001", Name: "済んだ", Completed: true}))
	id(me.CreateTask(ctx, desk.NewTask{ProjectGID: "2002", Name: "よその"}))
	sec := id(me.CreateTask(ctx, desk.NewTask{ProjectGID: k.project, Name: "二つめ"}))
	sub := id(me.CreateTask(ctx, desk.NewTask{ParentGID: sec, Name: "深い子"}))

	h := startChromeHost(t, testWiring())
	var p chromePage
	h.data("page", `{"url":"https://app.asana.com/0/2001/list"}`, &p)
	// Asana's order of the sections (one created without a section is in the first); no
	// subtask, none done
	if got := sectionNames(p.Project.Sections); got != "あとから:節なし+先の節 前半:置いたタスク+親" {
		t.Errorf("sections: %s", got)
	}
	if p.Project.Total != 4 {
		t.Errorf("total %d", p.Project.Total)
	}
	anchored := func() string {
		var out []string
		for _, a := range p.Project.Anchored {
			out = append(out, fmt.Sprint(a.GID, " ", a.Completed))
		}
		return strings.Join(out, ",")
	}
	if got := anchored(); got != "1003 true" || p.Project.AnchoredTotal != 1 {
		t.Errorf("anchored of 2001: %s (%d)", got, p.Project.AnchoredTotal)
	}
	h.data("page", `{"url":"https://app.asana.com/0/2002/list"}`, &p)
	if got := anchored(); got != "1003 true" || p.Project.Total != 1 {
		t.Errorf("2002: %s, %d", got, p.Project.Total)
	}

	// a local project counts its subtasks as open, its list does not have them
	var pr struct {
		Open     int
		Total    int `json:"tasks_total"`
		Sections []chromeTasks
	}
	h.data("project", `{"gid":"`+k.project+`"}`, &pr)
	got := sectionNames(pr.Sections)
	if pr.Total != 2 || pr.Open != 4 || strings.Contains(got, "子") || !strings.Contains(got, "二つめ") {
		t.Errorf("%d of %d open: %s", pr.Total, pr.Open, got)
	}

	type local struct {
		Task struct {
			Name, Project string
			Parent        *struct{ GID, Name string }
		}
	}
	for g, want := range map[string]string{sub: sec + " 二つめ", sec: ""} {
		var d local
		h.data("task", `{"gid":"`+g+`"}`, &d)
		got := ""
		if d.Task.Parent != nil {
			got = d.Task.Parent.GID + " " + d.Task.Parent.Name
		}
		if got != want {
			t.Errorf("%s: parent %q, want %q", d.Task.Name, got, want)
		}
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, %q", err, h.stderr.String())
	}
}

// A local task that was sent away, to Asana or to GitHub, and a conversation deleted since.
func TestChromeHostAttackSentAndGone(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	k := keepLocal(t, c.dbPath)
	h := startChromeHost(t, testWiring())
	task := func() string { return string(h.askWith("task", `{"gid":"`+k.task+`"}`)) }
	unsent := `DELETE FROM item_links WHERE kind = 'sent' AND src_id = '` + k.task + `'`
	for _, s := range []struct{ place, to, state, want string }{
		{"asana", "1001", "done", `"data":{"moved_to":"1001"}}`}, // in the cache
		{"asana", "5555", "done", `"data":{"moved_to":"5555"}}`}, // not in the cache
		{"github", "gh:PVTI_abc", "done", `"error":{"code":"not_found"}}`},
		{"asana", "local:0000000001", "sending", `"name":"調べる"`}, // still shown as it is
		{"github", "gh:new:aaaaaaaaaaaaaaaaaaaaaa", "sending", `"name":"調べる"`},
	} {
		chromeExec(t, c.dbPath, unsent, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, created_at, updated_at)
			VALUES('sent', 'desk', '`+k.task+`', '`+s.place+`', '`+s.to+`', '`+s.state+`', '', '')`)
		if got := task(); !strings.Contains(got, s.want) {
			t.Errorf("sent to %s: %s", s.to, got)
		}
		// one that is gone to the other side is in no list of the desk
		var pr struct {
			Total int `json:"tasks_total"`
		}
		h.data("project", `{"gid":"`+k.project+`"}`, &pr)
		if want := map[string]int{"done": 0, "sending": 1}[s.state]; pr.Total != want {
			t.Errorf("sent to %s: %d in the project, want %d", s.to, pr.Total, want)
		}
	}
	chromeExec(t, c.dbPath, unsent)

	answer := func() string { return string(h.askWith("answer", `{"id":"`+k.answered+`"}`)) }
	if got := answer(); !strings.Contains(got, "こうしました") {
		t.Fatal(got)
	}
	chromeExec(t, c.dbPath, `DELETE FROM agent_chat_turns`, `DELETE FROM agent_chats`)
	if got := answer(); !strings.HasSuffix(got, `"ok":false,"error":{"code":"not_found"}}`) {
		t.Errorf("deleted conversation: %s", got)
	}
	// the one given back has no conversation and is still shown
	if got := string(h.askWith("answer", `{"id":"`+k.returned+`"}`)); !strings.Contains(got, "できません") {
		t.Error(got)
	}
	if err := h.end(); err != nil {
		t.Error(err)
	}
}

// Pull requests linked by hand, with GitHub in use by gh's token: shown from the store,
// without running gh.
func TestChromeHostAttackPulls(t *testing.T) {
	ctx := context.Background()
	c := newApprovalCLI(t, "[github]\ntoken = \"gh\"\nrepos = [\"o/r\"]\n", 0o600, "")
	k := keepLocal(t, c.dbPath)
	bin := t.TempDir()
	ran := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n: > '"+ran+"'\necho tok\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, l := range [][2]string{{"gh:PR_a", "1003"}, {"gh:PR_pending", "1003"}, {"gh:PR_a", k.task}, {"gh:PR_gone", k.task}} {
		if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: l[0], Task: l[1], Actor: "tui"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	chromeExec(t, c.dbPath,
		`INSERT INTO gh_pulls(id, repo, number, title, state, ci, refs, updated_at, fetched_at)
			VALUES('gh:PR_a', 'o/r', 7, '直す' || char(27) || '[31m', 'open', 'failure', '[]', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO gh_pulls(id, repo, number, title, state, refs, missing, updated_at, fetched_at)
			VALUES('gh:PR_gone', '../../etc', 8, '消えた', 'open', '[]', 1, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	_ = st.Close()

	w := testWiring() // with GitHub's provider, as cmd/asagao opens the store
	w.OpenStoreReadOnly = StoreOpener(wire.OpenStoreReadOnly, wire.UseCases, wire.Port,
		GitHubOf[*store.Store](wire.GitHub, wire.PullLinks))
	h := startChromeHost(t, w)
	for _, m := range [][2]string{{"page", `{"url":"https://app.asana.com/0/2001/1003"}`}, {"task", `{"gid":"` + k.task + `"}`}} {
		got := string(h.askWith(m[0], m[1]))
		for _, want := range []string{`"pulls_total":2`, `"url":"https://github.com/o/r/pull/7"`, `"ci_failed":true`, "直す"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s in %s", m[0], want, got)
			}
		}
		for _, no := range []string{`\u001b`, "\x1b", "etc/pull", "store.db", "test-pat"} {
			if strings.Contains(got, no) {
				t.Errorf("%s: %q is in %s", m[0], no, got)
			}
		}
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, %q", err, h.stderr.String())
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("gh was run")
	}
}

// What is in the store may be of any size and any bytes: every command still answers,
// within the size, in UTF-8, without control characters, and writes nothing.
func TestChromeHostAttackSpoiltStore(t *testing.T) {
	c := newApprovalCLI(t, "", 0o600, "")
	k := keepLocal(t, c.dbPath)
	if out, err := c.run("task", "complete", "1001"); err != nil {
		t.Fatal(out, err)
	}
	// 200,000 times: ESC, a byte that is no UTF-8, U+2028
	bad := `CAST(replace(hex(zeroblob(100000)), '00', CAST(x'1bffe280a8' AS TEXT)) AS TEXT)`
	chromeExec(t, c.dbPath,
		`UPDATE tasks SET name = `+bad+`, notes = `+bad,
		`UPDATE projects SET name = `+bad,
		`UPDATE sections SET name = `+bad,
		`UPDATE desk_projects SET name = `+bad+`, notes_md = `+bad,
		`UPDATE desk_tasks SET name = `+bad+`, notes_md = `+bad,
		`UPDATE desk_comments SET text_md = `+bad,
		`UPDATE desk_anchors SET name = `+bad,
		`UPDATE desk_activity SET name = `+bad+`, by = `+bad,
		`UPDATE agent_requests SET target_name = `+bad+`, question = `+bad+`, reason = `+bad+`, watcher_by = `+bad,
		`UPDATE agent_chat_turns SET answer = `+bad+`, question = `+bad,
	)
	sum := func() [32]byte {
		b, err := os.ReadFile(c.dbPath)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	before := sum()
	h := startChromeHost(t, testWiring())
	msgs := k.messages()
	msgs = append(msgs, hostMessage{cmd: "poll", args: "{}"}, hostMessage{cmd: "hello", args: "{}"})
	for _, m := range msgs {
		got := string(h.askWith(m.cmd, m.args))
		if !strings.Contains(got[:40], `"ok":true`) || len(got) > 1_000_000 || !utf8.ValidString(got) {
			t.Errorf("%s %s: %d bytes: %.300s", m.cmd, m.args, len(got), got)
		}
		for _, no := range []string{`\u001b`, keptWatcher, "SELECT", "store.db"} {
			if strings.Contains(got, no) {
				t.Errorf("%s %s: %q is in the answer", m.cmd, m.args, no)
			}
		}
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, %q", err, h.stderr.String())
	}
	if sum() != before {
		t.Error("the store changed")
	}
}

// The store is written while the host reads it: every command answers, and what is written
// is there at the next one.
func TestChromeHostAttackWhileWritten(t *testing.T) {
	ctx := audit.WithWho(context.Background(), audit.Who{By: "tui", Tool: "test"})
	c := newApprovalCLI(t, "", 0o600, "")
	k := keepLocal(t, c.dbPath)
	st, err := wire.OpenStore(ctx, c.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	uc := wire.UseCases(st).WithDesk(desk.ByTUI, t.TempDir())
	me := uc.Desk(time.Now)

	h := startChromeHost(t, testWiring())
	var first struct{ Rev string }
	h.data("poll", "{}", &first)

	// each question lets one more write go: they run at the same time
	turns := make(chan struct{})
	var wg sync.WaitGroup
	written := 0
	wg.Add(1)
	go func() {
		defer wg.Done()
		failed := false
		for range turns {
			if failed {
				continue
			}
			g, err := me.CreateTask(ctx, desk.NewTask{ProjectGID: k.project, Name: "増える"})
			if err == nil {
				_, err = me.AddComment(ctx, g, "一言")
			}
			if err != nil {
				t.Error(err)
				failed = true
				continue
			}
			written++
		}
	}()
	for range 15 {
		for _, m := range k.messages() {
			turns <- struct{}{}
			if got := string(h.askWith(m.cmd, m.args)); !strings.Contains(got[:40], `"ok":true`) {
				t.Errorf("%s: %.300s", m.cmd, got)
			}
		}
	}
	close(turns)
	wg.Wait()

	var last struct{ Rev string }
	h.data("poll", "{}", &last)
	var pr struct {
		Total int `json:"tasks_total"`
	}
	h.data("project", `{"gid":"`+k.project+`"}`, &pr)
	if written == 0 || last.Rev == first.Rev || pr.Total != written+1 {
		t.Errorf("written %d, total %d, rev %s then %s", written, pr.Total, first.Rev, last.Rev)
	}
	if err := h.end(); err != nil || h.stderr.Len() > 0 {
		t.Errorf("%v, %q", err, h.stderr.String())
	}
}
