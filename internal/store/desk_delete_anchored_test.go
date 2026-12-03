package store

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Everything placed on an Asana task deleted at once (the TUI's space Z on 進み具合): one
// transaction, one activity row, kept as one set of rows that puts it all back; what
// another process deleted meanwhile is simply not there.
func TestDeskDeleteAnchored(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	const ai = "mcp:claude-code"
	a, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "直す", ParentGID: anchorGID}, ai, testNow)
	must(t, err)
	_, err = s.DeskCreateTask(ctx, desk.NewTask{Name: "孫", ParentGID: a}, ai, testNow)
	must(t, err)
	gone, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "消える", ParentGID: anchorGID}, ai, testNow)
	must(t, err)
	for _, text := range []string{"一つ目", "二つ目"} {
		_, err = s.DeskAddComment(ctx, anchorGID, text, ai, testNow)
		must(t, err)
	}
	// Another process deletes one before the user says yes.
	_, err = s.DeskDeleteTask(ctx, gone, ai, testNow, nil)
	must(t, err)
	before, err := s.DeskActivity(ctx, 0, 1000)
	must(t, err)

	var kept readmodel.DeskRows
	rows, err := s.DeskDeleteAnchored(ctx, anchorGID, desk.ByTUI, testNow, func(r readmodel.DeskRows) error { kept = r; return nil })
	must(t, err)
	if len(rows.Tasks) != 2 || len(rows.Comments) != 2 || len(rows.Anchors) != 1 || len(kept.Tasks) != 2 {
		t.Fatalf("deleted tasks %d comments %d anchors %d (kept %d)", len(rows.Tasks), len(rows.Comments), len(rows.Anchors), len(kept.Tasks))
	}
	got, err := s.DeskAnchored(ctx, anchorGID, 0)
	must(t, err)
	if len(got.Subtasks)+len(got.Comments) != 0 {
		t.Errorf("left: %+v", got)
	}
	after, err := s.DeskActivity(ctx, 0, 1000)
	must(t, err)
	if len(after) != len(before)+1 || after[0].Action != string(desk.ActionDeleteAnchored) || after[0].TargetGID != anchorGID {
		t.Errorf("activity: %d rows after %d, newest %+v", len(after), len(before), after[0])
	}
	if _, err := s.DeskDeleteAnchored(ctx, anchorGID, desk.ByTUI, testNow, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing left to delete: %v", err)
	}

	// Put back at once, in place.
	res, err := s.DeskRestore(ctx, rows, desk.ByTUI, testNow)
	must(t, err)
	if len(res.Moved) != 0 {
		t.Errorf("restore moved %+v", res.Moved)
	}
	got, err = s.DeskAnchored(ctx, anchorGID, 0)
	must(t, err)
	if len(got.Subtasks) != 1 || got.Subtasks[0].GID != a || got.Subtasks[0].NumSubtasks != 1 || len(got.Comments) != 2 {
		t.Errorf("restored: %+v", got)
	}

	// A keep that fails removes nothing.
	if _, err := s.DeskDeleteAnchored(ctx, anchorGID, desk.ByTUI, testNow, func(readmodel.DeskRows) error { return errors.New("disk full") }); err == nil {
		t.Fatal("a failed keep should refuse")
	}
	if got, _ := s.DeskAnchored(ctx, anchorGID, 0); len(got.Subtasks) != 1 || len(got.Comments) != 2 {
		t.Errorf("a failed keep removed things: %+v", got)
	}
	if _, err := s.DeskDeleteAnchored(ctx, "desk:t:1", desk.ByTUI, testNow, nil); err == nil {
		t.Error("a local gid is not an Asana task")
	}
}
