package app_test

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/task"
)

// Tasks.Edit (Issue #387, openspec/changes/archive/2026-12-25-outbox-core/design-task.md 2 章): a task's
// fields, relations and custom fields, all or none, under one check of the confirm token.

func TestEditWithFieldsNeedsTheToken(t *testing.T) {
	for name, req := range map[string]func() (bool, error){"on": on, "broken settings": broken} {
		t.Run(name, func(t *testing.T) {
			e := confirmEnv(t)
			due := "2026-12-24"
			edit := app.TaskEdit{Update: app.TaskUpdate{Due: &due},
				Relations: app.RelationEdit{Tags: task.TagEdit{Add: []task.TagRef{{Name: "新しいタグ"}}}},
				Fields:    e.fields("t1", map[string]any{"優先度": "低"}, nil, false)}
			if _, err := e.tasks().Edit(e.ctx, e.relations().Guarded(req), "t1", edit); !errors.Is(err, app.ErrConfirmRequired) {
				t.Fatalf("err = %v, want ErrConfirmRequired", err)
			}
			// nor without the use cases that know whether one is required
			if _, err := e.tasks().Edit(e.ctx, nil, "t1", edit); err == nil {
				t.Fatal("custom fields written without the relations' use cases")
			}
			e.noOutbox()
			if d := e.detail("t1"); d.DueOn == due || len(d.Tags) != 0 {
				t.Errorf("written: %+v", d)
			}
			edit.Fields = nil // the rest needs none
			if _, err := e.tasks().Edit(e.ctx, e.relations().Guarded(req), "t1", edit); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// What is not Asana's is refused before the store is asked, whichever part has it.
func TestEditRefusesOtherPlaces(t *testing.T) {
	e := confirmEnv(t)
	local := e.project("手元")
	name := "残らない名前"
	for what, rel := range map[string]app.RelationEdit{
		"project":    {Projects: []app.Link{{GID: "p2", On: true}, {GID: local, On: true}}},
		"follower":   {Followers: []app.Link{{GID: local, On: true}}},
		"dependency": {Dependencies: []app.Dependency{{Task: "t1", Dependency: "desk:x", Add: true}}},
		"github":     {Projects: []app.Link{{GID: "gh:PVT_x", On: true}}},
	} {
		if _, err := e.tasks().Edit(e.ctx, e.relations(), "t1", app.TaskEdit{Update: app.TaskUpdate{Name: &name}, Relations: rel}); err == nil {
			t.Errorf("%s taken", what)
		}
	}
	e.noOutbox()
	if d := e.detail("t1"); d.Name == name {
		t.Error("the name was written")
	}
}
