package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #329: a change of the desk keeps what it replaced, and is put back only where
// nobody changed it since.

// allFields are the fields a change can be put back of.
var allFields = []string{readmodel.DeskFieldName, readmodel.DeskFieldCompleted, readmodel.DeskFieldDueOn,
	readmodel.DeskFieldStartOn, readmodel.DeskFieldAssignee, readmodel.DeskFieldNotes, readmodel.DeskFieldText}

type undoEnv struct {
	t *testing.T
	s *Store
	n int
}

func (e *undoEnv) at() time.Time {
	e.n++
	return testNow.Add(time.Duration(e.n) * time.Second)
}

func (e *undoEnv) task(nt desk.NewTask) string {
	e.t.Helper()
	g, err := e.s.DeskCreateTask(context.Background(), nt, desk.ByTUI, e.at())
	must(e.t, err)
	return g
}

// change is by's change c of task g, and its activity row's id.
func (e *undoEnv) change(g string, c desk.TaskChanges, by string) int64 {
	e.t.Helper()
	_, err := e.s.DeskUpdateTask(context.Background(), g, c, by, e.at(), nil)
	must(e.t, err)
	return e.newest()
}

func (e *undoEnv) newest() int64 {
	e.t.Helper()
	acts, err := e.s.DeskActivity(context.Background(), 0, 1)
	must(e.t, err)
	return acts[0].ID
}

func (e *undoEnv) undo(id int64, fields ...string) readmodel.DeskUndone {
	e.t.Helper()
	if fields == nil {
		fields = allFields
	}
	r, err := e.s.DeskUndoChange(context.Background(), id, fields, desk.ByTUI, e.at())
	must(e.t, err)
	return r
}

func (e *undoEnv) row(g string) readmodel.DeskTaskRow {
	e.t.Helper()
	r, err := e.s.DeskTaskRecord(context.Background(), g)
	must(e.t, err)
	return r
}

func (e *undoEnv) changed(id int64) readmodel.DeskChanged {
	e.t.Helper()
	c, err := e.s.DeskActivityBefore(context.Background(), id)
	must(e.t, err)
	return c
}

func (e *undoEnv) wantUndone(what string, got readmodel.DeskUndone, restored, later []string) {
	e.t.Helper()
	if !slices.Equal(got.Restored, restored) || !slices.Equal(got.Later, later) {
		e.t.Errorf("%s: %+v, want restored %v, later %v", what, got, restored, later)
	}
}

func newUndoEnv(t *testing.T) *undoEnv { return &undoEnv{t: t, s: openDeskStore(t)} }

func TestDeskUndoEveryField(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "前", NotesMD: "a < b & c", DueOn: "2026-12-20", StartOn: "2026-12-10"})
	was := e.row(g)
	id := e.change(g, desk.TaskChanges{Name: ptr("後"), NotesMD: ptr("別"), DueOn: ptr("2026-12-25"), StartOn: ptr(""),
		Completed: ptr(true), Assignee: ptr("agent")}, agentBy)
	fields := []string{"name", "completed", "due_on", "start_on", "assignee", "notes"}
	e.wantUndone("all", e.undo(id), fields, nil)
	is := e.row(g)
	if !slices.Equal(taskFields(is), taskFields(was)) || is.CompletedAt != "" {
		t.Errorf("put back %+v, was %+v", is, was)
	}
	if is.ChangedBy != desk.ByTUI || is.AssigneeBy != desk.ByTUI {
		t.Errorf("written by %q, assignee by %q", is.ChangedBy, is.AssigneeBy)
	}
	// a change as any other: put back too
	e.wantUndone("the undo", e.undo(e.newest()), fields, nil)
	if r := e.row(g); r.Name != "後" || !r.Completed || r.Assignee != "agent" || r.StartOn != "" || r.NotesMD != "別" {
		t.Errorf("the undo put back: %+v", r)
	}
}

// Changed twice: the older one is refused until the newer is put back.
func TestDeskUndoInOrder(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", DueOn: "2026-12-01"})
	first := e.change(g, desk.TaskChanges{DueOn: ptr("2026-12-02")}, agentBy)
	second := e.change(g, desk.TaskChanges{DueOn: ptr("2026-12-03")}, agentBy)
	rev, err := e.s.DeskRev(context.Background())
	must(t, err)
	e.wantUndone("the older", e.undo(first), nil, []string{"due_on"})
	if r := e.row(g); r.DueOn != "2026-12-03" {
		t.Errorf("due %s", r.DueOn)
	}
	if now, _ := e.s.DeskRev(context.Background()); now != rev || e.newest() != second {
		t.Errorf("nothing put back, but something was written (rev %d, was %d)", now, rev)
	}
	e.wantUndone("the newer", e.undo(second), []string{"due_on"}, nil)
	e.wantUndone("the older after it", e.undo(first), []string{"due_on"}, nil)
	if r := e.row(g); r.DueOn != "2026-12-01" {
		t.Errorf("due %s", r.DueOn)
	}
}

// Another process changes one of the fields while the question is open: only the other is
// put back. A field not asked about is not, though it could be.
func TestDeskUndoChangedMeanwhile(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "前", DueOn: "2026-12-01"})
	id := e.change(g, desk.TaskChanges{Name: ptr("後"), DueOn: ptr("2026-12-02"), NotesMD: ptr("x")}, agentBy)
	if c := e.changed(id); len(c.Fields) != 3 || slices.ContainsFunc(c.Fields, func(f readmodel.DeskChangedField) bool { return !f.CanUndo() }) {
		t.Fatalf("changed = %+v", c)
	}
	other, err := Open(context.Background(), e.s.Path())
	must(t, err)
	defer other.Close()
	_, err = other.DeskUpdateTask(context.Background(), g, desk.TaskChanges{Name: ptr("さらに")}, agentBy, e.at(), nil)
	must(t, err)
	e.wantUndone("partly", e.undo(id, "name", "due_on"), []string{"due_on"}, []string{"name"})
	if r := e.row(g); r.Name != "さらに" || r.DueOn != "2026-12-01" || r.NotesMD != "x" {
		t.Errorf("%+v", r)
	}
}

func TestDeskUndoOnlyTUI(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t"})
	id := e.change(g, desk.TaskChanges{Name: ptr("u")}, agentBy)
	for _, by := range []string{agentBy, desk.ByCLI, desk.ByCLIAgent, desk.BySystem, "mcp:tui"} {
		if _, err := e.s.DeskUndoChange(context.Background(), id, allFields, by, e.at()); !errors.Is(err, desk.ErrUndoOnlyTUI) {
			t.Errorf("by %q: %v", by, err)
		}
	}
	if r := e.row(g); r.Name != "u" {
		t.Errorf("written: %s", r.Name)
	}
}

// What is gone, sent or being sent is not put back; nor is a row that keeps nothing.
func TestDeskUndoRefused(t *testing.T) {
	ctx := context.Background()
	e := &undoEnv{t: t, s: newTestStore(t)}
	gone := e.task(desk.NewTask{Name: "t"})
	id := e.change(gone, desk.TaskChanges{Name: ptr("u")}, agentBy)
	_, err := e.s.DeskDeleteTask(ctx, gone, desk.ByTUI, e.at(), func(readmodel.DeskRows) error { return nil })
	must(t, err)
	if _, err := e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, e.at()); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted task: %v", err)
	}

	sending := e.task(desk.NewTask{Name: "t"})
	id = e.change(sending, desk.TaskChanges{Name: ptr("u")}, agentBy)
	_, err = e.s.DeskSendTask(ctx, sendInput(sending), desk.ByTUI, e.at())
	must(t, err)
	if c := e.changed(id); !errors.Is(c.Refused, ErrDeskSent) {
		t.Errorf("being sent: %+v", c)
	}
	if _, err := e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, e.at()); !errors.Is(err, ErrDeskSent) {
		t.Errorf("being sent: %v", err)
	}

	made := e.task(desk.NewTask{Name: "t"})
	for what, id := range map[string]int64{"a new task's row": e.newest(), "no such row": 9999} {
		if _, err := e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
			t.Errorf("%s: %v", what, err)
		}
	}
	// its kind only: nothing is kept
	if c := e.changed(e.change(made, desk.TaskChanges{Subtype: ptr("milestone")}, agentBy)); len(c.Fields) != 0 {
		t.Errorf("a kind is kept: %+v", c)
	}
}

// The checks of a change hold: a milestone gets no start date back, and nothing else of the
// change is put back either.
func TestDeskUndoChecked(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", StartOn: "2026-12-01", DueOn: "2026-12-05"})
	id := e.change(g, desk.TaskChanges{StartOn: ptr(""), DueOn: ptr("2026-12-09"), Subtype: ptr("milestone")}, agentBy)
	if _, err := e.s.DeskUndoChange(context.Background(), id, allFields, desk.ByTUI, e.at()); err == nil {
		t.Error("a milestone got its start date back")
	}
	if r := e.row(g); r.DueOn != "2026-12-09" || r.StartOn != "" || r.ResourceSubtype != "milestone" {
		t.Errorf("%+v", r)
	}
	if e.newest() != id {
		t.Error("a row was logged")
	}
	e.wantUndone("the due date alone", e.undo(id, "due_on"), []string{"due_on"}, nil)
}

func TestDeskUndoComment(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	for _, on := range []string{"task", "thread"} {
		_, c := taskComment(t, e.s, desk.ByTUI)
		if on == "thread" {
			must(t, e.s.UpsertTasks(ctx, []asana.Task{{GID: "100", Name: "A"}}))
			var err error
			c, err = e.s.DeskAddComment(ctx, "100", "元の文", desk.ByTUI, e.at())
			must(t, err)
		}
		must(t, e.s.DeskEditComment(ctx, c, "直した", desk.ByTUI, e.at()))
		id := e.newest()
		e.wantUndone(on, e.undo(id), []string{"text"}, nil)
		if r, err := deskCommentRow(ctx, e.s.db, c); err != nil || r.TextMD != "元の文" {
			t.Errorf("%s: %+v %v", on, r, err)
		}
		must(t, e.s.DeskEditComment(ctx, c, "さらに", desk.ByTUI, e.at()))
		e.wantUndone(on+" changed since", e.undo(id), nil, []string{"text"})
	}
	// an agent's: nothing is kept
	_, c := taskComment(t, e.s, writerA)
	must(t, e.s.DeskEditComment(ctx, c, "直した", writerA, e.at()))
	if ch := e.changed(e.newest()); len(ch.Fields) != 0 {
		t.Errorf("an agent's comment is kept: %+v", ch)
	}
	if _, err := e.s.DeskUndoChange(ctx, e.newest(), allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
		t.Errorf("an agent's comment: %v", err)
	}
}

// A text with control characters is compared and kept as it is read back.
func TestDeskUndoControlCharacters(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", NotesMD: "一\x1b[31m行目\n\t二行目\u202e"})
	was := e.row(g).NotesMD
	id := e.change(g, desk.TaskChanges{NotesMD: ptr("後\x1b]52;c;aGk=\x07\n")}, agentBy)
	if c := e.changed(id); len(c.Fields) != 1 || c.Fields[0].Later || strings.ContainsAny(c.Fields[0].Before+c.Fields[0].Now, "\x1b\x07") {
		t.Fatalf("changed = %+v", c)
	}
	e.wantUndone("notes", e.undo(id), []string{"notes"}, nil)
	if got := e.row(g).NotesMD; got != was {
		t.Errorf("%q, was %q", got, was)
	}
}

// before is the raw before of row id.
func (e *undoEnv) before(id int64) string {
	e.t.Helper()
	var s string
	must(e.t, e.s.db.QueryRow("SELECT before FROM desk_activity WHERE id = ?", id).Scan(&s))
	return s
}

func TestDeskBeforeRowLimit(t *testing.T) {
	// the row's JSON around the notes, with a name kept too
	around := func(notes string) int {
		s, err := encodeBefore([]beforeField{{Field: "name", Before: "前", AfterHash: valueHash("後")}, {Field: "notes", Before: notes, AfterHash: valueHash("短い")}})
		must(t, err)
		return len(s)
	}
	fits := desk.MaxBefore - around("x") + 1
	for _, tc := range []struct {
		n   int
		big bool
	}{{fits, false}, {fits + 1, true}} {
		e := newUndoEnv(t)
		// (three bytes a character: a write is limited in characters)
		g := e.task(desk.NewTask{Name: "前", NotesMD: strings.Repeat("あ", tc.n/3) + strings.Repeat("x", tc.n%3)})
		id := e.change(g, desk.TaskChanges{Name: ptr("後"), NotesMD: ptr("短い")}, agentBy)
		if n := len(e.before(id)); n > desk.MaxBefore || !tc.big && n != desk.MaxBefore {
			t.Errorf("%d characters: %d bytes kept", tc.n, n)
		}
		c := e.changed(id)
		if len(c.Fields) != 2 || c.Fields[1].TooBig != tc.big || c.Fields[1].CanUndo() == tc.big || c.Fields[0].Before != "前" {
			t.Fatalf("%d characters: %d fields, too big %v", tc.n, len(c.Fields), c.Fields[len(c.Fields)-1].TooBig)
		}
		want := []string{"name", "notes"}
		if tc.big {
			want = want[:1]
		}
		e.wantUndone(fmt.Sprint(tc.n), e.undo(id), want, nil)
		if got := e.row(g).NotesMD; tc.big != (got == "短い") {
			t.Errorf("%d characters: the notes are %d long", tc.n, len(got))
		}
	}
}

func TestDeskBeforeTotalLimit(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", NotesMD: strings.Repeat("a", 60000)})
	var ids []int64
	for i := range 90 {
		ids = append(ids, e.change(g, desk.TaskChanges{NotesMD: ptr(strings.Repeat(string(rune('b'+i%2)), 60000))}, agentBy))
	}
	total, first := 0, -1
	for i, id := range ids {
		n := len(e.before(id))
		total += n
		if n > 0 && first < 0 {
			first = i
		}
		if n == 0 && first >= 0 {
			t.Fatalf("row %d is emptied after row %d is kept", i, first)
		}
	}
	one := len(e.before(ids[len(ids)-1]))
	if total > desk.MaxBeforeTotal || total+one <= desk.MaxBeforeTotal || first <= 0 {
		t.Errorf("%d bytes kept in all, from row %d", total, first)
	}
	acts, err := e.s.DeskActivity(context.Background(), 0, 0)
	must(t, err)
	for _, id := range ids {
		if !slices.ContainsFunc(acts, func(a readmodel.DeskActivity) bool { return a.ID == id }) {
			t.Fatalf("row %d is gone", id)
		}
	}
	if _, err := e.s.DeskUndoChange(context.Background(), ids[0], allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
		t.Errorf("an emptied row: %v", err)
	}
}

// A store from before: its rows stay, keep nothing, and the changes after it are kept.
func TestMigrateDeskBefore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	e := &undoEnv{t: t, s: s}
	g := e.task(desk.NewTask{Name: "t"})
	old := e.change(g, desk.TaskChanges{Name: ptr("u")}, agentBy)
	acts, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	rollbackTo(t, s.db, 49)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	e.s = s
	now, err := s.DeskActivity(ctx, 0, 0)
	must(t, err)
	if len(now) != len(acts) || now[0].ID != old || now[0].Name != "u" {
		t.Fatalf("rows after the migration: %+v", now)
	}
	if _, err := s.DeskUndoChange(ctx, old, allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
		t.Errorf("a row from before: %v", err)
	}
	e.wantUndone("a new row", e.undo(e.change(g, desk.TaskChanges{Name: ptr("v")}, agentBy)), []string{"name"}, nil)
}
