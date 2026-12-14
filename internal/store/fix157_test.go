package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	model "github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #157: a send whose destination was taken from where the task was placed is
// written only while it is still placed there (read in the send's transaction).
func TestDeskSendPlacedAtChecksWhereItIsNow(t *testing.T) {
	ctx := context.Background()
	s := placedStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "計測の手順を決める", SectionGID: placedWeek}, "tui", testNow)
	must(t, err)
	send := readmodel.DeskSend{TaskGID: g, Target: readmodel.DeskSendTarget{Project: placedProject, Section: placedWeek},
		PlacedAt:  &readmodel.DeskSendPlace{Project: placedProject, Section: placedWeek},
		TaskNotes: plainText, Comment: plainComment}
	// moved to another section after the destination was taken
	must(t, s.DeskMoveTask(ctx, g, "", placedStudy, Position{}, "mcp:agent", testNow))
	if _, err := s.DeskSendTask(ctx, send, "tui", testNow); !errors.Is(err, readmodel.ErrDeskPlaceChanged) {
		t.Fatalf("send after a move: %v, want ErrDeskPlaceChanged", err)
	}
	if n, err := s.UnsentCount(ctx); err != nil || n != 0 {
		t.Fatalf("%d queued (%v), want none", n, err)
	}
	rec, err := s.DeskTaskRecord(ctx, g)
	must(t, err)
	if rec.SentTo != "" {
		t.Fatalf("refused send left it being sent to %s", rec.SentTo)
	}
	// taken from where it is now: sent there
	send.Target.Section, send.PlacedAt.Section = placedStudy, placedStudy
	res, err := s.DeskSendTask(ctx, send, "tui", testNow)
	must(t, err)
	if res.TaskGID == "" {
		t.Fatalf("send %+v", res)
	}
}

// Issue #157: a name two Asana projects have is refused, naming their gids; one is never
// picked. A gid still finds its project.
func TestResolveProjectSameNameAsksForTheGID(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	must(t, s.UpsertProjects(ctx, "w1", []model.Project{{GID: "9001", Name: "同名"}, {GID: "9002", Name: "同名"}}, "me"))
	_, err := s.ResolveProject(ctx, "同名")
	if !errors.Is(err, ErrAmbiguous) || !strings.Contains(err.Error(), "9001") || !strings.Contains(err.Error(), "9002") {
		t.Fatalf("same name: %v, want ErrAmbiguous naming 9001 and 9002", err)
	}
	for _, g := range []string{"9001", "9002"} {
		if got, err := s.ResolveProject(ctx, g); err != nil || got != g {
			t.Errorf("ResolveProject(%q) = %q, %v", g, got, err)
		}
	}
	// a gid wins over another project's name that is the same text
	must(t, s.UpsertProjects(ctx, "w1", []model.Project{{GID: "9003", Name: "9001"}}, "me"))
	if got, err := s.ResolveProject(ctx, "9001"); err != nil || got != "9001" {
		t.Errorf("ResolveProject(9001) = %q, %v, want the project with that gid", got, err)
	}
	// a part of the name matching both is ambiguous as before
	if _, err := s.ResolveProject(ctx, "同"); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("part of the name: %v", err)
	}
}
