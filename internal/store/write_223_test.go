package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// Issue #223: a pull that brings a task as it is stored does not write it again (the
// full-text trigger, its memberships and tags); one that brings a change writes it as before.

func TestUpsertTaskUnchangedIsNotWritten223(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	for _, q := range []string{
		"CREATE TABLE writes223(what TEXT)",
		"CREATE TRIGGER w223_tasks AFTER UPDATE ON tasks BEGIN INSERT INTO writes223 VALUES('tasks'); END",
		"CREATE TRIGGER w223_mdel AFTER DELETE ON task_memberships BEGIN INSERT INTO writes223 VALUES('memberships'); END",
		"CREATE TRIGGER w223_mins AFTER INSERT ON task_memberships BEGIN INSERT INTO writes223 VALUES('memberships'); END",
		"CREATE TRIGGER w223_tdel AFTER DELETE ON task_tags BEGIN INSERT INTO writes223 VALUES('tags'); END",
		"CREATE TRIGGER w223_tins AFTER INSERT ON task_tags BEGIN INSERT INTO writes223 VALUES('tags'); END",
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	writes := func() map[string]int {
		t.Helper()
		rows, err := s.db.QueryContext(ctx, "SELECT what, count(*) FROM writes223 GROUP BY what")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]int{}
		for rows.Next() {
			var w string
			var n int
			if err := rows.Scan(&w, &n); err != nil {
				t.Fatal(err)
			}
			out[w] = n
		}
		if _, err := s.db.ExecContext(ctx, "DELETE FROM writes223"); err != nil {
			t.Fatal(err)
		}
		return out
	}
	found := func(word string) int {
		t.Helper()
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM tasks_fts WHERE tasks_fts MATCH ?", `"`+word+`"`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	name := func() string {
		t.Helper()
		var n string
		if err := s.db.QueryRowContext(ctx, "SELECT name FROM tasks WHERE gid = 't223'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	upsert := func(task asana.Task) {
		t.Helper()
		if err := s.UpsertTasks(ctx, []asana.Task{task}); err != nil {
			t.Fatal(err)
		}
	}

	task := asana.Task{GID: "t223", Name: "粗大ごみを出す", Notes: "冷蔵庫と洗濯機", Workspace: &asana.Ref{GID: "w1"},
		DueOn: "2026-12-20", NumLikes: 2, Liked: true,
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		Tags:        []asana.Ref{{GID: "g1", Name: "家"}, {GID: "g2", Name: "急ぎ"}}}
	upsert(task)
	writes()

	// The same task again: nothing is written.
	upsert(task)
	if w := writes(); len(w) != 0 {
		t.Fatalf("writes for an unchanged task: %v; want none", w)
	}

	// The same tags in another order, the same membership listed twice: still nothing.
	same := task
	same.Tags = []asana.Ref{{GID: "g2", Name: "急ぎ"}, {GID: "g1", Name: "家"}}
	same.Memberships = append(append([]asana.Membership{}, task.Memberships...), task.Memberships...)
	upsert(same)
	if w := writes(); len(w) != 0 {
		t.Fatalf("writes for the same tags and memberships: %v; want none", w)
	}

	// A new name is written and found by the full-text search, the old one no longer.
	renamed := task
	renamed.Name = "粗大ごみを申し込む"
	upsert(renamed)
	if w := writes(); w["tasks"] == 0 || w["memberships"] != 0 || w["tags"] != 0 {
		t.Fatalf("writes for a new name: %v; want the task only", w)
	}
	if found("申し込む") != 1 || found("ごみを出す") != 0 {
		t.Fatalf("full-text search after a new name: new %d old %d; want 1 and 0", found("申し込む"), found("ごみを出す"))
	}

	// A column other than name (due_on) alone is written.
	due := renamed
	due.DueOn = "2026-12-21"
	upsert(due)
	if w := writes(); w["tasks"] == 0 {
		t.Fatalf("writes for a new due date: %v; want the task", w)
	}

	// Another section and another tag set are written.
	moved := due
	moved.Memberships = []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}
	moved.Tags = []asana.Ref{{GID: "g1", Name: "家"}}
	upsert(moved)
	w := writes()
	if w["memberships"] == 0 || w["tags"] == 0 {
		t.Fatalf("writes for a new section and tags: %v; want both", w)
	}
	var section string
	if err := s.db.QueryRowContext(ctx, "SELECT section_gid FROM task_memberships WHERE task_gid = 't223'").Scan(&section); err != nil || section != "s2" {
		t.Fatalf("section %q (%v); want s2", section, err)
	}
	var tags int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM task_tags WHERE task_gid = 't223'").Scan(&tags); err != nil || tags != 1 {
		t.Fatalf("tags %d (%v); want 1", tags, err)
	}
	// No tags at all from Asana: the task has none.
	untagged := moved
	untagged.Tags = nil
	upsert(untagged)
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM task_tags WHERE task_gid = 't223'").Scan(&tags); err != nil || tags != 0 {
		t.Fatalf("tags %d (%v); want 0", tags, err)
	}
	moved = untagged

	// An unsent local edit stays over what a pull brings, changed or not.
	if err := s.UpdateTaskLocal(ctx, "t223", map[string]any{"name": "手元で直した名前"}, testNow); err != nil {
		t.Fatal(err)
	}
	upsert(moved)
	if n := name(); n != "手元で直した名前" {
		t.Fatalf("name after a pull of the old name: %q; want the local edit", n)
	}
	upsert(moved)
	if n := name(); n != "手元で直した名前" || found("手元で直") != 1 {
		t.Fatalf("name after a second pull: %q (found %d); want the local edit, searchable", n, found("手元で直"))
	}
	changed := moved
	changed.Notes = "冷蔵庫だけ"
	upsert(changed)
	var notes string
	if err := s.db.QueryRowContext(ctx, "SELECT notes FROM tasks WHERE gid = 't223'").Scan(&notes); err != nil || notes != "冷蔵庫だけ" || name() != "手元で直した名前" {
		t.Fatalf("after a pull with new notes: name %q notes %q (%v); want the local name and the new notes", name(), notes, err)
	}
}
