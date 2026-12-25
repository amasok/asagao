package app_test

import (
	"errors"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// A project sent as it was shown, asked for again with what was shown then (an answer
// that was lost, send_to_asana with the same confirm): the first send, not a refusal for
// what is left of it being less than what was shown (Issue #442).
func TestSendProjectShownAgainIsTheFirstSend(t *testing.T) {
	e := newSendEnv(t)
	in, _, _ := e.shownProject()
	in.IncludeComments, in.IncludeLinks = true, true
	first, err := e.desk().SendProject(e.ctx, in, e.syncer)
	e.must(err)
	if first.ProjectGID == "" || first.Progress != "2/2" {
		t.Fatalf("first send = %+v", first)
	}
	again, err := e.desk().SendProject(e.ctx, in, e.syncer)
	if err != nil || again.ProjectGID != first.ProjectGID || again.Progress != "2/2" {
		t.Errorf("again: %v, %+v; want the first send's project %s", err, again, first.ProjectGID)
	}
}

// Half sent (one task changed on its way, left on the desk): asked for again with what
// was shown then, the task that changed is still not what was shown, and nothing is sent.
func TestSendProjectShownAgainStillRefusesWhatChanged(t *testing.T) {
	e := newSendEnv(t)
	in, a, b := e.shownProject()
	notes := "あとから足した本文"
	m := &midStore{Store: e.st}
	m.read = func() { _, err := e.desk().UpdateTask(e.ctx, a, desk.TaskChanges{NotesMD: &notes}); e.must(err) }
	d := e.desk()
	d.Store = m
	if out, err := d.SendProject(e.ctx, in, e.syncer); !errors.Is(err, app.ErrDeskSendLeft) || out.Progress != "1/2" {
		t.Fatalf("first send: %v, %+v", err, out)
	}
	_, err := e.desk().SendProject(e.ctx, in, e.syncer)
	if !errors.Is(err, app.ErrDeskSendChanged) || e.record(a).SentTo != "" || e.record(b).SentTo == "" {
		t.Errorf("again: %v (a sent to %q); want ErrDeskSendChanged, the task that changed still local", err, e.record(a).SentTo)
	}
	// and a task added since is not let through either
	e2 := newSendEnv(t)
	in2, _, _ := e2.shownProject()
	_, err = e2.desk().SendProject(e2.ctx, in2, e2.syncer)
	e2.must(err)
	added, addErr := e2.desk().CreateTask(e2.ctx, desk.NewTask{ProjectGID: in2.GID, Name: "見せていない"})
	if addErr != nil {
		return // (the desk does not take a task into a project sent: nothing to let through)
	}
	if _, err := e2.desk().SendProject(e2.ctx, in2, e2.syncer); !errors.Is(err, app.ErrDeskSendChanged) || e2.record(added).SentTo != "" {
		t.Errorf("a task added after the send: %v (sent to %q), want ErrDeskSendChanged", err, e2.record(added).SentTo)
	}
}
