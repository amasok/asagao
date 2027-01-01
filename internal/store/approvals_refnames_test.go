package store

import (
	"context"
	"testing"
)

// The names for an approval's screen: people from the users only, places as Asana has them
// (not as a change awaiting approval names them), cleaned.
func TestApprovalRefNames(t *testing.T) {
	s := textFieldStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec("INSERT OR REPLACE INTO users (gid, name) VALUES ('u1', ?), ('u2', '')", "Ev\x1b[31mil"); err != nil {
		t.Fatal(err)
	}
	must(t, s.UpdateTaskLocal(asQueue(apvA, "update_task"), "t1", map[string]any{"name": "安全なタスク"}, testNow))
	sealed(t, s, apvA)
	all := []string{"u1", "u2", "p1", "t1", "nope", ""}
	got, err := s.ApprovalRefNames(ctx, all, all)
	if err != nil {
		t.Fatal(err)
	}
	people, places := got.People, got.Places
	if len(got.Alike) != 0 {
		t.Errorf("alike = %v", got.Alike)
	}
	if len(people) != 1 || people["u1"] != "Ev[31mil" {
		t.Errorf("people = %q", people)
	}
	if places["t1"] != "ソファを買う" || places["p1"] == "" || places["u1"] != "" || places["nope"] != "" {
		t.Errorf("places = %q", places)
	}
	if got, err = s.ApprovalRefNames(ctx, nil, nil); err != nil || len(got.People)+len(got.Places) != 0 {
		t.Errorf("none: %+v %v", got, err)
	}
	// one whose name starts another's, or is another's, is told from the one it is not
	if _, err := s.db.Exec("INSERT OR REPLACE INTO users (gid, name) VALUES ('a', '山'), ('b', '山田太郎'), ('c', '同じ'), ('d', '同じ ')"); err != nil {
		t.Fatal(err)
	}
	got, err = s.ApprovalRefNames(ctx, []string{"a", "b", "c"}, nil)
	if err != nil || !got.Alike["a"] || got.Alike["b"] || !got.Alike["c"] {
		t.Errorf("alike = %v, %v", got.Alike, err)
	}
}
