package chromehost

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/agentwatch"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// msg is a message of the command cmd with args ("" for none).
func msg(cmd, args string) string {
	if args != "" {
		args = `,"args":` + args
	}
	return `{"v":1,"id":7,"lang":"ja","cmd":"` + cmd + `"` + args + `}`
}

// data is what cmd answers, read into v.
func data(t *testing.T, f *fakeStore, cmd, args string, v any) {
	t.Helper()
	got := serve(t, f.options(), frame(msg(cmd, args)))
	var m struct {
		OK   bool
		Data json.RawMessage
	}
	if len(got) != 1 || json.Unmarshal([]byte(got[0]), &m) != nil || !m.OK || json.Unmarshal(m.Data, v) != nil {
		t.Fatalf("%s %s: %s", cmd, args, got)
	}
}

func urlArgs(url string) string {
	b, _ := json.Marshal(map[string]string{"url": url})
	return string(b)
}

func TestArgumentsRefused(t *testing.T) {
	id := `"req:00000000000000c1"`
	many := func(n int) string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = fmt.Sprintf(`"req:%016x"`, i)
		}
		return `{"answers":[` + strings.Join(ids, ",") + `]}`
	}
	for _, c := range [][2]string{
		{"page", ""}, {"page", `{}`}, {"page", `{"url":null}`}, {"page", `{"url":1}`}, {"page", `{"url":"x","gid":"1"}`}, {"page", `[]`},
		{"local", `{"gid":"desk:00000000000000a1"}`},
		{"project", ""}, {"project", `{"gid":"` + sampleProject + `"}`}, {"project", `{"gid":"desk:"}`}, {"project", `{"gid":"desk:00000000000000A1"}`},
		{"project", `{"gid":"desk:00000000000000a1 "}`}, {"project", `{"gid":"desk:00000000000000a11"}`}, {"project", `{"gid":"gh:PVTI_1"}`},
		{"task", ""}, {"task", `{"gid":"` + sampleTask + `"}`}, {"task", `{"gid":"local:00000000000000b1"}`}, {"task", `{"gid":"desk:../../../../../e"}`},
		{"task", `{"gid":["desk:00000000000000b1"]}`},
		{"queue", many(maxAsked + 1)}, {"queue", `{"answers":[` + id + `,"req:1"]}`}, {"queue", `{"answers":["w:0123456789abcdef0123456789abcdef"]}`},
		{"queue", `{"answers":` + id + `}`}, {"queue", `{"answers":[1]}`}, {"queue", `{"x":1}`},
		{"answer", ""}, {"answer", `{"id":""}`}, {"answer", `{"id":"chat:00000000000000d1"}`}, {"answer", `{"id":"req:00000000000000cg"}`},
	} {
		if got := serve(t, sampleStore().options(), frame(msg(c[0], c[1]))); len(got) != 1 || got[0] != fails(7, "bad_request") {
			t.Errorf("%s %s: %s", c[0], c[1], got)
		}
	}
	var q queueData
	data(t, sampleStore(), "queue", many(maxAsked), &q) // (it fits in a message)
	if q.Answers == nil || len(q.Answers) != 0 {
		t.Errorf("answers that are not there: %+v", q.Answers)
	}
}

// What is not there is not_found, whether never there, open, cancelled, sent to GitHub, or
// with its answer deleted.
func TestNotFound(t *testing.T) {
	f := sampleStore()
	f.reads["desk:00000000000000f1"] = app.TaskRead{MovedTo: "gh:PVTI_x"}
	f.requests = append(f.requests, agentwatch.Request{ID: "req:00000000000000f1", State: agentwatch.Waiting},
		agentwatch.Request{ID: "req:00000000000000f2", State: agentwatch.Cancelled},
		agentwatch.Request{ID: "req:00000000000000f3", State: agentwatch.Answered},
		agentwatch.Request{ID: "req:00000000000000f4", State: agentwatch.Answered, ChatID: "chat:00000000000000d1", TurnSeq: 9})
	for _, c := range [][2]string{
		{"project", `{"gid":"desk:00000000000000ff"}`}, {"task", `{"gid":"desk:00000000000000ff"}`}, {"task", `{"gid":"desk:00000000000000f1"}`},
		{"answer", `{"id":"req:00000000000000ff"}`}, {"answer", `{"id":"req:00000000000000f1"}`}, {"answer", `{"id":"req:00000000000000f2"}`},
		{"answer", `{"id":"req:00000000000000f3"}`}, {"answer", `{"id":"req:00000000000000f4"}`}, {"answer", `{"id":"` + sampleAnswerGone + `"}`},
	} {
		if got := serve(t, f.options(), frame(msg(c[0], c[1]))); len(got) != 1 || got[0] != fails(7, "not_found") {
			t.Errorf("%s %s: %s", c[0], c[1], got)
		}
	}
	var q queueData
	data(t, f, "queue", `{"answers":["req:00000000000000f1","req:00000000000000f2","`+sampleAnswered+`","`+strings.ToUpper(sampleAnswered)+`"]}`, &q)
	if len(q.Answers) != 1 || q.Answers[0].ID != sampleAnswered {
		t.Errorf("%+v", q.Answers)
	}
}

// Every read that fails is the failure of its command, with only its kind.
func TestReadsFail(t *testing.T) {
	for name, m := range samples {
		f := sampleStore()
		f.err = errors.New("SELECT /Users/someone")
		want := fails(1, "internal")
		if name == "page-none" || name == "add-comment" { // (they read nothing)
			continue
		}
		// (a command that may write answers nothing once the input ended)
		serve := serve
		if name == "pull-task" {
			serve = serveOpen
		}
		if got := serve(t, f.options(), frame(`{"v":1,"id":1,"lang":"ja",`+m+`}`)); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestPageKinds(t *testing.T) {
	for url, want := range map[string]string{
		"https://app.asana.com/0/" + sampleProject + "/" + sampleTask:                             "task " + sampleTask,
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask + "?focus=1": "task " + sampleTask,
		"https://app.asana.com/1/1/project/" + sampleProject:                                      "project " + sampleProject,
		"https://app.asana.com/0/" + sampleProject + "/board":                                     "project " + sampleProject,
		"https://app.asana.com.evil.example/0/1/" + sampleTask:                                    "none",
		"https://app.asana.com@evil.example/0/1/" + sampleTask:                                    "none",
		"http://app.asana.com/0/1/" + sampleTask:                                                  "none",
		"https://app.asana.com/0/1/" + sampleDeskTask:                                             "none",
		"https://app.asana.com/0/1/" + strings.Repeat("1", 33):                                    "none",
		"https://app.asana.com/0/1/" + sampleTask + "?" + strings.Repeat("a", 2048):               "none",
		"": "none",
	} {
		var p pageData
		f := sampleStore()
		data(t, f, "page", urlArgs(url), &p)
		got := p.Kind
		if p.Task != nil {
			got += " " + p.Task.GID
		}
		if p.Project != nil {
			got += " " + p.Project.GID
		}
		if got != want {
			t.Errorf("%s: %s, want %s", url, got, want)
		}
	}
}

// With of "project" (version 2), page is the project whose list is behind the detail of a
// task, and none where the address names no project. Any other of is refused, and so is of
// without an address.
func TestPageOfProject(t *testing.T) {
	ask := func(args string) []string {
		return serve(t, sampleStore().options(), frame(`{"v":2,"id":7,"lang":"ja","cmd":"page","args":`+args+`}`))
	}
	for url, want := range map[string]string{
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask:                sampleProject,
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask + "/f":         sampleProject,
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleAbsent:              sampleProject,
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask + "/comment/5": sampleProject,
		"https://app.asana.com/0/" + sampleProject + "/" + sampleTask + "/f":                        sampleProject,
		"https://app.asana.com/1/1/project/" + sampleProject + "/list/77":                           sampleProject,
		"https://app.asana.com/0/" + sampleProject + "/board":                                       sampleProject,
		"https://app.asana.com/0/0/" + sampleTask + "/f":                                            "",
		"https://app.asana.com/1/1/task/" + sampleTask:                                              "",
		"https://app.asana.com/1/1/inbox/2/item/" + sampleTask + "/story/4":                         "",
		"https://app.asana.com/1/1/home":                                                            "",
		"https://app.asana.com.evil.example/1/1/project/" + sampleProject + "/task/" + sampleTask:   "",
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleDeskTask:            "",
		"": "",
	} {
		b, _ := json.Marshal(map[string]string{"url": url, "of": "project"})
		got := ask(string(b))
		var m struct {
			OK   bool
			Data pageData
		}
		if len(got) != 1 || json.Unmarshal([]byte(got[0]), &m) != nil || !m.OK {
			t.Fatalf("%s: %s", url, got)
		}
		switch {
		case want == "" && (m.Data.Kind != pageNone || m.Data.Project != nil || m.Data.Task != nil):
			t.Errorf("%s: %s, want none", url, got)
		case want != "" && (m.Data.Kind != pageProject || m.Data.Project == nil || m.Data.Project.GID != want || m.Data.Task != nil):
			t.Errorf("%s: %s, want the project %s", url, got, want)
		}
	}
	// the same project as its own page gives, whichever task is open before it
	list := ask(`{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/list","of":"project"}`)
	plain := ask(`{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/list"}`)
	for _, g := range []string{sampleTask, sampleOther, sampleAbsent} {
		if got := ask(`{"url":"https://app.asana.com/1/1/project/` + sampleProject + `/task/` + g + `","of":"project"}`); got[0] != list[0] || got[0] != plain[0] {
			t.Errorf("behind the task %s: %s\nwant %s", g, got, list)
		}
	}
	for _, args := range []string{`{"of":"project"}`, `{"url":"https://app.asana.com/0/1/2","of":"task"}`, `{"url":"https://app.asana.com/0/1/2","of":""}`,
		`{"url":"https://app.asana.com/0/1/2","of":null,"x":1}`, `{"url":"https://app.asana.com/0/1/2","of":["project"]}`, `{"url":"https://app.asana.com/0/1/2","of":"Project"}`} {
		if got := ask(args); len(got) != 1 || got[0] != fails2(7, "bad_request") {
			t.Errorf("%s: %s", args, got)
		}
	}
}

// What Asana's page shows by itself is not given.
func TestPageLeavesAsanasTextOut(t *testing.T) {
	for _, name := range []string{"page-task", "page-project"} {
		got := serve(t, sampleStore().options(), frame(`{"v":1,"id":1,"lang":"ja",`+samples[name]+`}`))
		for _, s := range []string{"Asana の説明", "Asana のコメント", "Asana の概要"} {
			if strings.Contains(got[0], s) {
				t.Errorf("%s: %q is in %s", name, s, got[0])
			}
		}
	}
}

// 500 comments: the newest 10, the oldest of them first, and that there are 500.
func TestLongConversation(t *testing.T) {
	f := sampleStore()
	var rows []readmodel.DeskCommentRow
	var said []readmodel.StoryView
	for i := range 500 {
		s := fmt.Sprint("c", i)
		rows = append(rows, readmodel.DeskCommentRow{TextMD: s})
		said = append(said, readmodel.StoryView{Type: "comment", Text: s}, readmodel.StoryView{Type: "system", Text: "moved"})
	}
	f.anchored[sampleTask] = readmodel.DeskAnchored{Comments: rows, CommentsTotal: 500}
	f.reads[sampleDeskTask].Task.Stories = said
	var p pageData
	data(t, f, "page", urlArgs("https://app.asana.com/0/0/"+sampleTask+"/f"), &p)
	var d taskData
	data(t, f, "task", `{"gid":"`+sampleDeskTask+`"}`, &d)
	for name, a := range map[string]attached{"page": p.Task.attached, "task": d.Task.attached} {
		if len(a.Comments) != 10 || a.Comments[0].Text != "c490" || a.Comments[9].Text != "c499" || a.CommentsTotal != 500 {
			t.Errorf("%s: %d of %d: %+v", name, len(a.Comments), a.CommentsTotal, a.Comments)
		}
	}
}

// GitHub not in use: no pulls at all, even with links left.
func TestPullsWithoutGitHub(t *testing.T) {
	f := sampleStore()
	f.pulls.GitHub.InUse = false
	for _, name := range []string{"page-task", "task"} {
		if got := serve(t, f.options(), frame(`{"v":1,"id":1,"lang":"ja",`+samples[name]+`}`)); strings.Contains(got[0], "pulls") {
			t.Errorf("%s: %s", name, got[0])
		}
	}
}

func TestPullOf(t *testing.T) {
	of := func(s readmodel.PullSummary) pull { return pullOf(readmodel.PullDetail{PullSummary: s}) }
	for _, tc := range []struct {
		in   readmodel.PullSummary
		want pull
	}{
		{readmodel.PullSummary{Repo: "o/r", Number: 1, State: "merged", CI: "failure"}, pull{Repo: "o/r", Number: 1, URL: "https://github.com/o/r/pull/1", Status: "merged"}},
		{readmodel.PullSummary{Repo: "o/r", Number: 1, State: "odd"}, pull{Repo: "o/r", Number: 1, URL: "https://github.com/o/r/pull/1"}},
		{readmodel.PullSummary{Repo: "o/r", Number: 1, State: "open", Missing: true}, pull{Repo: "o/r", Number: 1, URL: "https://github.com/o/r/pull/1", Status: "missing"}},
		{readmodel.PullSummary{Repo: "o/r/../../x", Number: 1, State: "draft", URL: "javascript:alert(1)"}, pull{Status: "draft"}},
	} {
		if got := of(tc.in); got != tc.want {
			t.Errorf("%+v: %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// The reads ask only for what they are to show: open local tasks, and the project's.
func TestProjectAsksFor(t *testing.T) {
	f := sampleStore()
	var p pageData
	data(t, f, "page", urlArgs("https://app.asana.com/0/"+sampleProject), &p)
	if len(f.asked) != 2 {
		t.Fatalf("%+v", f.asked)
	}
	placed, on := f.asked[0], f.asked[1]
	if placed.Where != app.WhereLocal || placed.Filter.ProjectGID != sampleProject || placed.Filter.Completed == nil || *placed.Filter.Completed {
		t.Errorf("placed: %+v", placed)
	}
	if on.Where != app.WhereAsana || on.Filter.ProjectGID != sampleProject || fmt.Sprint(on.Filter.GIDs) != fmt.Sprint([]string{sampleOther, sampleTask}) {
		t.Errorf("anchored: %+v", on)
	}
	// a project not in the cache still has what is placed in it
	f = sampleStore()
	f.project = nil
	data(t, f, "page", urlArgs("https://app.asana.com/0/"+sampleProject), &p)
	if p.Project.Kept || p.Project.Name != "" || p.Project.TasksTotal != 3 || len(p.Project.Sections) != 3 {
		t.Errorf("%+v", p.Project)
	}
}

// Many Asana tasks with something on them are asked for in parts, and stay in their order.
func TestAnchoredInParts(t *testing.T) {
	f := &fakeStore{}
	for i := range 2*askGIDs + 1 {
		g := fmt.Sprint(1000 + i)
		f.summaries = append(f.summaries, readmodel.DeskAnchorSummary{TaskGID: g, Name: g})
		if i%5 == 0 {
			f.asana = append([]readmodel.TaskSummary{{GID: g}}, f.asana...)
		}
	}
	var p pageData
	data(t, f, "page", urlArgs("https://app.asana.com/0/"+sampleProject), &p)
	if a := p.Project; a.AnchoredTotal != 201 || len(a.Anchored) != maxAnchored || a.Anchored[0].GID != "1000" || a.Anchored[99].GID != "1495" {
		t.Errorf("%d of %d", len(a.Anchored), a.AnchoredTotal)
	}
	for _, in := range f.asked {
		if len(in.Filter.GIDs) > askGIDs {
			t.Errorf("%d gids at once", len(in.Filter.GIDs))
		}
	}
}

func TestSections(t *testing.T) {
	in := func(name, sec string) readmodel.TaskSummary {
		return readmodel.TaskSummary{Name: name, Memberships: []readmodel.MembershipView{{SectionGID: sec, SectionName: "of " + sec}}}
	}
	order := []readmodel.SectionView{{GID: "s1"}, {GID: "s2"}}
	tasks := []readmodel.TaskSummary{in("a", "gone"), in("b", "s2"), in("c", "s1"), {Name: "d"}, in("e", "other"), in("f", "s2"), in("g", "gone")}
	show := func(ss []section) string {
		var out []string
		for _, s := range ss {
			for _, t := range s.Tasks {
				out = append(out, s.Name+":"+t.Name)
			}
		}
		return strings.Join(out, " ")
	}
	if got, want := show(sectionsOf(tasks, order, 9)), ":d of s1:c of s2:b of s2:f of gone:a of gone:g of other:e"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := show(sectionsOf(tasks, order, 3)), ":d of s1:c of s2:b"; got != want {
		t.Errorf("cut: %s", got)
	}
	if tasks[0].Name != "a" {
		t.Error("the tasks given were moved")
	}
	unnamed := []readmodel.TaskSummary{{Memberships: []readmodel.MembershipView{{SectionGID: "s1", SectionName: "Untitled section"}}}}
	if got := sectionsOf(unnamed, order, 3); len(got) != 1 || got[0].Name != "" {
		t.Errorf("a section without a name of its own: %+v", got)
	}
	if got := sectionsOf(nil, order, 3); got == nil || len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// The oldest come first, and past the most the newest are left out; turn has them all.
func TestQueueOrderAndTurn(t *testing.T) {
	f := &fakeStore{}
	for i := range maxQueue + 3 { // the newest first, as the store gives them
		at := ago(time.Duration(i) * time.Minute)
		f.awaiting = append(f.awaiting, readmodel.AwaitingReply{TaskGID: fmt.Sprint(i), At: at})
		it := apv(fmt.Sprint(i), approval.StateAwaiting, true)
		it.CreatedAt = at
		f.list = append(f.list, it)
	}
	h := &host{opt: f.options()}
	pollOnce(t, h) // (what was counted before is not used)
	f.awaiting = f.awaiting[1:]
	_, res := h.answer(t.Context(), []byte(msg("queue", "")))
	q, ok := res.Data.(*queueData)
	if !ok {
		t.Fatalf("%+v", res)
	}
	if q.Turn.Replies != maxQueue+2 || q.Turn.Approvals != maxQueue+3 || len(q.Replies) != maxQueue || len(q.Approvals) != maxQueue {
		t.Errorf("%+v, %d replies, %d approvals", q.Turn, len(q.Replies), len(q.Approvals))
	}
	if q.Replies[0].GID != "52" || q.Replies[maxQueue-1].GID != "3" || q.Approvals[0].At >= q.Approvals[1].At {
		t.Errorf("%+v", q.Replies)
	}
}

func TestChangesOf(t *testing.T) {
	change := func(on, op, name string, after any) readmodel.ApprovalChange {
		return readmodel.ApprovalChange{TargetGID: on, Op: op, Fields: []readmodel.ApprovalChangeField{{Name: name, After: after}}}
	}
	it := func(omitted int, cs ...readmodel.ApprovalChange) readmodel.ApprovalListItem {
		return readmodel.ApprovalListItem{ApprovalItem: readmodel.ApprovalItem{Summary: "kept"}, Changes: cs, ChangesOmitted: omitted}
	}
	for want, in := range map[string]readmodel.ApprovalListItem{
		"kept":              it(0, readmodel.ApprovalChange{Op: "update_task"}),
		"添付: report.txt, …": it(3, change("1", "upload_attachment", "name", "report.txt")),
		// of two tasks, only what changes of the first
		"期日 → b, コメント: hello":          it(0, change("1", "update_task", "due_on", "b"), change("2", "update_task", "name", "x"), change("1", "add_comment", "text", "hello")),
		strings.Repeat("あ", 299) + "…": it(0, change("1", "set_custom_field", strings.Repeat("あ", 400), "")),
	} {
		if got := changesOf(0, in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestCut(t *testing.T) {
	for _, tc := range []struct {
		s, cut, line string
		n            int
		over         bool
	}{
		{"", "", "", 3, false}, {"あいう", "あいう", "あいう", 3, false}, {"あいうえ", "あいう", "あい…", 3, true}, {"\xff\xff\xff\xff", "\xff\xff\xff", "\xff\xff…", 3, true},
	} {
		got, over := cut(tc.s, tc.n)
		if l := line(tc.s, tc.n); got != tc.cut || over != tc.over || l != tc.line {
			t.Errorf("%q: %q %v %q", tc.s, got, over, l)
		}
	}
	for in, want := range map[string]string{"2026-12-24T18:00:00.5+09:00": "2026-12-24T09:00:00Z", "": "", "/Users/someone": ""} {
		if got := when(in); got != want {
			t.Errorf("when(%q) = %q", in, got)
		}
	}
}

// long is n characters that each take six bytes in JSON, the most there are.
func long(n int) string { return strings.Repeat("\u2028", n) }

// worstStore has more than the most of everything, all of it in the longest texts.
func worstStore() *fakeStore {
	const much = 700
	text := long(100_000)
	by := long(200)
	at := ago(0)
	view := func(i int) readmodel.TaskSummary {
		return readmodel.TaskSummary{GID: fmt.Sprintf("desk:%016x", i), Name: text, LocalAssignee: "agent", NumSubtasks: 1 << 40, AwaitingReply: true,
			ParentGID: strings.Repeat("9", 64), ParentName: text, ProjectName: text,
			Memberships: []readmodel.MembershipView{{ProjectName: text, SectionGID: fmt.Sprint("s", i), SectionName: text}}}
	}
	f := &fakeStore{reads: map[string]app.TaskRead{}, anchored: map[string]readmodel.DeskAnchored{}, chats: map[string]readmodel.AgentChat{},
		project: &readmodel.ProjectOverview{Name: text}}
	on := readmodel.DeskAnchored{Name: text, CommentsTotal: much}
	d := &readmodel.TaskDetail{TaskSummary: view(1), Notes: text}
	f.pulls.GitHub.InUse = true
	before := any(text)
	for i := range much {
		f.local = append(f.local, view(i))
		g := fmt.Sprintf("%032d", i)
		f.asana = append(f.asana, readmodel.TaskSummary{GID: g, Name: text})
		f.summaries = append(f.summaries, readmodel.DeskAnchorSummary{TaskGID: g, Name: text, Completed: true, Subtasks: 1 << 40, Done: 1 << 40, Comments: 1 << 40, AwaitingReply: true})
		f.projects = append(f.projects, readmodel.ProjectView{GID: fmt.Sprintf("desk:%016x", i), Name: text, OpenTasks: 1 << 40})
		f.activity = append(f.activity, readmodel.DeskActivity{At: at, By: by, Action: text, Name: text})
		f.awaiting = append(f.awaiting, readmodel.AwaitingReply{TaskGID: g, At: at, By: by, Text: text})
		it := apv("apv_"+fmt.Sprintf("%020d", i), approval.StateAwaiting, true)
		it.ID = "apv_" + strings.Repeat("a", 18) + string(rune('a'+i/26%26)) + string(rune('a'+i%26))
		it.CreatedAt, it.CreatedBy, it.Target, it.Others = at, by, text, 1<<40
		it.Changes = []readmodel.ApprovalChange{{Op: "set_custom_field", Fields: []readmodel.ApprovalChangeField{{Name: text, Before: &before, After: text}}}}
		f.list = append(f.list, it)
		f.requests = append(f.requests, agentwatch.Request{ID: fmt.Sprintf("req:%016x", i), WatcherBy: "mcp:" + by, State: agentwatch.Answered,
			TargetName: text, Question: text, ChatID: "chat:00000000000000d1", TurnSeq: 1, ClosedAt: testNow})
		on.Subtasks = append(on.Subtasks, view(i))
		on.Comments = append(on.Comments, readmodel.DeskCommentRow{TextMD: text, CreatedBy: "mcp:" + by, CreatedAt: at})
		d.Subtasks = append(d.Subtasks, view(i))
		d.Stories = append(d.Stories, readmodel.StoryView{Type: "comment", Text: text, CreatedBy: &readmodel.UserRef{Name: by}, CreatedAt: at})
		f.pulls.Pulls = append(f.pulls.Pulls, readmodel.PullDetail{PullSummary: readmodel.PullSummary{Title: text, State: "open", CI: "failure",
			ReviewDecision: "changes_requested", Repo: strings.Repeat("a", 39) + "/" + strings.Repeat("b", 100), Number: 1 << 40}})
	}
	f.projects[0].GID = sampleDesk
	f.requests[0].ID, f.requests[1].ID = sampleAnswered, sampleReturned
	f.requests[1].State, f.requests[1].Reason = agentwatch.Returned, text
	f.anchored[sampleTask] = on
	f.reads[sampleTask] = app.TaskRead{Task: &readmodel.TaskDetail{TaskSummary: view(1)}}
	f.reads[sampleDeskTask] = app.TaskRead{Task: d}
	f.chats["chat:00000000000000d1"] = readmodel.AgentChat{TurnList: []readmodel.AgentChatTurn{{Seq: 1, Answer: text}}}
	return f
}

// Every answer fits in a message at its worst: the most of everything, in characters that
// take the most room.
func TestWorstAnswersFit(t *testing.T) {
	f := worstStore()
	ids := make([]string, maxAsked)
	for i := range ids {
		ids[i] = fmt.Sprintf(`"req:%016x"`, i+2)
	}
	for _, c := range []struct {
		cmd, args string
		least     int // it is really the worst: near what the limits come to
	}{
		{"poll", "", 37_000},
		{"page", urlArgs("https://app.asana.com/0/0/" + sampleTask + "/f"), 450_000},
		{"page", urlArgs("https://app.asana.com/0/" + sampleProject), 900_000},
		{"local", "", 180_000},
		{"project", `{"gid":"` + sampleDesk + `"}`, 360_000},
		{"task", `{"gid":"` + sampleDeskTask + `"}`, 480_000},
		{"queue", `{"answers":[` + strings.Join(ids, ",") + `]}`, 750_000},
		{"answer", `{"id":"` + sampleAnswered + `"}`, 370_000},
		{"answer", `{"id":"` + sampleReturned + `"}`, 15_000},
	} {
		got := serve(t, f.options(), frame(msg(c.cmd, c.args)))
		if len(got) != 1 || !strings.Contains(got[0][:40], `"ok":true`) || len(got[0]) < c.least {
			t.Errorf("%s: %d bytes: %.200s", c.cmd, len(got[0]), got[0])
		}
		t.Logf("%s: %d bytes", c.cmd, len(got[0]))
	}
	var q queueData
	data(t, f, "queue", "", &q)
	if !q.Turn.AnswersCut || q.Turn.Replies != 700 {
		t.Errorf("cut %v, %d replies", q.Turn.AnswersCut, q.Turn.Replies)
	}
	var a answerData
	data(t, f, "answer", `{"id":"`+sampleAnswered+`"}`, &a)
	if !a.AnswerCut || !a.QuestionCut || *a.Answer != long(maxAnswerText) || a.Proposals {
		t.Errorf("answer cut %v, question cut %v, %d", a.AnswerCut, a.QuestionCut, len(*a.Answer))
	}
	var d taskData
	data(t, f, "task", `{"gid":"`+sampleDeskTask+`"}`, &d)
	if x := d.Task; !x.NotesCut || !x.Comments[0].Cut || x.SubtasksTotal != 700 || len(x.Subtasks) != maxSubtasks || len(*x.Pulls) != maxPulls || x.PullsTotal != 700 {
		t.Error("what was cut is not told")
	}
}

// A watcher's id is in no answer, nor a word of an answer kept short by the store.
func TestNoWatcherID(t *testing.T) {
	f := sampleStore()
	for name, m := range samples {
		if name == "pull-task" { // (it answers nothing at all)
			continue
		}
		if got := serve(t, f.options(), frame(`{"v":1,"id":1,"lang":"en",`+m+`}`)); strings.Contains(got[0], "0123456789abcdef0123456789abcdef") {
			t.Errorf("%s: %s", name, got[0])
		}
	}
	// the answer the store cut, and the block of proposals
	c := f.chats["chat:00000000000000d1"]
	c.TurnList[1].Truncated, c.TurnList[1].Answer = true, "before\n```asagao-proposals\n{\"kind\":\"memo\",\"text\":\"x\"}\n```\nafter"
	var a answerData
	data(t, f, "answer", `{"id":"`+sampleAnswered+`"}`, &a)
	if !a.AnswerCut || !a.Proposals || a.Answer == nil || strings.Contains(*a.Answer, "memo") || !strings.Contains(*a.Answer, "before") {
		t.Errorf("%+v", a)
	}
}
