package app_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
)

// With nested subtasks, comments on a subtask, a due date and a Status, the digest a dry run
// shows is the digest the send's Confirm is called with; the checklist order is the
// send's. A confirm that fails after the send is refused queues nothing, and a confirm that
// passes lets the one send through (Issue #142).
func TestGitHubDryRunDigestIsTheSendsDigest(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, "mcp:claude-code")
	mk := func(parent, name string) string {
		return newDeskTaskIn(t, st, desk.NewTask{ParentGID: parent, Name: name, DueOn: "2026-12-25"})
	}
	a := mk(g, "子A")
	mk(g, "子B")
	a1 := mk(a, "孫A1")
	mk(a1, "ひ孫")
	if _, err := st.DeskAddComment(ctx, a1, "孫のコメント", desk.ByTUI, ghNow); err != nil {
		t.Fatal(err)
	}
	target := app.DeskGitHubTarget{Project: "amasok/1", Status: "done"}
	dry, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Subtasks: true, DryRun: true, Target: target}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range dry.GitHub.Checklist {
		names = append(names, c.Name)
	}
	want := []string{"下調べ", "子A", "孫A1", "ひ孫", "子B"}
	if !slices.Equal(names, want) {
		t.Fatalf("checklist %v", names)
	}
	var sawDigest string
	in := app.SendInput{From: g, To: gid.PlaceGitHub, Subtasks: true, Target: target,
		Confirm: func(digest string) error { sawDigest = digest; return errors.New("refused after the check") }}
	if _, err := d.SendTo(ctx, in, nil); err == nil {
		t.Fatal("a refusing confirm let the send through")
	}
	if sawDigest != dry.GitHub.Digest {
		t.Errorf("dry run digest %q, send's %q", dry.GitHub.Digest, sawDigest)
	}
	if c := queuedCreates(t, st); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
	if r, err := st.DeskTaskRecord(ctx, g); err != nil || r.SentTo != "" {
		t.Errorf("taken %+v %v", r, err)
	}
	in.Confirm = func(digest string) error {
		if digest != dry.GitHub.Digest {
			return app.ErrGitHubDryRunFirst
		}
		return nil
	}
	if _, err := d.SendTo(ctx, in, nil); err != nil {
		t.Fatalf("the send of what was shown: %v", err)
	}
	if c := queuedCreates(t, st); len(c) != 1 {
		t.Errorf("queued %d", len(c))
	}
	// The same send again is Already: the confirm is not asked for a digest it could refuse.
	if _, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Subtasks: true, DryRun: true, Target: target}, nil); err != nil {
		t.Logf("dry run of a sent task: %v", err)
	}
	if c := queuedCreates(t, st); len(c) != 1 {
		t.Errorf("queued %d after a second look", len(c))
	}
}
