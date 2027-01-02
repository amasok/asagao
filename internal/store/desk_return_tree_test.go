package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	asana "github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// What was made under a local-only task Asana refuses to make comes back to the desk with
// it (Issue #472, openspec/changes/archive/2027-01-02-keep-refused-subtasks design.md).

// refusedStore is fieldsStore with the moves store's t1c under t1a.
func refusedStore(t *testing.T) *Store {
	t.Helper()
	s := fieldsStore(t)
	s.SetDescribeChange(func(op Op) string { return fmt.Sprint(op.Payload) })
	must(t, s.UpsertTasks(context.Background(), []asana.Task{{GID: "t1c", Name: "巻き尺を探す", Parent: &asana.Ref{GID: "t1a"}}}))
	return s
}

// under makes a task in the cache under parent, as an entry point does by ctx.
func under(t *testing.T, s *Store, ctx context.Context, parent string, nt NewTask) string {
	t.Helper()
	nt.ParentGID, nt.WorkspaceGID = parent, "w1"
	g, err := s.CreateTaskLocal(ctx, nt, testNow)
	must(t, err)
	return g
}

// refuse is Asana's 400 to create.
func refuse(t *testing.T, s *Store, create Op) []Discard {
	t.Helper()
	ds, handled, err := s.DiscardRejectedSend(context.Background(), create.ID, "400", testNow.Add(time.Hour))
	must(t, err)
	if !handled {
		t.Fatal("not handled")
	}
	return ds
}

// deskNamed is the desk task of that name: there is one.
func deskNamed(t *testing.T, s *Store, name string) readmodel.DeskTaskRow {
	t.Helper()
	ctx := context.Background()
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_tasks WHERE name = ?", name); n != "1" {
		t.Fatalf("%s desk tasks named %q", n, name)
	}
	row, err := s.DeskTaskRecord(ctx, cacheStr(t, s, "SELECT gid FROM desk_tasks WHERE name = ?", name))
	must(t, err)
	if row.SentTo != "" {
		t.Errorf("%q is still sent to %q", name, row.SentTo)
	}
	return row
}

// wantNothingLocal checks that the cache and the outbox hold nothing of the tree.
func wantNothingLocal(t *testing.T, s *Store) {
	t.Helper()
	if n := cacheStr(t, s, "SELECT count(*) FROM tasks WHERE gid LIKE 'local:%'"); n != "0" {
		t.Errorf("%s local tasks left in the cache", n)
	}
	if ops := allOps(t, s); len(ops) != 0 {
		t.Errorf("queue = %+v", ops)
	}
}

func notKeptOf(ds []Discard) (out []string) {
	for _, d := range ds {
		if d.NotKept() {
			out = append(out, string(d.Kind)+" "+d.Summary)
		}
	}
	return out
}

func wantKept(t *testing.T, ds []Discard, want ...string) {
	t.Helper()
	got := notKeptOf(ds)
	if len(got) != len(want) {
		t.Errorf("not kept = %q, want %d of them: %q", got, len(want), want)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, w) }) {
			t.Errorf("not kept = %q, want one with %q", got, w)
		}
	}
}

func TestRefusedTreeComesBack(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "一緒に上げた子", ParentGID: parent}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(parent), desk.ByTUI, testNow)
	must(t, err)
	create := allOps(t, s)[0]
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: "下の子", Notes: "メモの文", DueOn: "2027-01-08", StartOn: "2027-01-05", AssigneeGID: "me"})
	under(t, s, ctx, child, NewTask{Name: "孫", AssigneeGID: "u1"})
	under(t, s, ctx, create.TaskGID, NewTask{Name: "節目", Subtype: "milestone", DueOn: "2027-01-09"})
	under(t, s, ctx, create.TaskGID, NewTask{Name: "承認の子", Subtype: "approval"})
	must(t, s.UpdateTaskLocal(ctx, child, map[string]any{"completed": true}, testNow))
	execT(t, s, "INSERT INTO task_custom_fields(task_gid, field_gid) VALUES(?, 'cf1')", child) // (a subtask has none)
	_, err = s.SetCustomFieldLocal(ctx, child, "cf1", "o1", testNow)
	must(t, err)
	_, err = s.AddCommentLocal(ctx, child, "子へのコメント", UserRef{GID: "me"}, testNow.Add(time.Minute))
	must(t, err)
	_, err = s.AddCommentLocal(ctx, create.TaskGID, "親へのコメント", UserRef{GID: "me"}, testNow.Add(time.Minute))
	must(t, err)

	ds := refuse(t, s, create)
	p, c, g, m := deskNamed(t, s, "親"), deskNamed(t, s, "下の子"), deskNamed(t, s, "孫"), deskNamed(t, s, "節目")
	if c.ParentGID != p.GID || g.ParentGID != c.GID || m.ParentGID != p.GID || c.ProjectGID != p.ProjectGID {
		t.Errorf("places: %+v, %+v, %+v", c, g, m)
	}
	if strings.TrimSpace(c.NotesMD) != "メモの文" || c.DueOn != "2027-01-08" || c.StartOn != "2027-01-05" || !c.Completed ||
		c.Assignee != desk.AssigneeMe || c.CreatedBy != desk.BySystem {
		t.Errorf("the child = %+v", c)
	}
	if g.Assignee != "" || m.ResourceSubtype != desk.SubtypeMilestone || deskNamed(t, s, "承認の子").ResourceSubtype == "approval" {
		t.Errorf("grandchild %+v, milestone %+v", g, m)
	}
	if v := cacheStr(t, s, "SELECT display FROM desk_field_values WHERE task_gid = ? AND field_gid = 'cf1'", c.GID); v != "高" {
		t.Errorf("field = %q", v)
	}
	for text, task := range map[string]string{"子へのコメント": c.GID, "親へのコメント": p.GID} {
		if got := cacheStr(t, s, "SELECT task_gid || ' ' || created_by || ' ' || created_at FROM desk_comments WHERE text_md = ?", text); got !=
			task+" "+desk.BySystem+" "+deskTime(testNow.Add(time.Minute)) {
			t.Errorf("comment %q = %q", text, got)
		}
	}
	// siblings in the order they were made, after the desk's own
	if got := cacheStr(t, s, `SELECT group_concat(name, ',') FROM (SELECT name FROM desk_tasks WHERE parent_gid = ? ORDER BY position, rowid)`, p.GID); got != "一緒に上げた子,下の子,節目,承認の子" {
		t.Errorf("order = %q", got)
	}
	wantKept(t, ds, "佐藤 花子", "update_task")
	// the creates first, in order, then what is not kept
	var names []string
	for _, d := range ds {
		if d.Kind == OpCreateTask && d.Reason == readmodel.DiscardReasonRejected {
			names = append(names, d.TaskName)
		}
	}
	if len(names) != 6 || names[0] != "親" || ds[len(ds)-1].Kind != OpUpdateTask || !ds[len(ds)-1].NotKept() {
		t.Errorf("creates told = %q, dropped %+v", names, ds)
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_activity WHERE action = ? AND by = ?", string(desk.ActionReturnRejected), desk.BySystem); n != "6" {
		t.Errorf("%s rows of the activity", n)
	}
	wantNothingLocal(t, s)
}

// What the desk cannot hold is recorded one by one, with names instead of gids.
func TestRefusedTreeRecordsWhatIsNotKept(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: "子"})
	for _, g := range []string{create.TaskGID, child} {
		_, err := s.AddTagLocal(ctx, g, "g1", "", testNow)
		must(t, err)
		must(t, s.SetFollowerLocal(ctx, g, "u3", true, testNow))
		_, err = s.AddTimeEntryLocal(ctx, g, 30, "2027-01-01", UserRef{GID: "me"}, testNow)
		must(t, err)
	}
	src := filepath.Join(t.TempDir(), "間取り図.pdf")
	must(t, os.WriteFile(src, []byte("x"), 0o600))
	_, err := s.UploadAttachmentLocal(ctx, child, src, t.TempDir(), testNow)
	must(t, err)
	must(t, s.UpdateTaskLocal(ctx, create.TaskGID, map[string]any{"assignee": "u1"}, testNow))
	must(t, s.UpdateTaskLocal(ctx, child, map[string]any{"liked": true}, testNow))
	execT(t, s, "UPDATE tasks SET resource_subtype = 'custom', custom_type_gid = 'ct1', custom_type_status_gid = 'cs1' WHERE gid = ?", child)
	execT(t, s, "INSERT INTO task_custom_fields(task_gid, field_gid) VALUES(?, 'cf1')", child)
	_, err = s.SetCustomFieldLocal(ctx, child, "cf1", "o1", testNow)
	must(t, err)
	execT(t, s, "DELETE FROM custom_fields WHERE gid = 'cf1'")

	ds := refuse(t, s, create)
	wantKept(t, ds, "急ぎ", "急ぎ", "follower", "follower", "time", "time", "間取り図.pdf", "佐藤 花子", "liked", "バグ、開いている", "display:高")
	for _, d := range ds {
		if path, _ := d.Payload["path"].(string); path != "" {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("the copy of the attachment: %v", err)
			}
		}
	}
	recorded, err := s.PendingDiscards(ctx)
	must(t, err)
	if len(notKeptOf(recorded)) != 11 {
		t.Errorf("recorded = %q", notKeptOf(recorded))
	}
	wantNothingLocal(t, s)
}

// The moves go back first: what was made in the tree returns where it was made, and what
// came from elsewhere goes back there. The copy of a task of Asana is still sent.
func TestRefusedTreeUndoesTheMoves(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	a := under(t, s, ctx, create.TaskGID, NewTask{Name: "中で動かす"})
	b := under(t, s, ctx, create.TaskGID, NewTask{Name: "外へ移す"})
	other := under(t, s, ctx, "t2", NewTask{Name: "よその子"})
	moveTo(t, s, a, b)
	moveTo(t, s, b, "t2")
	moveTo(t, s, "t1a", create.TaskGID)
	moveTo(t, s, other, a)
	dup, err := s.DuplicateTaskLocal(ctx, "t1a", "写し", testNow)
	must(t, err)

	ds := refuse(t, s, create)
	p := deskNamed(t, s, "親")
	for _, name := range []string{"中で動かす", "外へ移す"} {
		if row := deskNamed(t, s, name); row.ParentGID != p.GID {
			t.Errorf("%s is under %q", name, row.ParentGID)
		}
		if !slices.ContainsFunc(ds, func(d Discard) bool {
			return d.Kind == OpSetParent && d.WithdrawnWhole() && d.Reason == readmodel.DiscardReasonMovedNotMade(i18n.Default(), name)
		}) {
			t.Errorf("the move of %s is not told: %+v", name, ds)
		}
	}
	for g, want := range map[string]string{"t1a": "t1", dup: "t1", other: "t2"} {
		if got := cacheStr(t, s, "SELECT parent_gid FROM tasks WHERE gid = ?", g); got != want {
			t.Errorf("%s is under %q, want %s", g, got, want)
		}
	}
	got := opKindsOf(t, s)
	slices.Sort(got)
	want := []string{"create_task " + other, "duplicate_task " + dup}
	if !slices.Equal(got, want) {
		t.Errorf("queue = %v, want %v", got, want)
	}
	if n := cacheStr(t, s, "SELECT count(*) FROM desk_tasks WHERE name IN ('写し', 'よその子', 'サイズを測る')"); n != "0" {
		t.Errorf("%s desk tasks of what is not of the tree", n)
	}
}

// An agent's approval: what it made comes back as its own, unassigned (not the agent's),
// its comment asks nothing, and the emptied approval goes and is told.
func TestRefusedTreeWithAnApproval(t *testing.T) {
	ctx := context.Background()
	for _, approved := range []bool{false, true} {
		s := refusedStore(t)
		create := sendingTask(t, s, "親")
		agent := asQueue(apvA, "create_task")
		child := under(t, s, agent, create.TaskGID, NewTask{Name: "AI の子"})
		_, err := s.AddCommentLocal(agent, child, "AI のコメント", UserRef{GID: "me"}, testNow.Add(time.Minute))
		must(t, err)
		sealed(t, s, apvA)
		building := asQueue(apvB, "create_task") // not sealed yet
		under(t, s, building, create.TaskGID, NewTask{Name: "組み立て中の子"})
		if approved {
			approveAll(t, s, apvA)
		}

		refuse(t, s, create)
		c := deskNamed(t, s, "AI の子")
		if c.CreatedBy != "mcp:x" || c.Assignee != "" || cacheStr(t, s, "SELECT assignee_by FROM desk_tasks WHERE gid = ?", c.GID) != "" {
			t.Errorf("approved %v: the child = %+v", approved, c)
		}
		if got := cacheStr(t, s, "SELECT created_by || (reply_waived_at <> '') FROM desk_comments WHERE text_md = 'AI のコメント'"); got != "mcp:x1" {
			t.Errorf("approved %v: the comment = %q", approved, got)
		}
		if n := cacheStr(t, s, "SELECT count(*) FROM approvals WHERE id = ?", apvB); n != "1" {
			t.Errorf("approved %v: the approval being built is gone", approved)
		}
		left := cacheStr(t, s, "SELECT count(*) FROM approvals WHERE id = ?", apvA)
		told := cacheStr(t, s, "SELECT count(*) FROM desk_activity WHERE action = ? AND by = ?", string(desk.ActionApprovalRejected), desk.BySystem)
		if !approved && (left != "0" || told != "1") || approved && told != "0" {
			t.Errorf("approved %v: %s approvals left, told %s times", approved, left, told)
		}
		if ops := allOps(t, s); len(ops) != 0 {
			t.Errorf("approved %v: queue = %+v", approved, ops)
		}
		_ = ctx
	}
}

// An agent's question that waits for the user stays awaited: its later comment for Asana
// is not marked, which would hide the question.
func TestRefusedTreeKeepsTheAwaitedReply(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	parent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "親"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, parent, "どうしますか", "mcp:x", testNow.Add(time.Minute))
	must(t, err)
	_, err = s.DeskSendTask(ctx, sendInput(parent), desk.ByTUI, testNow.Add(2*time.Minute))
	must(t, err)
	create := allOps(t, s)[0]
	_, err = s.AddCommentLocal(asQueue(apvA, "add_comment"), create.TaskGID, "Asana へ", UserRef{GID: "me"}, testNow.Add(3*time.Minute))
	must(t, err)
	sealed(t, s, apvA)
	refuse(t, s, create)
	wantAwaiting(t, s, parent, true, "the question is still open")
}

// A failure on the way changes nothing, and the same answer told twice does nothing more.
func TestRefusedTreeIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	child := under(t, s, ctx, create.TaskGID, NewTask{Name: "子"})
	_, err := s.AddCommentLocal(ctx, child, "本文", UserRef{GID: "me"}, testNow)
	must(t, err)
	before := len(allOps(t, s))
	execT(t, s, "CREATE TRIGGER broken BEFORE INSERT ON desk_comments BEGIN SELECT RAISE(ABORT, 'broken'); END")
	if _, _, err := s.DiscardRejectedSend(ctx, create.ID, "400", testNow); err == nil {
		t.Fatal("no error")
	}
	if n := cacheStr(t, s, "SELECT (SELECT count(*) FROM desk_tasks WHERE name = '子') + (SELECT count(*) FROM discarded_changes)"); n != "0" || len(allOps(t, s)) != before {
		t.Fatalf("half written: %s rows, %d entries of %d", n, len(allOps(t, s)), before)
	}
	execT(t, s, "DROP TRIGGER broken")
	refuse(t, s, create)
	if _, _, err := s.DiscardRejectedSend(ctx, create.ID, "400", testNow); !errors.Is(err, ErrNotFound) {
		t.Errorf("the second time: %v", err)
	}
	deskNamed(t, s, "子")
	// a write after it finds no task
	if _, err := s.CreateTaskLocal(ctx, NewTask{Name: "遅い子", ParentGID: create.TaskGID, WorkspaceGID: "w1"}, testNow); err == nil {
		t.Error("a subtask was made under a task that is gone")
	}
}

// Only the parent may be in Asana (an earlier request): its subtasks were never sent.
func TestRefusedTreeMarksOnlyTheParent(t *testing.T) {
	s := refusedStore(t)
	create := sendingTask(t, s, "親")
	under(t, s, context.Background(), create.TaskGID, NewTask{Name: "子"})
	execT(t, s, "UPDATE outbox SET attempts = 2, sent_at = ? WHERE id = ?", formatTime(testNow), create.ID)
	refuse(t, s, create)
	if p, c := deskNamed(t, s, "親"), deskNamed(t, s, "子"); p.MaybeInAsanaSince == "" || c.MaybeInAsanaSince != "" {
		t.Errorf("maybe in Asana: parent %q, child %q", p.MaybeInAsanaSince, c.MaybeInAsanaSince)
	}
}

// A create that is not of the desk stays failed, with what is under it.
func TestRefusedCreateNotOfTheDeskKeepsItsTree(t *testing.T) {
	ctx := context.Background()
	s := refusedStore(t)
	p := under(t, s, ctx, "t2", NewTask{Name: "ふつうの親"})
	under(t, s, ctx, p, NewTask{Name: "その子"})
	_, handled, err := s.DiscardRejectedSend(ctx, allOps(t, s)[0].ID, "400", testNow)
	must(t, err)
	if handled || len(allOps(t, s)) != 2 || cacheStr(t, s, "SELECT count(*) FROM tasks WHERE gid LIKE 'local:%'") != "2" {
		t.Errorf("handled %v, queue %v", handled, opKindsOf(t, s))
	}
	if !gid.IsLocal(p) {
		t.Error("not local")
	}
}
