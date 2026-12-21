package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/wire"
)

// unlinkingStore is a store whose reference another writer takes off just before a move is
// written: after the lists of the task are read, or as the move begins.
type unlinkingStore struct {
	*store.Store
	unlink func()
}

func (s *unlinkingStore) DeskLinkedProjectsOf(ctx context.Context, task string) ([]readmodel.LocalProjectRef, error) {
	ps, err := s.Store.DeskLinkedProjectsOf(ctx, task)
	s.unlink()
	return ps, err
}

func (s *unlinkingStore) DeskMoveLink(ctx context.Context, task, project, section, by string, now time.Time) (bool, error) {
	s.unlink()
	return s.Store.DeskMoveLink(ctx, task, project, section, by, now)
}

// A reference taken off between the look and the move is not listed again (Issue #313).
func TestLocalLinkMoveDoesNotListAnew(t *testing.T) {
	h, st, p, secs := linkHarness(t)
	ctx := context.Background()
	h.m.deps.App = wire.UseCases(&unlinkingStore{Store: st, unlink: func() {
		if _, _, err := st.DeskUnlink(ctx, []string{"t2"}, p, desk.ByCLI, testNow); err != nil {
			t.Error(err)
		}
	}}).WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(h.m.deps.App, st)
	task := readmodel.TaskSummary{GID: "t2", Name: "転居届を出す", Linked: true}
	later := secs[len(secs)-1]

	// the marked rows' move
	err := moveInLocalProject(h.m.deps.App.Desk(h.m.deps.Now), nil)(ctx, task, p, later)
	if err == nil || !strings.Contains(i18n.Message(i18n.Ja, err), "もうこの窓口に並べていません") {
		t.Errorf("err = %v", err)
	}
	if got := linkSectionOf(t, st, p, "t2"); got != "" {
		t.Fatalf("listed again, in %q", got)
	}

	// m, H / L, on a reference listed until the move is written
	if _, err := st.DeskLink(ctx, []string{"t2"}, p, "", desk.ByCLI, testNow); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.moveLink(task, p, later, "あとで"))
	if got := linkSectionOf(t, st, p, "t2"); got != "" || !strings.Contains(h.m.status, "もうこの窓口に並べていません") {
		t.Fatalf("section %q, status %q", got, h.m.status)
	}
}
