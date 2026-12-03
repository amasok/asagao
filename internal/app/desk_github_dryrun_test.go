package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// The CLI agent's dry runs (design 9 章「CLI の agent」): a dry run kept lets one send of the
// same task, target and content through, for 10 minutes; another target, content changed
// since, a second send and an old dry run are refused.
func TestGitHubDryRunGate(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByCLIAgent)
	now := ghNow
	d.Clock = func() time.Time { return now }
	preview := func(status string) *app.GitHubSendPreview {
		t.Helper()
		out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true,
			Target: app.DeskGitHubTarget{Project: "amasok/1", Status: status}}, nil)
		if err != nil || out.GitHub == nil || out.GitHub.Digest == "" {
			t.Fatalf("dry run %+v %v", out.GitHub, err)
		}
		return out.GitHub
	}
	// take uses the dry run kept up for a send that would send pv.
	take := func(pv *app.GitHubSendPreview) error {
		confirm, err := d.TakeGitHubDryRun(ctx, g)
		if err != nil {
			return err
		}
		return confirm(pv.Digest)
	}
	todo := preview("Todo")
	if preview("Todo").Digest != todo.Digest {
		t.Fatal("the same send has two digests")
	}
	if preview("Done").Digest == todo.Digest || preview("").Digest == todo.Digest {
		t.Fatal("another status has the same digest")
	}
	if err := take(todo); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Fatalf("no dry run: %v", err)
	}
	if err := d.RememberGitHubDryRun(ctx, g, todo); err != nil {
		t.Fatal(err)
	}
	if err := take(preview("Done")); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Fatalf("another status: %v", err)
	}
	if err := take(todo); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Fatalf("used up by the refused one: %v", err)
	}

	// Once, within 10 minutes.
	if err := d.RememberGitHubDryRun(ctx, g, todo); err != nil {
		t.Fatal(err)
	}
	now = ghNow.Add(app.GitHubDryRunTTL - time.Second)
	if err := take(todo); err != nil {
		t.Fatalf("within 10 minutes: %v", err)
	}
	if err := take(todo); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Fatalf("twice: %v", err)
	}

	// 10 minutes is too late; a clock gone back too.
	for _, at := range []time.Time{ghNow.Add(app.GitHubDryRunTTL), ghNow.Add(-time.Second)} {
		now = ghNow
		if err := d.RememberGitHubDryRun(ctx, g, todo); err != nil {
			t.Fatal(err)
		}
		now = at
		if err := take(todo); !errors.Is(err, app.ErrGitHubDryRunFirst) {
			t.Errorf("at %v: %v", at, err)
		}
	}

	// The notes changed since: another digest.
	now = ghNow
	if err := d.RememberGitHubDryRun(ctx, g, todo); err != nil {
		t.Fatal(err)
	}
	notes := "書き換えた"
	if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, ghNow, nil); err != nil {
		t.Fatal(err)
	}
	if err := take(preview("Todo")); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Errorf("notes changed: %v", err)
	}
}

// The dry runs kept do not pile up: an old one is forgotten when another is kept.
func TestGitHubDryRunForgetsOld(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByCLIAgent)
	now := ghNow
	d.Clock = func() time.Time { return now }
	out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range []string{"desk:old1", "desk:old2"} {
		if err := d.RememberGitHubDryRun(ctx, task, out.GitHub); err != nil {
			t.Fatal(err)
		}
	}
	now = ghNow.Add(time.Hour)
	if err := d.RememberGitHubDryRun(ctx, g, out.GitHub); err != nil {
		t.Fatal(err)
	}
	state, err := st.GitHubState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for k := range state {
		if k == "dryrun:desk:old1" || k == "dryrun:desk:old2" {
			t.Errorf("%s is kept", k)
		}
	}
	if state["dryrun:"+g] == "" {
		t.Errorf("the new one is not kept: %v", state)
	}
}
