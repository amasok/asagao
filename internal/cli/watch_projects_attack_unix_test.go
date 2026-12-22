//go:build unix

package cli

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
)

// Attacks on --project (Issue #292 stage 2, design 6 章).

func openRaw(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

type recSource struct {
	watchSource
	got *[][]string
}

func (r recSource) LocalActivity(ctx context.Context, in usecase.LocalActivityInput) (usecase.LocalActivityPage, error) {
	*r.got = append(*r.got, in.Projects)
	return r.watchSource.LocalActivity(ctx, in)
}

type recAsana struct {
	asanaWatchSource
	got *[][]string
}

func (r recAsana) AsanaChanges(ctx context.Context, in usecase.AsanaChangesInput) (usecase.AsanaChangesPage, error) {
	*r.got = append(*r.got, in.Projects)
	return r.asanaWatchSource.AsanaChanges(ctx, in)
}

// Issue #319: narrowed to a local project by its name, watch and task changes print the
// rows of what it lists by reference, of both sources, with local_project_gids.
func TestWatchLocalProjectOfListedTasks(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "project", "create", "窓口", "--local-only")
	page := decode[usecase.LocalActivityPage](t, first(mustRun(t, "--json", "local", "activity")))
	g := page.Items[0].ProjectGID
	from := newestSeq(t)
	db := openRaw(t)
	defer db.Close()
	for _, q := range []string{
		`INSERT INTO desk_activity(at, by, action, target_gid, name, project_gids, local_project_gids) VALUES('2026-12-18T00:00:00Z', 'tui', 'add_comment', '77', '', '["9"]', '["` + g + `"]')`,
		`INSERT INTO desk_activity(at, by, action, target_gid, name, project_gids) VALUES('2026-12-18T00:00:01Z', 'tui', 'add_comment', '78', '', '["9"]')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids, local_project_gids) VALUES('2026-12-18T00:00:00Z', 'task_changed', '77', '["9"]', '["` + g + `"]')`,
		`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-18T00:00:01Z', 'task_changed', '78', '["9"]')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	out, errOut, err := runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--after", seqText(from), "--after-asana", "0", "--project", "窓口")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines:\n%s", out)
	}
	for i, source := range []string{"local", "asana"} {
		if !strings.Contains(lines[i], `"source":"`+source+`"`) || !strings.Contains(lines[i], `"task_gid":"77"`) ||
			!strings.Contains(lines[i], `"project_gids":["9"],"local_project_gids":["`+g+`"]`) {
			t.Errorf("line %d: %s", i, lines[i])
		}
	}
	changes := decode[usecase.AsanaChangesPage](t, first(mustRun(t, "--json", "task", "changes", "--project", g)))
	if len(changes.Items) != 1 || changes.Items[0].TaskGID != "77" || changes.NextAfter != 2 {
		t.Errorf("task changes: %+v", changes)
	}
}

func TestAttackWatchProjectBothSourcesAndState(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "project", "create", "作業メモA", "--local-only")
	from := newestSeq(t)
	mustRun(t, "--json", "task", "create", "in A", "--local-only", "--project", "作業メモA")
	page := decode[usecase.LocalActivityPage](t, first(mustRun(t, "--json", "local", "activity", "--after", seqText(from))))
	if len(page.Items) == 0 || len(page.Items[0].ProjectGIDs) == 0 {
		t.Fatalf("no project gid: %+v", page)
	}
	gA := page.Items[0].ProjectGIDs[0]
	putAsanaChanges(t, filepath.Join(config.DataDir(), "store.db")) // seqs 1..3: none of A's
	insertAsana := func(projects string) {
		t.Helper()
		db := openRaw(t)
		defer db.Close()
		if _, err := db.Exec(`INSERT INTO asana_changes(at, op, task_gid, project_gids) VALUES('2026-12-16T09:20:00Z', 'task_changed', '77', ?)`, projects); err != nil {
			t.Fatal(err)
		}
	}
	insertAsana(`["` + gA + `"]`) // seq 4: an Asana row of A (a task of the project)
	insertAsana(`["999"]`)        // seq 5

	var local, asanaReads [][]string
	hooks := &watchHooks{
		source: func(s watchSource) watchSource { return recSource{s, &local} },
		asana:  func(s asanaWatchSource) asanaWatchSource { return recAsana{s, &asanaReads} },
	}
	state := filepath.Join(t.TempDir(), "w.json")
	if err := os.WriteFile(state, []byte(`{"local":`+seqText(from)+`,"asana":0}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runWatch(t, hooks, nil, "watch", "--jsonl", "--once", "--state", state, "--project", "作業メモA")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	var asanaN, localN int
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		switch {
		case strings.Contains(l, `"source":"asana"`) && strings.Contains(l, `"gap"`):
			t.Errorf("gap in %s", l)
		case strings.Contains(l, `"source":"asana"`):
			asanaN++
			if !strings.Contains(l, `"seq":4`) {
				t.Errorf("an Asana line not of A: %s", l)
			}
		case strings.Contains(l, `"source":"local"`):
			localN++
		}
	}
	if asanaN != 1 || localN != 1 {
		t.Errorf("asana %d local %d lines, want 1 and 1:\n%s", asanaN, localN, out)
	}
	for _, g := range append(local, asanaReads...) {
		if len(g) != 1 || g[0] != gA {
			t.Errorf("a read with projects %v, want [%s] (both sources narrowed)", g, gA)
		}
	}
	if len(local) == 0 || len(asanaReads) == 0 {
		t.Errorf("reads: local %d asana %d", len(local), len(asanaReads))
	}
	// the state went past the rows left out, in both sources
	b, _ := os.ReadFile(state)
	if !strings.Contains(string(b), `"asana":5`) || !strings.Contains(string(b), `"local":`+seqText(from+1)) {
		t.Errorf("state %s, want asana 5 local %d", b, from+1)
	}
	// a restart: nothing, no gap, state unchanged
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state, "--project", "作業メモA")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("restart: %v %q", err, out)
	}
	// rows only of another project: the state still goes on and nothing is said
	insertAsana(`["999"]`)
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state, "--project", "作業メモA")
	b, _ = os.ReadFile(state)
	if err != nil || strings.TrimSpace(out) != "" || !strings.Contains(string(b), `"asana":6`) {
		t.Errorf("all left out: %v %q state %s", err, out, b)
	}
	// local rows only of another project: the local state goes on too, nothing is said
	insertActivityRow(t, "2026-12-18T00:00:00Z", "tui", "update_task", "desk:t", "desk:other", "")
	before := newestSeq(t)
	out, _, err = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--source", "local", "--state", state, "--project", "作業メモA")
	b, _ = os.ReadFile(state)
	if err != nil || strings.TrimSpace(out) != "" || !strings.Contains(string(b), `"local":`+seqText(before)) {
		t.Errorf("local all left out: %v %q state %s, want local %d", err, out, b, before)
	}
	// without --project the same state would show the rows (the narrowing is what hid them)
	if err := os.WriteFile(state, []byte(`{"local":`+seqText(from)+`,"asana":0}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, _ = runWatch(t, nil, nil, "watch", "--jsonl", "--once", "--state", state)
	if n := strings.Count(strings.TrimSpace(out), "\n") + 1; n < 6 {
		t.Errorf("without --project: %d lines\n%s", n, out)
	}
}

// task changes narrowed, and the text/JSON of local activity --project never has a name.
func TestAttackActivityProjectNoNameAndSince(t *testing.T) {
	deskCLIEnv(t)
	mustRun(t, "--json", "project", "create", "SECRET-PROJECT-NAME", "--local-only")
	mustRun(t, "--json", "task", "create", "SECRET-TASK-NAME", "--local-only", "--project", "SECRET-PROJECT-NAME")
	for _, args := range [][]string{
		{"--json", "local", "activity", "--project", "SECRET-PROJECT-NAME"},
		{"local", "activity", "--project", "SECRET-PROJECT-NAME"},
		{"--json", "local", "activity", "--since", "2000-01-01T00:00:00Z", "--project", "SECRET-PROJECT-NAME", "--limit", "1"},
	} {
		out, _ := mustRun(t, args...)
		if strings.Contains(out, "SECRET") {
			t.Errorf("%v: a name in %s", args, out)
		}
	}
	out, _ := mustRun(t, "--json", "local", "activity", "--since", "2000-01-01T00:00:00Z", "--project", "SECRET-PROJECT-NAME", "--limit", "1")
	p := decode[usecase.LocalActivityPage](t, out)
	if len(p.Items) != 1 || p.NextAfter < p.Items[0].Seq {
		t.Errorf("since+project limit 1: %+v", p)
	}
	// a project with only its own creation: that row, and next_after past the rows left out
	mustRun(t, "--json", "project", "create", "empty", "--local-only")
	out, _ = mustRun(t, "--json", "local", "activity", "--since", "2000-01-01T00:00:00Z", "--project", "empty")
	if q := decode[usecase.LocalActivityPage](t, out); len(q.Items) != 1 || q.Items[0].Op != "create_project" || q.NextAfter != q.Items[0].Seq {
		t.Errorf("empty project: %+v", q)
	}
	// hostile --project values and a missing value
	for _, v := range []string{"'; DROP TABLE desk_activity;--", "gh:PVT_x", "%", "\xff", "a\nb", "‮"} {
		if _, _, err := runCLISplit(t, "local", "activity", "--project", v); err == nil {
			t.Errorf("--project %q accepted", v)
		}
	}
	if _, _, err := runCLISplit(t, "local", "activity", "--project"); err == nil {
		t.Error("--project without a value accepted")
	}
	if _, _, err := runCLISplit(t, "local", "activity", "--project", ""); err == nil {
		t.Error("--project '' accepted")
	}
}
