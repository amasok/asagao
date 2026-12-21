package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// unlinkingStore is a desk whose reference another writer takes off just before a move is
// written: after the lists of the task are read, or as the move begins.
type unlinkingStore struct {
	app.DeskStore
	unlink func()
}

func (s *unlinkingStore) DeskLinkedProjectsOf(ctx context.Context, task string) ([]readmodel.LocalProjectRef, error) {
	ps, err := s.DeskStore.DeskLinkedProjectsOf(ctx, task)
	s.unlink()
	return ps, err
}

func (s *unlinkingStore) DeskMoveLink(ctx context.Context, task, project, section, by string, now time.Time) (bool, error) {
	s.unlink()
	return s.DeskStore.DeskMoveLink(ctx, task, project, section, by, now)
}

// A reference taken off between the look and the move is not listed again (Issue #313).
func TestLocalLinkMoveDoesNotListAnew(t *testing.T) {
	h, st, p, secs := linkHarness(t)
	ctx := context.Background()
	d := h.m.deps.App.Desk(h.m.deps.Now)
	d.Store = &unlinkingStore{DeskStore: d.Store, unlink: func() {
		if _, _, err := st.DeskUnlink(ctx, []string{"t2"}, p, desk.ByCLI, testNow); err != nil {
			t.Error(err)
		}
	}}
	task := readmodel.TaskSummary{GID: "t2", Name: "転居届を出す", Linked: true}
	err := moveInLocalProject(d, nil)(ctx, task, p, secs[len(secs)-1])
	if err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), "もうこの窓口に並べていません") {
		t.Errorf("err = %v", err)
	}
	if got := linkSectionOf(t, st, p, "t2"); got != "" {
		t.Fatalf("listed again, in %q", got)
	}
	// m on the row still shown
	h.run(h.m.moveLink(task, p, secs[len(secs)-1], "あとで"))
	if got := linkSectionOf(t, st, p, "t2"); got != "" || !strings.Contains(h.m.status, "もうこの窓口に並べていません") {
		t.Fatalf("section %q, status %q", got, h.m.status)
	}
}
