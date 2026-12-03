package store

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// The desk's list says what is being sent to GitHub (SendingTo, the placeholder), and what
// may be on GitHub (MaybeOnGitHub, not MaybeInAsana: Asana is not looked at for it).
func TestDeskListGitHubSends(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	sending, maybe := deskTaskToSend(t, st), deskTaskToSend(t, st)
	maybeOnGitHub(t, st, maybe, "") // first: it drops every create queued
	res := sendToGitHub(t, st, sending, "")
	ts, err := st.DeskTasks(ctx, readmodel.TaskFilter{})
	must(t, err)
	got := map[string]readmodel.TaskSummary{}
	for _, ts := range ts {
		got[ts.GID] = ts
	}
	if s := got[sending]; s.SendingTo != res.TaskGID || !gid.IsGitHubNew(s.SendingTo) || s.MaybeInAsana || s.MaybeOnGitHub {
		t.Errorf("being sent: %+v", s)
	}
	if m := got[maybe]; m.SendingTo != "" || m.MaybeInAsana || !m.MaybeOnGitHub {
		t.Errorf("maybe on GitHub: %+v", m)
	}
}
