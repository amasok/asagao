package app_test

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// A send goes by the way its pair of places has: desk → Asana is Desk.Send's, desk →
// GitHub sendDeskToGitHub's (Issue #106 段 3); a pair with none (Asana → Asana) is refused
// without writing.
func TestSendToByThePairOfPlaces(t *testing.T) {
	e := newSendEnv(t)
	a := e.task(desk.NewTask{Name: "どこへ"})
	if _, err := e.desk().SendTo(e.ctx, app.SendInput{From: "1209", To: gid.PlaceAsana, Target: app.DeskAsanaTarget{Project: "新居"}}, nil); !errors.Is(err, app.ErrSendUnsupported) {
		t.Errorf("Asana → Asana: %v", err)
	}
	if _, err := e.desk().SendTo(e.ctx, app.SendInput{From: a, To: gid.PlaceGitHub, Target: app.DeskAsanaTarget{Project: "新居"}}, nil); err == nil {
		t.Error("desk → GitHub took an Asana target")
	}
	if n := e.unsent(); n != 0 {
		t.Fatalf("%d queued by a refused send", n)
	}
	if _, err := e.desk().SendTo(e.ctx, app.SendInput{From: a, To: gid.PlaceAsana, Target: "新居"}, nil); err == nil {
		t.Error("a target of another pair's type was taken")
	}
	out, err := e.desk().SendTo(e.ctx, app.SendInput{From: a, To: gid.PlaceAsana, Target: app.DeskAsanaTarget{Project: "新居"},
		Subtasks: true}, e.syncer)
	e.must(err)
	if r := e.record(a); r.SentTo != out.TaskGID || !gid.IsLocal(out.TaskGID) {
		t.Fatalf("sent %+v, the desk %+v", out, r)
	}
	// Desk.Send is the same send: a second one is that send.
	again := e.send(app.DeskSendInput{GID: a, Project: "新居"})
	if !again.Already || again.TaskGID != out.TaskGID {
		t.Fatalf("again %+v", again)
	}
}
