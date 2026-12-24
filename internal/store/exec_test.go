package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// The writes of one statement (Store.exec, Issue #384) go through Store.tx: refused to
// asagao web, and to a store another asagao has migrated since OpenCurrent opened it.

// oneWrites are the writes of one statement, on s with ctx, about entry id.
func oneWrites(ctx context.Context, s *Store, id int64) map[string]func() error {
	return map[string]func() error{
		"BeginSend":                    func() error { _, err := s.BeginSend(ctx, id, testNow); return err },
		"CountAttempt":                 func() error { return s.CountAttempt(ctx, id, testNow) },
		"ReleaseNotSent":               func() error { return s.ReleaseNotSent(ctx, id) },
		"ReleaseOp":                    func() error { return s.ReleaseOp(ctx, id) },
		"CancelSend":                   func() error { return s.CancelSend(ctx, id, "") },
		"MarkOpVerify":                 func() error { return s.MarkOpVerify(ctx, id, "n") },
		"HoldOp":                       func() error { return s.HoldOp(ctx, id, "n") },
		"ClearVerify":                  func() error { _, err := s.ClearVerify(ctx, id); return err },
		"MarkOpConflict":               func() error { return s.MarkOpConflict(ctx, id, map[string]any{"name": "x"}) },
		"MarkOpFailed":                 func() error { return s.MarkOpFailed(ctx, id, errors.New("x")) },
		"MarkOpFailedVerify":           func() error { return s.MarkOpFailedVerify(ctx, id, errors.New("x")) },
		"ReleaseGitHubOp":              func() error { return s.ReleaseGitHubOp(ctx, id) },
		"MarkGitHubOpVerify":           func() error { return s.MarkGitHubOpVerify(ctx, id, "n") },
		"MarkGitHubOpFailed":           func() error { return s.MarkGitHubOpFailed(ctx, id, "n") },
		"SetGitHubProjectCannotUpdate": func() error { return s.SetGitHubProjectCannotUpdate(ctx, "gh:PVT_1") },
		"SetSyncState":                 func() error { return s.SetSyncState(ctx, "k", "v") },
		"ClearCardFields":              func() error { return s.ClearCardFields(ctx, "p9") },
		"UpsertUser":                   func() error { return s.UpsertUser(ctx, model.User{GID: "u9", Name: "x"}) },
		"ApplySectionName":             func() error { return s.ApplySectionName(ctx, "s9", "x") },
		"ApplyTag":                     func() error { return s.ApplyTag(ctx, model.Tag{GID: "g9", Name: "x"}) },
		"SetAttachmentPath":            func() error { return s.SetAttachmentPath(ctx, "a9", "x") },
		"SetProjectArchivedLocal":      func() error { return s.SetProjectArchivedLocal(ctx, "p9", true) },
		"WantProject":                  func() error { _, err := s.WantProject(ctx, "123"); return err },
	}
}

func TestOneWritesAreRefusedToWeb(t *testing.T) {
	s := attackStore(t)
	ctx := context.Background()
	must(t, s.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "b"}, testNow))
	before := allOps(t, s)
	for name, f := range oneWrites(webCtx(), s, before[0].ID) {
		if err := f(); !errors.Is(err, ErrWebWrite) {
			t.Errorf("%s: %v, want ErrWebWrite", name, err)
		}
	}
	if after := allOps(t, s); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the outbox changed: %v", after)
	}
	// (the revision is no such change: a send that asagao web started raises it)
	must(t, s.BumpAsanaRev(webCtx()))
}

func TestOneWritesLookAtTheVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	other := openNew(t, path)
	must(t, other.UpsertTasks(ctx, []model.Task{{GID: "t2", Name: "a"}}))
	must(t, other.UpdateTaskLocal(ctx, "t2", map[string]any{"name": "b"}, testNow))
	id := allOps(t, other)[0].ID
	s, err := OpenCurrent(ctx, path)
	must(t, err)
	defer s.Close()
	for name, f := range oneWrites(ctx, s, id) { // (the version it was opened with)
		if err := f(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	must(t, s.BumpAsanaRev(ctx))
	revs, err := other.Revs(ctx)
	must(t, err)
	before := fmt.Sprint(allOps(t, other))

	_, err = other.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1))
	must(t, err)
	late := oneWrites(ctx, s, id)
	late["BumpAsanaRev"] = func() error { return s.BumpAsanaRev(ctx) }
	for name, f := range late {
		if err := f(); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("%s: %v, want ErrNewerSchema", name, err)
		}
	}
	if got, err := other.Revs(ctx); err != nil || got.Asana != revs.Asana {
		t.Errorf("the revision: %+v (%v), was %+v", got, err, revs)
	}
	if after := fmt.Sprint(allOps(t, other)); after != before {
		t.Errorf("the outbox changed: %s", after)
	}
}
