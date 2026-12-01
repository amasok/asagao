package store

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
)

// #100: a custom field is written only to a task that can have it (it has a value of it,
// or is in a project the field is on). Asana answers 404 for the others, which the push
// took for a deleted task.
func TestSetCustomFieldRefusesTaskWithoutField(t *testing.T) {
	s := setupFields(t)
	ctx := context.Background()
	must(t, s.UpsertTasks(ctx, []asana.Task{
		{GID: "t2", Name: "転居届を出す", Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}},
		{GID: "t4", Name: "年末調整", Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p2"}}}},
		{GID: "t1a", Name: "サイズを測る", Parent: &asana.Ref{GID: "t1"}},
	}))
	for _, gid := range []string{"t1a", "t4"} {
		_, err := s.SetCustomFieldLocal(ctx, gid, "cf1", "o2", testNow)
		if err == nil || !strings.Contains(err.Error(), "このタスクには「優先度」がありません") {
			t.Errorf("%s: err = %v", gid, err)
		}
		if d, _ := s.GetTask(ctx, gid); len(d.CustomFields) != 0 {
			t.Errorf("%s changed locally: %+v", gid, d.CustomFields)
		}
	}
	if ops := fieldOpsOfKind(t, s, OpSetCustomField); len(ops) != 0 {
		t.Fatalf("queued for tasks without the field: %+v", ops)
	}
	// in the project, with no value yet: written
	if _, err := s.SetCustomFieldLocal(ctx, "t2", "cf1", "o2", testNow); err != nil {
		t.Fatal(err)
	}
	if ops := fieldOpsOfKind(t, s, OpSetCustomField); len(ops) != 1 || ops[0].TaskGID != "t2" {
		t.Fatalf("ops = %+v", ops)
	}
}

// #100: a disabled option is refused, unless the task has it already.
func TestSetCustomFieldRefusesDisabledOption(t *testing.T) {
	s := setupFields(t)
	ctx := context.Background()
	_, err := s.SetCustomFieldLocal(ctx, "t1", "cf1", "o3", testNow)
	if err == nil || !strings.Contains(err.Error(), "「低」は無効") {
		t.Fatalf("err = %v", err)
	}
	if v := fieldOf(t, s, "t1", "cf1").Value; v != "o1" {
		t.Fatalf("value = %v", v)
	}
	// a task that has the disabled option keeps it (setting it again is no change)
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う",
		Memberships:  []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{priorityField("o3")}}}))
	if _, err := s.SetCustomFieldLocal(ctx, "t1", "cf1", "o3", testNow); err != nil {
		t.Fatalf("the option it has: %v", err)
	}
}

// #100: tagging a task that has the tag, or untagging one that has not, queues nothing.
func TestTagChangesThatChangeNothingAreNotQueued(t *testing.T) {
	s := newTestStore(t) // t1 has g1 (買い物)
	ctx := context.Background()
	if _, err := s.AddTagLocal(ctx, "t1", "g1", "", testNow); err != nil {
		t.Fatal(err)
	}
	must(t, s.RemoveTagLocal(ctx, "t2", "g1", testNow))
	if n := countRows(t, s, "SELECT count(*) FROM outbox"); n != 0 {
		t.Fatalf("outbox has %d entries for changes that change nothing", n)
	}
	must(t, s.RemoveTagLocal(ctx, "t1", "g1", testNow))
	must(t, s.RemoveTagLocal(ctx, "t1", "g1", testNow))
	if n := countRows(t, s, "SELECT count(*) FROM outbox WHERE kind = 'remove_tag'"); n != 1 {
		t.Fatalf("%d remove_tag entries, want 1", n)
	}
	if _, err := s.AddTagLocal(ctx, "t2", "g1", "", testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTagLocal(ctx, "t2", "g1", "", testNow); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, "SELECT count(*) FROM outbox WHERE kind = 'add_tag'"); n != 1 {
		t.Fatalf("%d add_tag entries, want 1", n)
	}
}
