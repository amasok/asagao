package app_test

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// An agent sends a local-only task (assigned to the user, waiting on a prerequisite that is
// sent with it) while writes need approval: the approval's Show and LocalViews say the
// assignee and the prerequisite, end to end (Issue #296).
func TestApprovalLocalEndToEnd(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "上げ先", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	// a name with a control character, a bidirectional override, a newline and a long tail
	nasty := "前提\x1b[31m赤\u202eRLO\nの行" + strings.Repeat("長", 200)
	dep, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "前提", Assignee: desk.AssigneeAgent}, desk.ByMCPClient("x"), e.now)
	if err != nil {
		t.Fatal(err)
	}
	storefile.SetName(t, e.st.Path(), "desk_tasks", dep, nasty)
	keep, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "残す前提", Assignee: desk.AssigneeAgent}, desk.ByMCPClient("x"), e.now)
	if err != nil {
		t.Fatal(err)
	}
	mine, err := e.st.DeskCreateTask(ctx, desk.NewTask{Name: "自分の", Assignee: desk.AssigneeAgent}, desk.ByMCPClient("evil\n\u202ename"), e.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskUpdateTask(ctx, mine, desk.TaskChanges{AddDeps: []string{dep, keep}}, desk.ByMCPClient("evil\n‮name"), e.now, nil); err != nil {
		t.Fatal(err)
	}
	// "keep" is a prerequisite that is neither sent nor being sent: send only mine and dep
	e.queue(func(c context.Context) error {
		for _, g := range []string{dep, mine} {
			in := readmodel.DeskSend{TaskGID: g, Target: readmodel.DeskSendTarget{Project: "p1"}, IncludeSubtasks: true,
				TaskNotes: plainNotes, Comment: plainComment}
			if _, err := e.st.DeskSendTask(c, in, "mcp:x", e.now); err != nil {
				return err
			}
		}
		_, err := e.st.DeskQueueSentDeps(c, []string{dep, mine}, nil, "mcp:x", e.now)
		return err
	})
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	var with *readmodel.ApprovalLocalView
	for _, op := range d.Ops {
		if op.Local != nil && (op.Local.Assignee != "" || len(op.Local.DependenciesSent) > 0) {
			with = op.Local
		}
	}
	if with == nil {
		t.Fatalf("Show: no entry says the assignee: %+v", d.Ops)
	}
	if with.Assignee != desk.AssigneeAgent {
		t.Errorf("assignee %q", with.Assignee)
	}
	if strings.ContainsAny(with.AssigneeBy, "\n\u202e") {
		t.Errorf("assignee_by %q", with.AssigneeBy)
	}
	if with.DependenciesKept != 1 {
		t.Errorf("kept %d", with.DependenciesKept)
	}
	if len(with.DependenciesSent) != 1 {
		t.Fatalf("sent %+v", with.DependenciesSent)
	}
	got := with.DependenciesSent[0]
	if got.Seq == 0 || utf8.RuneCountInString(got.Name) > 81 || strings.ContainsAny(got.Name, "\x1b\n\u202e") {
		t.Errorf("dep name %q seq %d", got.Name, got.Seq)
	}
	// the same through the screen (the web's and the TUI's source)
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	views := e.apv.LocalViews(e.ctx, sc)
	if len(views) == 0 {
		t.Fatal("LocalViews: empty")
	}
	var lines []string
	for _, v := range views {
		for _, it := range app.ApprovalLocalItems(i18n.Ja, v) {
			lines = append(lines, it.Name+"\t"+it.Value)
		}
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"担当", "Asana には送りません", "前提 (上げずに残す)\t1", "→ ["} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	for _, l := range lines {
		if strings.ContainsAny(l[strings.Index(l, "\t")+1:], "\n\x1b\u202e") {
			t.Errorf("line not on one line: %q", l)
		}
	}
}

// Whatever a prerequisite is named, the entry's line is one line and 80 characters + "…".
func TestApprovalLocalOfNamesAreOneLine(t *testing.T) {
	names := []string{
		"a\rb\nc\td", "\u202eevil\u2066x\u2069", "\x00\x07\x1b[2J", "\u2028line\u2029sep", "\u0085nel",
		strings.Repeat("あ", 5000), strings.Repeat("\u200b", 300) + "x", "ａｂｃ\ufeff", "👨‍👩‍👧‍👦" + strings.Repeat("👨‍👩‍👧‍👦", 100),
	}
	for _, n := range names {
		ops := []outbox.Op{
			{Kind: outbox.KindCreateTask, TaskGID: "local:a", ApprovalSeq: 1, Payload: map[string]any{"name": "親"}},
			{Kind: outbox.KindAddDependency, TaskGID: "local:a", ApprovalSeq: 2, Payload: map[string]any{"dependency": "99", "dependency_name": n}},
			{Kind: outbox.KindCreateTask, TaskGID: "local:d", ApprovalSeq: 3, Payload: map[string]any{"name": n}},
			{Kind: outbox.KindAddDependency, TaskGID: "local:a", ApprovalSeq: 4, Payload: map[string]any{"dependency": "local:d"}},
		}
		src := map[string]readmodel.DeskSendSource{"local:a": {GID: "desk:a", Assignee: desk.AssigneeMe, AssigneeBy: n}}
		v := app.ApprovalLocalOf(ops, 0, src)
		if v == nil || len(v.DependenciesSent) != 2 {
			t.Fatalf("%q: %+v", n, v)
		}
		check := func(s string) {
			if strings.ContainsAny(s, "\n\r\t\x00\x07\x1b\u2028\u2029\u0085\u202e\u2066\u2069") {
				t.Errorf("%q: not one visible line: %q", n, s)
			}
			if utf8.RuneCountInString(s) > 81 {
				t.Errorf("a %d-character input: %d characters", utf8.RuneCountInString(n), utf8.RuneCountInString(s))
			}
		}
		for _, d := range v.DependenciesSent {
			check(d.Name)
		}
		if strings.ContainsAny(v.AssigneeBy, "\n\r\t\x00\x07\x1b  \u0085‮⁦⁩") {
			t.Errorf("%q: assignee_by %q", n, v.AssigneeBy)
		}
		for _, it := range app.ApprovalLocalItems(i18n.Ja, v) {
			if strings.ContainsAny(it.Name+it.Value, "\n\r\t\x00\x07\x1b  \u0085‮⁦⁩") {
				t.Errorf("item not one line: %q", it.Value)
			}
		}
	}
}

// The writer's name (an MCP client names itself, no length limit) is cut like the other
// names an approval's JSON carries.
func TestApprovalLocalAssigneeByIsCut(t *testing.T) {
	ops := []outbox.Op{{Kind: outbox.KindCreateTask, TaskGID: "local:a", ApprovalSeq: 1}}
	by := desk.ByMCPClient(strings.Repeat("x", 100000))
	v := app.ApprovalLocalOf(ops, 0, map[string]readmodel.DeskSendSource{"local:a": {GID: "d", Assignee: desk.AssigneeMe, AssigneeBy: by}})
	if v == nil || utf8.RuneCountInString(v.AssigneeBy) > 81 {
		t.Errorf("assignee_by has %d characters", utf8.RuneCountInString(v.AssigneeBy))
	}
}

// An entry whose create is not for a local task, a dependency op without a payload, a
// negative or huge index, and nil ops are all quiet.
func TestApprovalLocalOfOddInputs(t *testing.T) {
	src := map[string]readmodel.DeskSendSource{"local:a": {GID: "desk:a", Assignee: desk.AssigneeMe}, "": {GID: "x", Assignee: desk.AssigneeMe}}
	ops := []outbox.Op{
		{Kind: outbox.KindCreateTask, TaskGID: ""},
		{Kind: outbox.KindCreateTask, TaskGID: "local:a"},
		{Kind: outbox.KindAddDependency, TaskGID: "local:a"}, // no payload
		{Kind: outbox.KindAddDependency, TaskGID: "local:a", Payload: map[string]any{"dependency": 5}},
	}
	for _, i := range []int{-1, 0, 4, 1 << 30} {
		if v := app.ApprovalLocalOf(ops, i, src); v != nil {
			t.Errorf("index %d: %+v", i, v)
		}
	}
	if v := app.ApprovalLocalOf(nil, 0, src); v != nil {
		t.Errorf("nil ops: %+v", v)
	}
	if v := app.ApprovalLocalOf(ops, 1, src); v == nil || v.Assignee != desk.AssigneeMe {
		t.Fatalf("create: %+v", v)
	}
}
