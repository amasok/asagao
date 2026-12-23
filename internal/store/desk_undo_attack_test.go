package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #329, the breaking side.

// setBefore writes a tampered before into row id.
func (e *undoEnv) setBefore(id int64, v string) {
	e.t.Helper()
	_, err := e.s.db.Exec("UPDATE desk_activity SET before = ? WHERE id = ?", v, id)
	must(e.t, err)
}

func (e *undoEnv) rev() int64 {
	e.t.Helper()
	r, err := e.s.DeskRev(context.Background())
	must(e.t, err)
	return r
}

// A store from well before migration 50 opens, its rows stay and keep nothing.
func TestUndoAttackMigrateOld(t *testing.T) {
	ctx := context.Background()
	for _, from := range []int{45, 49} {
		path := filepath.Join(t.TempDir(), "store.db")
		s := openNew(t, path)
		e := &undoEnv{t: t, s: s}
		g := e.task(desk.NewTask{Name: "t"})
		old := e.change(g, desk.TaskChanges{Name: ptr("u")}, agentBy)
		rollbackTo(t, s.db, from)
		must(t, s.Close())
		s, err := Open(ctx, path)
		must(t, err)
		defer s.Close()
		e.s = s
		c, err := s.DeskActivityBefore(ctx, old)
		if err != nil || len(c.Fields) != 0 || c.Refused != nil {
			t.Errorf("from %d: %+v, %v", from, c, err)
		}
		if _, err := s.DeskUndoChange(ctx, old, allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
			t.Errorf("from %d: %v", from, err)
		}
		if r := e.row(g); r.Name != "u" {
			t.Errorf("from %d: name %q", from, r.Name)
		}
	}
}

// Another connection writes while the change is put back: its write is never lost.
func TestUndoAttackRace(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	other, err := Open(ctx, e.s.Path())
	must(t, err)
	defer other.Close()
	g := e.task(desk.NewTask{Name: "n0"})
	for i := range 40 {
		later := fmt.Sprintf("later-%d", i)
		id := e.change(g, desk.TaskChanges{Name: ptr(fmt.Sprintf("changed-%d", i))}, agentBy)
		at1, at2 := e.at(), e.at()
		var wg sync.WaitGroup
		var werr, uerr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, werr = other.DeskUpdateTask(ctx, g, desk.TaskChanges{Name: &later}, agentBy, at1, nil)
		}()
		go func() {
			defer wg.Done()
			_, uerr = e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, at2)
		}()
		wg.Wait()
		must(t, werr)
		must(t, uerr)
		if r := e.row(g); r.Name != later {
			t.Fatalf("round %d: %q, the later write is lost", i, r.Name)
		}
	}
}

// Put back twice at once: once writes, the other finds it changed.
func TestUndoAttackTwice(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	other, err := Open(ctx, e.s.Path())
	must(t, err)
	defer other.Close()
	g := e.task(desk.NewTask{Name: "a"})
	for i := range 20 {
		_, err := e.s.DeskUpdateTask(ctx, g, desk.TaskChanges{Name: ptr("a")}, agentBy, e.at(), nil)
		must(t, err)
		id := e.change(g, desk.TaskChanges{Name: ptr("b")}, agentBy)
		before := e.newest()
		res := make([]readmodel.DeskUndone, 2)
		errs := make([]error, 2)
		at := e.at()
		var wg sync.WaitGroup
		for j, s := range []*Store{e.s, other} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[j], errs[j] = s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, at)
			}()
		}
		wg.Wait()
		must(t, errs[0])
		must(t, errs[1])
		if len(res[0].Restored)+len(res[1].Restored) != 1 || len(res[0].Later)+len(res[1].Later) != 1 {
			t.Fatalf("round %d: %+v", i, res)
		}
		if e.row(g).Name != "a" || e.newest() != before+1 {
			t.Fatalf("round %d: %q, newest %d after %d", i, e.row(g).Name, e.newest(), before)
		}
	}
}

// Escaping grows a text past the row's limit: it is left out, the other fields stay.
func TestUndoAttackEscapedSize(t *testing.T) {
	for _, unit := range []string{`"`, `\`, "\n", "\t", `"あ`, "😀"} {
		e := newUndoEnv(t)
		notes := strings.Repeat(unit, desk.MaxTextLen/utf8.RuneCountInString(unit))
		name := strings.Repeat(`"`, desk.MaxNameLen)
		g := e.task(desk.NewTask{Name: name, NotesMD: notes, DueOn: "2026-12-01"})
		kept := e.row(g).NotesMD
		id := e.change(g, desk.TaskChanges{Name: ptr("n"), NotesMD: ptr("短"), DueOn: ptr("2026-12-02")}, agentBy)
		if n := len(e.before(id)); n > desk.MaxBefore || n == 0 {
			t.Errorf("%q: %d bytes", unit, n)
		}
		r := e.undo(id)
		if !slices.Contains(r.Restored, "name") || !slices.Contains(r.Restored, "due_on") {
			t.Errorf("%q: %+v", unit, r)
		}
		now := e.row(g)
		if now.Name != name || now.DueOn != "2026-12-01" {
			t.Errorf("%q: name or due not put back", unit)
		}
		if slices.Contains(r.Restored, "notes") != (now.NotesMD == kept) || !slices.Contains(r.Restored, "notes") && now.NotesMD != "短" {
			t.Errorf("%q: notes: %+v, %d bytes", unit, r, len(now.NotesMD))
		}
	}
}

// Under the limit as typed, over it as stored: left out.
func TestUndoAttackEscapedJustOver(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", NotesMD: strings.Repeat(`"`, 40000)})
	id := e.change(g, desk.TaskChanges{NotesMD: ptr("短")}, agentBy)
	if c := e.changed(id); len(c.Fields) != 1 || !c.Fields[0].TooBig || len(e.before(id)) > desk.MaxBefore {
		t.Errorf("%d bytes kept", len(e.before(id)))
	}
}

// A comment changed since (or not asked about) is left as it is, not emptied.
func TestUndoAttackCommentNothingToPutBack(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	_, c := taskComment(t, e.s, desk.ByTUI)
	must(t, e.s.DeskEditComment(ctx, c, "直した", desk.ByTUI, e.at()))
	id := e.newest()
	nothing := func(what, want string, fields []string) {
		t.Helper()
		rev := e.rev()
		r, err := e.s.DeskUndoChange(ctx, id, fields, desk.ByTUI, e.at())
		must(t, err)
		row, err := deskCommentRow(ctx, e.s.db, c)
		must(t, err)
		if len(r.Restored) != 0 || row.TextMD != want || e.rev() != rev {
			t.Errorf("%s: %+v, text %q", what, r, row.TextMD)
		}
	}
	nothing("not asked", "直した", []string{"name", "nonsense"})
	must(t, e.s.DeskEditComment(ctx, c, "さらに", desk.ByTUI, e.at()))
	nothing("changed since", "さらに", allFields)
}

// Text that is not valid UTF-8 is kept and compared as it is read back.
func TestUndoAttackInvalidUTF8(t *testing.T) {
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "a\xffb", NotesMD: "x\xc3\x28y\xed\xa0\x80z"})
	was := e.row(g)
	id := e.change(g, desk.TaskChanges{Name: ptr("後\xfe"), NotesMD: ptr("\xf0\x28")}, agentBy)
	e.wantUndone("invalid", e.undo(id), []string{"name", "notes"}, nil)
	if r := e.row(g); r.Name != was.Name || r.NotesMD != was.NotesMD {
		t.Errorf("%q %q, was %q %q", r.Name, r.NotesMD, was.Name, was.NotesMD)
	}
}

// A before that cannot be read, or that says what no change may write, writes nothing.
func TestUndoAttackTampered(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t", DueOn: "2026-12-05"})
	id := e.change(g, desk.TaskChanges{Name: ptr("u"), DueOn: ptr("2026-12-06"), StartOn: ptr("2026-12-02"), Assignee: ptr("agent")}, agentBy)
	now := e.row(g)
	field := func(f, before, after string) string {
		return fmt.Sprintf(`[{"field":%q,"before":%q,"after_hash":%q}]`, f, before, valueHash(after))
	}
	for what, raw := range map[string]string{
		"broken":         `[{"field":`,
		"not a list":     `{"field":"name"}`,
		"a number":       `[1]`,
		"wrong type":     `[{"field":"name","before":1}]`,
		"null":           `null`,
		"empty list":     `[]`,
		"null entry":     `[null]`,
		"unknown field":  field("priority", "x", ""),
		"comment field":  field("text", "x", "u"),
		"empty name":     field("name", "", "u"),
		"blank name":     field("name", "  \n", "u"),
		"long name":      field("name", strings.Repeat("あ", desk.MaxNameLen+1), "u"),
		"not a date":     field("due_on", "tomorrow", "2026-12-06"),
		"no such day":    field("due_on", "2026-02-30", "2026-12-06"),
		"start past due": field("start_on", "2027-01-01", "2026-12-02"),
		"who":            field("assignee", "bob", "agent"),
		"long notes":     field("notes", strings.Repeat("a", desk.MaxTextLen+1), ""),
		"wrong hash":     `[{"field":"name","before":"z","after_hash":"0"}]`,
		"too big":        `[{"field":"name","before":"z","too_big":true}]`,
	} {
		e.setBefore(id, raw)
		rev := e.rev()
		if _, err := e.s.DeskActivityBefore(ctx, id); err != nil {
			t.Errorf("%s: reading: %v", what, err)
		}
		r, err := e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, e.at())
		if len(r.Restored) != 0 || e.rev() != rev {
			t.Errorf("%s: written: %+v %v", what, r, err)
		}
		if got := e.row(g); !slices.Equal(taskFields(got), taskFields(now)) {
			t.Errorf("%s: the task changed: %+v", what, got)
		}
	}
}

// What is gone or in (or maybe in) Asana is not written, and nothing is logged.
func TestUndoAttackCommentRefused(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	must(t, e.s.UpsertTasks(ctx, []asana.Task{{GID: "100", Name: "A"}}))
	edited := func(task string) (string, int64) {
		c, err := e.s.DeskAddComment(ctx, task, "元", desk.ByTUI, e.at())
		must(t, err)
		must(t, e.s.DeskEditComment(ctx, c, "後", desk.ByTUI, e.at()))
		return c, e.newest()
	}
	refused := func(what, c string, id int64, want error) {
		t.Helper()
		rev := e.rev()
		_, err := e.s.DeskUndoChange(ctx, id, allFields, desk.ByTUI, e.at())
		if err == nil || want != nil && !errors.Is(err, want) || e.rev() != rev {
			t.Errorf("%s: %v", what, err)
		}
		if r, err := deskCommentRow(ctx, e.s.db, c); err == nil && r.TextMD != "後" {
			t.Errorf("%s: written %q", what, r.TextMD)
		}
	}
	// (the sends are item_links rows: put in as a send leaves them)
	for state, dst := range map[string]string{"maybe": "", "done": "999", "sending": "local:1"} {
		c, id := edited("100")
		_, err := e.s.db.Exec(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, created_at, updated_at)
			VALUES('sent', 'desk', ?, 'asana', ?, ?, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, c, dst, state)
		must(t, err)
		row, err := deskCommentRow(ctx, e.s.db, c)
		must(t, err)
		if row.SendState() == "" {
			t.Fatalf("%s: not sent: %+v", state, row)
		}
		refused("thread "+state, c, id, nil)
	}
	g := e.task(desk.NewTask{Name: "t"})
	c, id := edited(g)
	_, derr := e.s.DeskDeleteComment(ctx, c, desk.ByTUI, e.at(), func(readmodel.DeskRows) error { return nil })
	must(t, derr)
	refused("deleted comment", c, id, ErrNotFound)
	c, id = edited(g)
	_, err := e.s.DeskDeleteTask(ctx, g, desk.ByTUI, e.at(), func(readmodel.DeskRows) error { return nil })
	must(t, err)
	refused("comment of a deleted task", c, id, ErrNotFound)
}

// A local task under an Asana task is put back as any other.
func TestUndoAttackUnderAsanaTask(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	must(t, e.s.UpsertTasks(ctx, []asana.Task{{GID: "100", Name: "A"}}))
	g := e.task(desk.NewTask{Name: "子", ParentGID: "100"})
	id := e.change(g, desk.TaskChanges{Name: ptr("後"), Completed: ptr(true)}, agentBy)
	e.wantUndone("under Asana", e.undo(id), []string{"name", "completed"}, nil)
	if r := e.row(g); r.Name != "子" || r.Completed {
		t.Errorf("%+v", r)
	}
}

// Dependencies alone keep nothing; with a field, only the field is put back. What was
// overwritten is still the task as it was before the write.
func TestUndoAttackDepsAndOverwritten(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	a, b, c := e.task(desk.NewTask{Name: "a"}), e.task(desk.NewTask{Name: "b"}), e.task(desk.NewTask{Name: "c"})
	id := e.change(a, desk.TaskChanges{AddDeps: []string{b}}, agentBy)
	if ch := e.changed(id); len(ch.Fields) != 0 || e.before(id) != "" {
		t.Errorf("deps alone keep %+v", ch)
	}
	var kept []string
	keep := func(r readmodel.DeskTaskRow) error { kept = append(kept, r.Name+"/"+r.DueOn); return nil }
	stale := "2000-01-01T00:00:00Z"
	over, err := e.s.DeskUpdateTask(ctx, a, desk.TaskChanges{AddDeps: []string{c}, Name: ptr("a2"), DueOn: ptr("2026-12-30"),
		ReadChangedAt: stale}, agentBy, e.at(), keep)
	must(t, err)
	if over == nil || over.Name != "a" || over.DueOn != "" || !slices.Equal(kept, []string{"a/"}) {
		t.Errorf("overwritten %+v, kept %v", over, kept)
	}
	r := e.undo(e.newest())
	e.wantUndone("mixed", r, []string{"name", "due_on"}, nil)
	var links int
	must(t, e.s.db.QueryRow("SELECT count(*) FROM desk_task_deps").Scan(&links))
	if links != 2 {
		t.Errorf("%d links", links)
	}
	// nothing changes: neither kept nor told
	over, err = e.s.DeskUpdateTask(ctx, a, desk.TaskChanges{Completed: ptr(false), ReadChangedAt: stale}, agentBy, e.at(), keep)
	must(t, err)
	if over != nil || len(kept) != 1 {
		t.Errorf("nothing changed: %+v, %v", over, kept)
	}
	// keep fails: nothing is written
	before := e.newest()
	_, err = e.s.DeskUpdateTask(ctx, a, desk.TaskChanges{Name: ptr("x"), ReadChangedAt: stale}, agentBy, e.at(),
		func(readmodel.DeskTaskRow) error { return errors.New("no room") })
	if err == nil || e.row(a).Name != "a" || e.newest() != before {
		t.Errorf("keep failed: %v, %q", err, e.row(a).Name)
	}
}

// The row is gone past the newest 500: nothing to put back.
func TestUndoAttackPast500(t *testing.T) {
	ctx := context.Background()
	e := newUndoEnv(t)
	g := e.task(desk.NewTask{Name: "t"})
	old := e.change(g, desk.TaskChanges{Name: ptr("u")}, agentBy)
	for i := range desk.ActivityKept {
		e.change(g, desk.TaskChanges{NotesMD: ptr(fmt.Sprint(i))}, agentBy)
	}
	if c := e.changed(old); len(c.Fields) != 0 {
		t.Errorf("kept: %+v", c)
	}
	if _, err := e.s.DeskUndoChange(ctx, old, allFields, desk.ByTUI, e.at()); !errors.Is(err, readmodel.ErrNoBefore) {
		t.Errorf("%v", err)
	}
	if e.row(g).Name != "u" {
		t.Error("written")
	}
}
