package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/wire"
)

// A desk task being sent to GitHub is read as the desk's, saying where it goes (not as one
// moved to Asana); once made, it points at the GitHub item, with no task read (Asana is
// not where it went).
func TestReadTaskSentToGitHub(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByTUI)
	out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	q := wire.UseCases(st).WithDesk(desk.ByTUI, t.TempDir()).Query()
	r, err := q.ReadTask(ctx, g)
	if err != nil || r.Task == nil || r.MovedTo != "" || !strings.Contains(r.Note, "being sent to GitHub as "+out.TaskGID) {
		t.Fatalf("being sent: %+v %v", r, err)
	}
	if d.GitHubSentAs(ctx, out.TaskGID) != out.TaskGID {
		t.Error("a placeholder not made reads as made")
	}
	ops, err := st.PendingGitHubOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			if err := st.GitHubCreateMade(ctx, op.ID, ghmodel.Made{ID: "PVTI_new"}, ghNow); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := d.GitHubSentAs(ctx, out.TaskGID); got != "gh:PVTI_new" {
		t.Errorf("made as %q", got)
	}
	r, err = q.ReadTask(ctx, g)
	if err != nil || r.Task != nil || r.MovedTo != "gh:PVTI_new" || !strings.Contains(r.Note, "sent to GitHub as gh:PVTI_new") {
		t.Fatalf("made: %+v %v", r, err)
	}
}
