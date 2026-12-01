package sync

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// Issue #107: a custom ID that cannot go in a path is never put in one (no custom_id
// request), is looked up through the search instead, and a match is still adopted.
func TestTaskByCustomIDUnpathableID(t *testing.T) {
	for _, id := range []string{"RC/../1", "RC 1", "RC-1\n", "日本語-1", "PVTI_x", "gh:RC-1", "RC%2F1", "RC-1?x=1"} {
		f := &customIDAttackServer{}
		s, _, _ := setupCustomIDAttack(t, f)
		_, err := s.TaskByCustomID(context.Background(), id)
		if f.customCalls != 0 {
			t.Errorf("%q: %d request(s) to the custom_id path", id, f.customCalls)
		}
		if f.searchCalls == 0 {
			t.Errorf("%q: no search (err %v)", id, err)
		}
		if err != nil && errors.Is(err, model.ErrNotAsanaGID) {
			t.Errorf("%q: the refusal leaks to the caller: %v", id, err)
		}
	}
	// and a task whose custom ID has such a form is found through the search
	f := &customIDAttackServer{
		searchRefs: []model.Ref{{GID: "t9", Name: "x"}},
		tasks:      map[string]string{"t9": customIDTaskJSON("t9", "x", "日本語-1")},
	}
	s, _, _ := setupCustomIDAttack(t, f)
	if gid, err := s.TaskByCustomID(context.Background(), "日本語-1"); err != nil || gid != "t9" {
		t.Errorf("= %q, %v", gid, err)
	}
}
