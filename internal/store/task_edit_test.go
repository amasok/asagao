package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// EditTaskLocal (Issue #387, openspec/changes/outbox-core/design-task.md 2 章).

// everyPart is an edit of t1 of setupTextField with every part, each taking every branch.
func everyPart() readmodel.TaskEdit {
	return readmodel.TaskEdit{
		Changes: map[string]any{"name": "新しい名前", "due_on": "2026-11-25"},
		Tags:    task.TagEdit{Add: []task.TagRef{{Name: "新タグ"}, {GID: "g2"}}, Remove: []string{"g1"}},
		Fields: []readmodel.FieldWrite{{FieldGID: "cf1", NewOptions: []string{"至急"}}, {FieldGID: "cf4", Append: "B"},
			{FieldGID: "cf2", Value: 3.0, Confirmed: true}},
		Dependencies: []readmodel.TaskDependency{{Task: "t1", Dependency: "t2", Add: true}, {Task: "t3", Dependency: "t1", Add: true},
			{Task: "t1", Dependency: "t2"}},
		Followers: []readmodel.TaskRelation{{GID: "u2", On: true}, {GID: "me", On: true}, {GID: "u2"}},
		Projects:  []readmodel.TaskRelation{{GID: "p2", On: true}, {GID: "p1"}},
	}
}

func setupEdit(t *testing.T) *Store {
	t.Helper()
	s := setupTextField(t)
	must(t, s.UpsertTags(t.Context(), []asana.Tag{{GID: "g1", Name: "買い物"}, {GID: "g2", Name: "急ぎ"}}))
	must(t, s.UpsertTasks(t.Context(), []asana.Task{{GID: "t5", Name: "タグ付き", Tags: []asana.Ref{{GID: "g1", Name: "買い物"}}}}))
	_, err := s.AddTagLocal(t.Context(), "t1", "g1", "", testNow)
	must(t, err)
	_, err = s.db.Exec("DELETE FROM outbox")
	must(t, err)
	return s
}

// With one connection, a read outside the transaction would wait for the one it holds:
// every part is read and written in it.
func TestEditTaskLocalOnOneConnection(t *testing.T) {
	s := setupEdit(t)
	s.db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	must(t, s.EditTaskLocal(ctx, "t1", everyPart(), testNow))
	ops, err := s.ListOps(ctx)
	must(t, err)
	var kinds []Kind
	for _, op := range ops {
		kinds = append(kinds, op.Kind)
	}
	// (what is taken back within the edit is not queued)
	want := []Kind{OpUpdateTask, OpAddTag, OpAddTag, OpRemoveTag, OpCreateEnumOption, OpSetCustomField, OpSetCustomField, OpSetCustomField,
		OpAddDependency, OpAddFollower, OpAddProject, OpRemoveProject}
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
	// each of the functions that write one part alone, too
	must(t, s.SetFollowerLocal(ctx, "t2", "u2", true, testNow))
	must(t, s.SetProjectLocal(ctx, "t2", "p2", "", true, testNow))
	must(t, s.SetProjectLocal(ctx, "t2", "p1", "", false, testNow))
	must(t, s.SetDependencyLocal(ctx, "t2", "t3", true, testNow))
	must(t, s.ApplyTagEdit(ctx, "t2", task.TagEdit{Add: []task.TagRef{{Name: "別のタグ"}}}, testNow))
}

// Refused at its last part, an edit leaves neither its rows nor its changes of the cache.
func TestEditTaskLocalAllOrNothing(t *testing.T) {
	s := setupEdit(t)
	ctx := t.Context()
	before, err := s.GetTask(ctx, "t1")
	must(t, err)
	e := everyPart()
	e.Projects = append(e.Projects, readmodel.TaskRelation{GID: "nowhere", On: true})
	if err := s.EditTaskLocal(ctx, "t1", e, testNow); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if ops, err := s.ListOps(ctx); err != nil || len(ops) != 0 {
		t.Errorf("ops = %v, %v", ops, err)
	}
	after, err := s.GetTask(ctx, "t1")
	must(t, err)
	if after.Name != before.Name || len(after.Tags) != len(before.Tags) || len(after.Followers) != len(before.Followers) ||
		len(after.Memberships) != len(before.Memberships) {
		t.Errorf("t1 = %+v, want %+v", after, before)
	}
	var made int
	must(t, s.db.QueryRow("SELECT (SELECT count(*) FROM tags WHERE name = '新タグ') + (SELECT count(*) FROM custom_fields WHERE enum_options LIKE '%至急%')").Scan(&made))
	if made != 0 {
		t.Errorf("%d of the tag and the option it made are left", made)
	}
}

// An edit that changes nothing writes nothing, not even for a task that is not there.
func TestEditTaskLocalEmpty(t *testing.T) {
	s := setupEdit(t)
	must(t, s.EditTaskLocal(t.Context(), "nowhere", readmodel.TaskEdit{Changes: map[string]any{}, Fields: []readmodel.FieldWrite{}}, testNow))
}
