package app_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #292 (openspec/changes/archive/2026-12-18-approval-events design 6 章, 12 章の 6): the local activity
// and the record of the Asana changes narrowed to projects.

// putIn adds an activity row of the projects given (project_gids as written), returning its
// seq; old, a row from before the projects were written (project_gids '[]', its
// project_gid only).
func (e *actEnv) putIn(project string, projects string) int64 {
	e.t.Helper()
	r, err := e.db.Exec(`INSERT INTO desk_activity(at, by, action, target_gid, project_gid, name, project_gids)
		VALUES(?, 'tui', 'update_task', 'desk:t', ?, '', ?)`, time.Now().UTC().Format(time.RFC3339Nano), project, projects)
	if err != nil {
		e.t.Fatal(err)
	}
	id, _ := r.LastInsertId()
	return id
}

func TestLocalActivityProjects(t *testing.T) {
	e := newActEnv(t)
	a := e.putIn("desk:a", `["desk:a"]`)
	b := e.putIn("", `["123"]`)                   // (a local subtask of an Asana task of 123)
	both := e.putIn("desk:a", `["desk:a","123"]`) // (sent: of both)
	old := e.putIn("desk:a", `[]`)                // (from before: of its project_gid)
	none := e.putIn("", `[]`)                     // (of no project: never shown when narrowed)
	other := e.putIn("desk:z", `["desk:z"]`)

	// after: the rows of desk:a only, next_after past the last read
	p := e.read(app.LocalActivityInput{After: after(0), Projects: []string{"desk:a"}})
	if got, want := seqs(p), []int64{old, both, a}; !slices.Equal(got, want) {
		t.Errorf("desk:a: %v, want %v", got, want)
	}
	if p.NextAfter != other {
		t.Errorf("next_after %d, want %d (past the rows left out)", p.NextAfter, other)
	}
	// two: the rows of either
	p = e.read(app.LocalActivityInput{After: after(0), Projects: []string{"desk:a", "123"}})
	if got, want := seqs(p), []int64{old, both, b, a}; !slices.Equal(got, want) {
		t.Errorf("desk:a or 123: %v, want %v", got, want)
	}
	// a page whose rows are all left out still goes on
	p = e.read(app.LocalActivityInput{After: after(old), Limit: 1, Projects: []string{"desk:a"}})
	if len(p.Items) != 0 || p.NextAfter != none || !p.HasMore {
		t.Errorf("after %d limit 1: %+v, want no item, next_after %d, has_more", old, p, none)
	}
	// without after: the newest rows kept, cut to the limit
	p = e.read(app.LocalActivityInput{Limit: 2, Projects: []string{"123"}})
	if got, want := seqs(p), []int64{both, b}; !slices.Equal(got, want) || p.NextAfter != other {
		t.Errorf("newest of 123: %v next_after %d, want %v %d", got, p.NextAfter, want, other)
	}
	// since: the rows kept after the time
	since := time.Now().Add(-time.Hour)
	p = e.read(app.LocalActivityInput{Since: &since, Limit: 1, Projects: []string{"desk:z"}})
	if got := seqs(p); !slices.Equal(got, []int64{other}) {
		t.Errorf("since, desk:z: %v", got)
	}
	// the items say their projects ([project_gid] for a row from before)
	p = e.read(app.LocalActivityInput{After: after(both), Limit: 1})
	if len(p.Items) != 1 || !slices.Equal(p.Items[0].ProjectGIDs, []string{"desk:a"}) {
		t.Errorf("old row: %+v", p.Items)
	}
}

func TestAsanaChangesProjects(t *testing.T) {
	e := newActEnv(t)
	put := func(op, task, projects string) int64 {
		r, err := e.db.Exec(`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES(?, ?, ?, ?)`,
			time.Now().UTC().Format(time.RFC3339Nano), op, task, projects)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	q := app.Query{QueryStore: e.st, Desk: e.st}
	a := put("task_changed", "1", `["100"]`)
	put("task_changed", "2", `["200"]`)
	sub := put("task_added", "3", `["100","300"]`)
	last := put("task_removed", "4", `[]`)
	p, err := q.AsanaChanges(e.ctx, app.AsanaChangesInput{After: after(0), Limit: 10, Projects: []string{"100"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, it := range p.Items {
		got = append(got, it.Seq)
	}
	if want := []int64{sub, a}; !slices.Equal(got, want) || p.NextAfter != last {
		t.Errorf("100: %v next_after %d, want %v %d", got, p.NextAfter, want, last)
	}
	p, err = q.AsanaChanges(e.ctx, app.AsanaChangesInput{Limit: 1, Projects: []string{"300"}})
	if err != nil || len(p.Items) != 1 || p.Items[0].Seq != sub || p.NextAfter != last {
		t.Errorf("newest of 300: %+v %v", p, err)
	}
}

// Issue #319: a row is of the local projects listing its task by reference too, in every
// way of reading; it says them, and a row without any has no such item.
func TestActivityAndChangesByLocalProject(t *testing.T) {
	e := newActEnv(t)
	insert := func(q string, args ...any) int64 {
		t.Helper()
		r, err := e.db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	const act = `INSERT INTO desk_activity(at, by, action, target_gid, name, project_gids, local_project_gids) VALUES(?, 'tui', 'add_comment', '1', '', '["100"]', ?)`
	listed, plain := insert(act, now, `["desk:a","desk:b"]`), insert(act, now, `[]`)
	since := time.Now().Add(-time.Hour)
	for name, in := range map[string]app.LocalActivityInput{
		"after": {After: after(0)}, "since": {Since: &since}, "newest": {},
	} {
		in.Projects = []string{"desk:b"}
		p := e.read(in)
		if !slices.Equal(seqs(p), []int64{listed}) || p.NextAfter != plain ||
			!slices.Equal(p.Items[0].LocalProjectGIDs, []string{"desk:a", "desk:b"}) {
			t.Errorf("local activity, %s: %+v", name, p)
		}
	}
	const change = `INSERT INTO asana_changes(at, op, task_gid, project_gids, local_project_gids) VALUES(?, 'task_changed', '1', '["100"]', ?)`
	listed, plain = insert(change, now, `["desk:a","desk:b"]`), insert(change, now, `[]`)
	q := app.Query{QueryStore: e.st, Desk: e.st}
	for name, in := range map[string]app.AsanaChangesInput{"after": {After: after(0)}, "newest": {}} {
		in.Limit, in.Projects = 10, []string{"desk:b"}
		p, err := q.AsanaChanges(e.ctx, in)
		if err != nil || len(p.Items) != 1 || p.Items[0].Seq != listed || p.NextAfter != plain ||
			!slices.Equal(p.Items[0].LocalProjectGIDs, []string{"desk:a", "desk:b"}) {
			t.Errorf("changes, %s: %+v %v", name, p, err)
		}
		in.Projects = nil
		p, err = q.AsanaChanges(e.ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(p.Items[0]); p.Items[0].Seq != plain || strings.Contains(string(b), "local_project_gids") {
			t.Errorf("a row in no local project: %s", b)
		}
	}
}

func TestResolveActivityProjects(t *testing.T) {
	e := newActEnv(t)
	q := app.Query{QueryStore: e.st, Desk: e.st}
	g, err := e.st.DeskCreateProject(e.ctx, desk.NewProject{Name: "作業メモ"}, desk.ByTUI, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := q.ResolveActivityProjects(e.ctx, []string{"作業メモ", g})
	if err != nil || !slices.Equal(got, []string{g}) {
		t.Errorf("by name and gid: %v %v, want [%s]", got, err, g)
	}
	if got, err := q.ResolveActivityProjects(e.ctx, nil); err != nil || got != nil {
		t.Errorf("none: %v %v", got, err)
	}
	for _, bad := range [][]string{
		{"desk:0000000000000000"},      // a desk: gid of no local project
		{"no such project"},            // a name of none
		{"gh:PVT_x"},                   // GitHub's Projects are not narrowed to
		{""},                           // empty
		{strings.Repeat("a", 257)},     // over 256 bytes
		{"a\x1b[31m"},                  // a control character
		{"\xff"},                       // not UTF-8
		slices.Repeat([]string{g}, 11), // more than 10
	} {
		if got, err := q.ResolveActivityProjects(e.ctx, bad); err == nil {
			t.Errorf("%q: %v, want an error", bad, got)
		}
	}
	if err := app.CheckActivityProjects(slices.Repeat([]string{strings.Repeat("a", 256)}, 10)); err != nil {
		t.Errorf("10 of 256 bytes: %v", err)
	}
	// the inputs refuse them too
	in := app.LocalActivityInput{Limit: 1, Projects: slices.Repeat([]string{g}, 11)}
	if err := in.Check(); err == nil {
		t.Error("LocalActivityInput with 11 projects: no error")
	}
	if _, err := q.AsanaChanges(e.ctx, app.AsanaChangesInput{Limit: 1, Projects: []string{"x\n"}}); err == nil {
		t.Error("AsanaChangesInput with a control character: no error")
	}
}
