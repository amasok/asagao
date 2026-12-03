package app_test

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// A send with a target that is empty, a nil, a pointer or two destinations at once is
// refused without queueing anything, and the task stays on the desk.
func TestSendToRefusesBadTargets(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "だめな先"})
	var nilTarget *app.DeskAsanaTarget
	for name, target := range map[string]any{
		"nil":          nil,
		"typed nil":    nilTarget,
		"pointer":      &app.DeskAsanaTarget{Project: "新居"},
		"empty":        app.DeskAsanaTarget{},
		"two places":   app.DeskAsanaTarget{Project: "新居", MyTasks: true},
		"section only": app.DeskAsanaTarget{Section: "家具"},
	} {
		if _, err := e.desk().SendTo(e.ctx, app.SendInput{From: a, To: gid.PlaceAsana, Target: target}, e.syncer); err == nil {
			t.Errorf("%s: sent", name)
		}
	}
	if n := e.unsent(); n != 0 {
		t.Errorf("%d queued by refused sends", n)
	}
	if r := e.record(a); r.SentTo != "" {
		t.Errorf("the task reads as sent: %+v", r)
	}
}
