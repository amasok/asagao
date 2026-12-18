package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the project narrowing (Issue #292 stage 2, design 6 章, 10 章).

func (e *actEnv) projQuery() app.Query { return app.Query{QueryStore: e.st, Desk: e.st} }

// A local project sent to Asana (its item_links 'sent' row, sending or done) is taken by
// its desk: gid, though DeskProjects no longer lists it.
func TestAttackResolveSentLocalProject(t *testing.T) {
	e := newActEnv(t)
	q := e.projQuery()
	for _, state := range []string{"done", "sending"} {
		g, err := e.st.DeskCreateProject(e.ctx, desk.NewProject{Name: "sent " + state}, desk.ByTUI, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		dst := "1209000000000001"
		if state == "sending" {
			dst = "local:abc"
		}
		if _, err := e.db.Exec(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, checks, created_at, updated_at)
			VALUES('sent', 'desk', ?, 'asana', ?, ?, '', 0, '', '')`, g, dst, state); err != nil {
			t.Fatal(err)
		}
		got, err := q.ResolveActivityProjects(e.ctx, []string{g})
		if err != nil || !slices.Equal(got, []string{g}) {
			t.Errorf("sent (%s) project %s: %v %v, want it accepted", state, g, got, err)
		}
	}
}

// A name both Asana and the local-only data have is Asana's; the desk: gid gives the other.
func TestAttackResolveSameNameAsanaWins(t *testing.T) {
	e := newActEnv(t)
	if err := e.st.UpsertProjects(e.ctx, "w1", []asana.Project{{GID: "2001", Name: "共通", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	g, err := e.st.DeskCreateProject(e.ctx, desk.NewProject{Name: "共通"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	q := e.projQuery()
	if got, err := q.ResolveActivityProjects(e.ctx, []string{"共通"}); err != nil || !slices.Equal(got, []string{"2001"}) {
		t.Errorf("same name: %v %v, want [2001]", got, err)
	}
	if got, err := q.ResolveActivityProjects(e.ctx, []string{"共通", g, "2001", "共通"}); err != nil || !slices.Equal(got, []string{"2001", g}) {
		t.Errorf("both, deduped: %v %v, want [2001 %s]", got, err, g)
	}
}

// Hostile strings are an error (or one project), never a wildcard for every project, a panic
// nor a gid taken from the text.
func TestAttackResolveHostileStrings(t *testing.T) {
	e := newActEnv(t)
	if err := e.st.UpsertProjects(e.ctx, "w1", []asana.Project{
		{GID: "2001", Name: "alpha", Members: []asana.Ref{{GID: "me"}}},
		{GID: "2002", Name: "beta", Members: []asana.Ref{{GID: "me"}}},
	}, "me"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DeskCreateProject(e.ctx, desk.NewProject{Name: "gamma"}, desk.ByTUI, time.Now()); err != nil {
		t.Fatal(err)
	}
	q := e.projQuery()
	for _, bad := range []string{
		"'; DROP TABLE projects; --", "\" OR 1=1 --", "alpha' OR '1'='1", "%", "_", "%%", "a%", "alp_a", "*", ".*",
		"desk:' OR 1=1 --", "desk:%", "desk:", "desk:​", "gh:", "gh:PVT_x", "GH:PVT_x", "gh:%",
		"2001 ", " ", " ", "\t", "alpha\u0000", "alpha\n", "‮alpha",
	} {
		got, err := q.ResolveActivityProjects(e.ctx, []string{bad})
		switch bad {
		case "2001 ": // (a trimmed gid is fine)
			continue
		}
		if err == nil {
			t.Errorf("%q resolved to %v, want an error", bad, got)
		}
	}
	// the projects are still there
	if got, err := q.ResolveActivityProjects(e.ctx, []string{"alpha", "beta", "gamma"}); err != nil || len(got) != 3 {
		t.Errorf("after the hostile ones: %v %v", got, err)
	}
	// not found is ErrNotFound (an entry point may tell it from a failure)
	if _, err := q.ResolveActivityProjects(e.ctx, []string{"zzz"}); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("zzz: %v, want ErrNotFound", err)
	}
	if _, err := q.ResolveActivityProjects(e.ctx, []string{"desk:0123456789abcdef"}); !errors.Is(err, readmodel.ErrNotFound) {
		t.Errorf("unknown desk: gid: %v, want ErrNotFound", err)
	}
}

// 10 and 256 bytes are the edge (multibyte counts bytes); a 11th, or 257 bytes, is refused
// before the store is looked at (a nil Query works).
func TestAttackProjectLimitsEdge(t *testing.T) {
	cjk := strings.Repeat("あ", 85) // 255 bytes
	if err := app.CheckActivityProjects([]string{cjk}); err != nil {
		t.Errorf("255 bytes: %v", err)
	}
	if err := app.CheckActivityProjects([]string{cjk + "ab"}); err == nil { // 257
		t.Error("257 bytes: no error")
	}
	if err := app.CheckActivityProjects([]string{strings.Repeat("あ", 86)}); err == nil { // 258
		t.Error("258 bytes (86 chars): no error")
	}
	for _, c := range []string{"\x00", "\x1b", "\x7f", "\u0085", "\r", "\n", "\t", "\x9b"} {
		if err := app.CheckActivityProjects([]string{"a" + c + "b"}); err == nil {
			t.Errorf("control %q: no error", c)
		}
	}
	for _, s := range []string{"\xff", "a\xc0\xafb", "\xed\xa0\x80"} { // not UTF-8, an overlong, a surrogate
		if err := app.CheckActivityProjects([]string{s}); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
	var nilQ app.Query
	eleven := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}
	if _, err := nilQ.ResolveActivityProjects(t.Context(), eleven); err == nil {
		t.Error("11 projects: no error")
	}
	if err := app.CheckActivityProjects(eleven[:10]); err != nil {
		t.Errorf("10 projects: %v", err)
	}
}

// Rows of every shape of project_gids are narrowed without a panic: a null, malformed JSON,
// a number, an empty string gid; a row of no project is never shown when narrowed.
func TestAttackNarrowOddRows(t *testing.T) {
	e := newActEnv(t)
	for _, pg := range []string{`null`, `{}`, `[1]`, `["a"`, ``, `[""]`, `[null]`, `"desk:a"`} {
		e.putIn("", pg)
	}
	want := e.putIn("desk:a", `["desk:a"]`)
	last := e.putIn("", `["x"]`)
	p := e.read(app.LocalActivityInput{After: after(0), Projects: []string{"desk:a"}})
	if got := seqs(p); !slices.Equal(got, []int64{want}) || p.NextAfter != last {
		t.Errorf("odd rows: %v next_after %d, want [%d] %d", got, p.NextAfter, want, last)
	}
	// narrowed to a gid that no row has: none, next_after the newest, no gap
	p = e.read(app.LocalActivityInput{After: after(0), Projects: []string{"nope"}})
	if len(p.Items) != 0 || p.NextAfter != last || p.Gap {
		t.Errorf("no row: %+v", p)
	}
	// the same without after
	p = e.read(app.LocalActivityInput{Projects: []string{"nope"}})
	if len(p.Items) != 0 || p.NextAfter != last {
		t.Errorf("no row, newest: %+v", p)
	}
}

// A page full of rows left out goes on: reading again from next_after reaches the row kept
// after them, every row once, none lost (has_more while rows are left), with limit 1.
func TestAttackNarrowPagesReachTheKeptRow(t *testing.T) {
	e := newActEnv(t)
	for range 7 {
		e.putIn("desk:z", `["desk:z"]`)
	}
	kept := e.putIn("desk:a", `["desk:a"]`)
	for range 3 {
		e.putIn("desk:z", `["desk:z"]`)
	}
	cursor, var1 := int64(0), []int64{}
	for i := 0; i < 30; i++ {
		p := e.read(app.LocalActivityInput{After: after(cursor), Limit: 1, Projects: []string{"desk:a"}})
		var1 = append(var1, seqs(p)...)
		if p.NextAfter < cursor {
			t.Fatalf("next_after went back: %d < %d", p.NextAfter, cursor)
		}
		if p.NextAfter == cursor && p.HasMore {
			t.Fatalf("stuck at %d with has_more", cursor)
		}
		cursor = p.NextAfter
		if !p.HasMore {
			break
		}
	}
	if !slices.Equal(var1, []int64{kept}) {
		t.Errorf("kept rows %v, want [%d]", var1, kept)
	}
	if cursor != kept+3 {
		t.Errorf("ended at %d, want %d", cursor, kept+3)
	}
}

// Narrowing and the gap: a gap is still said when rows were dropped, whatever the project.
func TestAttackNarrowKeepsGap(t *testing.T) {
	e := newActEnv(t)
	a := e.putIn("desk:a", `["desk:a"]`)
	if _, err := e.db.Exec(`INSERT INTO desk_meta(key, value) VALUES('activity_dropped', ?)`, a+5); err != nil {
		t.Fatal(err)
	}
	p := e.read(app.LocalActivityInput{After: after(1), Projects: []string{"nope"}})
	if !p.Gap {
		t.Errorf("gap lost when narrowed: %+v", p)
	}
}

// since + projects: the rows after the time of the project only; the older kept row of the
// project, and the newer row of another project, are left out; next_after the newest of all.
func TestAttackNarrowSince(t *testing.T) {
	e := newActEnv(t)
	old := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)
	if _, err := e.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids)
		VALUES(?, 'tui', 'update_task', 'desk:t', 'desk:a', '', '["desk:a"]')`, old); err != nil {
		t.Fatal(err)
	}
	fresh := e.putIn("desk:a", `["desk:a"]`)
	last := e.putIn("desk:z", `["desk:z"]`)
	since := time.Now().Add(-time.Hour)
	p := e.read(app.LocalActivityInput{Since: &since, Limit: 1, Projects: []string{"desk:a"}})
	if got := seqs(p); !slices.Equal(got, []int64{fresh}) || p.NextAfter != last || p.HasMore {
		t.Errorf("since+project: %v next_after %d has_more %v, want [%d] %d false", got, p.NextAfter, p.HasMore, fresh, last)
	}
	// every row cut by the limit after narrowing, not before: z newer rows do not push a rows out
	for range 5 {
		e.putIn("desk:z", `["desk:z"]`)
	}
	p = e.read(app.LocalActivityInput{Since: &since, Limit: 1, Projects: []string{"desk:a"}})
	if got := seqs(p); !slices.Equal(got, []int64{fresh}) {
		t.Errorf("limit before narrowing? %v, want [%d]", got, fresh)
	}
}

// The task changes: narrowing without after cuts to the limit after narrowing too, and a
// row with a legacy empty / malformed project_gids is never kept.
func TestAttackAsanaChangesNarrow(t *testing.T) {
	e := newActEnv(t)
	put := func(task, projects string) int64 {
		r, err := e.db.Exec(`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES(?, 'task_changed', ?, ?)`,
			time.Now().UTC().Format(time.RFC3339Nano), task, projects)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	a := put("1", `["100"]`)
	for _, pg := range []string{`null`, `[""]`} {
		put("9", pg)
	}
	for range 5 {
		put("2", `["200"]`)
	}
	q := e.projQuery()
	p, err := q.AsanaChanges(e.ctx, app.AsanaChangesInput{Limit: 1, Projects: []string{"100"}})
	if err != nil || len(p.Items) != 1 || p.Items[0].Seq != a {
		t.Errorf("limit applied before narrowing: %+v %v", p, err)
	}
	p, err = q.AsanaChanges(e.ctx, app.AsanaChangesInput{After: after(0), Limit: 500, Projects: []string{"nope"}})
	if err != nil || len(p.Items) != 0 || p.NextAfter < a+5 {
		t.Errorf("nothing kept: %+v %v", p, err)
	}
}
