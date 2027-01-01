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
	people, places, err := s.ApprovalRefNames(ctx, all, all)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people["u1"] != "Ev[31mil" {
		t.Errorf("people = %q", people)
	}
	if places["t1"] != "ソファを買う" || places["p1"] == "" || places["u1"] != "" || places["nope"] != "" {
		t.Errorf("places = %q", places)
	}
	if people, places, err = s.ApprovalRefNames(ctx, nil, nil); err != nil || len(people)+len(places) != 0 {
		t.Errorf("none: %v %v %v", people, places, err)
	}
}
