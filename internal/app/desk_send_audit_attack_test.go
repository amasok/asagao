package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/wire"
)

// However many times a creation is lost, looked for and made again, each line that says
// what became of a maybe_made one (made, not_made) follows one maybe_made, and none is
// written twice (Issue #202). Here the creation is never known: 3 rounds.
func TestDeskSendProjectNotMadeNeverDoublesAttack(t *testing.T) {
	e := newSendEnv(t)
	api, lines := auditedSend(e)
	p := e.project("いつも切れる")
	e.fake.failProject = true
	send := func() error {
		_, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, api)
		return err
	}
	for round := 0; round < 3; round++ {
		for i := 0; i < 2; i++ {
			if err := send(); !errors.Is(err, app.ErrDeskProjectPending) {
				t.Fatalf("round %d try %d: %v", round, i, err)
			}
		}
		e.now = e.now.Add(11 * time.Minute)
	}
	// the last wait has not been used by a send yet: one more makes the third retry
	if err := send(); !errors.Is(err, app.ErrDeskProjectPending) {
		t.Fatal(err)
	}
	var kinds []string
	for _, l := range lines() {
		kinds = append(kinds, lineNote(l))
	}
	// maybe_made, [not_made, maybe_made]...: never two of a kind in a row, and a not_made
	// is always between two maybe_made
	mm, nm := "failed/"+wire.NoteMaybeMade, "failed/"+wire.NoteNotMade
	if len(kinds) == 0 || kinds[0] != mm {
		t.Fatalf("lines = %v", kinds)
	}
	for i := 1; i < len(kinds); i++ {
		if kinds[i] == kinds[i-1] {
			t.Fatalf("doubled at %d: %v", i, kinds)
		}
		if kinds[i] != mm && kinds[i] != nm {
			t.Fatalf("unexpected line at %d: %v", i, kinds)
		}
	}
	if kinds[len(kinds)-1] != mm {
		t.Fatalf("a not_made without the creation after it: %v", kinds)
	}
	if len(kinds) < 5 {
		t.Fatalf("expected at least 3 maybe_made and 2 not_made: %v", kinds)
	}
}

// Lost and then found only in a later look (not at once): one made line, and no not_made.
func TestDeskSendProjectMadeFoundLaterAttack(t *testing.T) {
	e := newSendEnv(t)
	api, lines := auditedSend(e)
	p := e.project("あとで見つかる")
	e.task(desk.NewTask{ProjectGID: p, Name: "1つ"})
	// made, answer lost, and the first look (inside the create) fails too: the fake lists
	// projects fine, so make it unseen by moving the clock past the claim for the look
	e.fake.loseProject = true
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, api); err != nil {
		t.Fatal(err)
	}
	// sending again goes on where it stopped: no more creation lines
	e.fake.loseProject = false
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, api); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	if len(ls) != 2 || lineNote(ls[0]) != "failed/"+wire.NoteMaybeMade || lineNote(ls[1]) != "sent/"+wire.NoteMade {
		t.Fatalf("lines = %v", ls)
	}
}

// A project whose creation was never in doubt writes neither made nor not_made.
func TestDeskSendProjectPlainCreationHasNoResultNoteAttack(t *testing.T) {
	e := newSendEnv(t)
	api, lines := auditedSend(e)
	p := e.project("ふつう")
	if _, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, api); err != nil {
		t.Fatal(err)
	}
	ls := lines()
	if len(ls) != 1 || lineNote(ls[0]) != "sent/" {
		t.Fatalf("lines = %v", ls)
	}
}
