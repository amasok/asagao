package app_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// The dry run and the send read the desk the same way (Issue #142): what the dry run shows,
// the send queues, and a send an agent confirmed sends only what the dry run showed.

func newDeskTaskIn(t *testing.T, st *store.Store, task desk.NewTask) string {
	t.Helper()
	g, err := st.DeskCreateTask(context.Background(), task, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func queuedCreates(t *testing.T, st *store.Store) []outbox.GitHubCreate {
	t.Helper()
	ops, err := st.PendingGitHubOps(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []outbox.GitHubCreate
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft || op.Kind == outbox.KindGitHubCreateIssue {
			p, err := outbox.PayloadOf[outbox.GitHubCreate](op)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
	}
	return out
}

// Nested subtasks: the dry run's checklist is in the order of the body sent (each subtask
// right after its parent), and its digest is the send's (a confirm of it lets the send
// through).
func TestGitHubDryRunChecklistIsTheSendsOrder(t *testing.T) {
	ctx := context.Background()
	st, d, _ := deskToGitHub(t, false, desk.ByCLIAgent)
	root := newDeskTaskIn(t, st, desk.NewTask{Name: "親"})
	a := newDeskTaskIn(t, st, desk.NewTask{ParentGID: root, Name: "子A"})
	newDeskTaskIn(t, st, desk.NewTask{ParentGID: root, Name: "子B"})
	newDeskTaskIn(t, st, desk.NewTask{ParentGID: a, Name: "孫A1"})
	in := app.SendInput{From: root, To: gid.PlaceGitHub, Subtasks: true, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}
	dry, err := d.SendTo(ctx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range dry.GitHub.Checklist {
		names = append(names, c.Name)
	}
	if want := "子A,孫A1,子B"; strings.Join(names, ",") != want {
		t.Fatalf("checklist %v, want %s", names, want)
	}
	in.DryRun = false
	var seen string
	in.Confirm = func(digest string) error {
		seen = digest
		if digest != dry.GitHub.Digest {
			return app.ErrGitHubDryRunFirst
		}
		return nil
	}
	if _, err := d.SendTo(ctx, in, nil); err != nil {
		t.Fatalf("the send of what the dry run showed: %v (digest %q, dry run %q)", err, seen, dry.GitHub.Digest)
	}
	c := queuedCreates(t, st)
	if len(c) != 1 {
		t.Fatalf("creates %+v", c)
	}
	ia, ia1, ib := strings.Index(c[0].Body, "子A"), strings.Index(c[0].Body, "孫A1"), strings.Index(c[0].Body, "子B")
	if ia < 0 || ia1 < ia || ib < ia1 {
		t.Errorf("the body's checklist is not in the dry run's order:\n%s", c[0].Body)
	}
}

// A subtask that may be in Asana: the dry run refuses the send as the send does (it does not
// let an agent use its dry run up on a send that will be refused).
func TestGitHubDryRunRefusesASubtaskMaybeInAsana(t *testing.T) {
	ctx := context.Background()
	st, d, _ := deskToGitHub(t, false, desk.ByCLIAgent)
	root := newDeskTaskIn(t, st, desk.NewTask{Name: "親"})
	sub := newDeskTaskIn(t, st, desk.NewTask{ParentGID: root, Name: "子"})
	db, err := sql.Open("sqlite", st.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, since, target)
		VALUES('sent', 'desk', ?, 'asana', '', 'maybe', ?, '{"project":"p1"}')`, sub, ghNow.Add(-time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		_, err := d.SendTo(ctx, app.SendInput{From: root, To: gid.PlaceGitHub, Subtasks: true, DryRun: dryRun,
			Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil)
		if !errors.Is(err, readmodel.ErrDeskMaybeInAsana) {
			t.Errorf("dry run %v: %v", dryRun, err)
		}
	}
	if c := queuedCreates(t, st); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
}

// changingStore is the store with another process changing the desk task right before the
// send is queued (after the dry run was checked).
type changingStore struct {
	*store.Store
	before func()
}

func (c changingStore) QueueGitHubSend(ctx context.Context, in readmodel.GitHubSend, now time.Time) (readmodel.DeskSendResult, error) {
	c.before()
	return c.Store.QueueGitHubSend(ctx, in, now)
}

// The notes changed by another process between the agent's check of its dry run and the
// queueing: the send is refused (compared in the transaction that queues it), nothing is
// queued, rather than sending what the user was not shown.
func TestGitHubConfirmedSendSeesAChangeMeanwhile(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByCLIAgent)
	in := app.SendInput{From: g, To: gid.PlaceGitHub, Subtasks: true, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}
	dry, err := d.SendTo(ctx, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RememberGitHubDryRun(ctx, g, dry.GitHub); err != nil {
		t.Fatal(err)
	}
	confirm, err := d.TakeGitHubDryRun(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	gh := *d.GitHub
	gh.Store = changingStore{Store: st, before: func() {
		notes := "見せていない中身"
		if _, err := st.DeskUpdateTask(ctx, g, desk.TaskChanges{NotesMD: &notes}, desk.ByTUI, ghNow, nil); err != nil {
			t.Error(err)
		}
	}}
	d.GitHub = &gh
	in.DryRun, in.Confirm = false, confirm
	if _, err := d.SendTo(ctx, in, nil); !errors.Is(err, app.ErrGitHubDryRunFirst) {
		t.Fatalf("sent what was changed meanwhile: %v", err)
	}
	if c := queuedCreates(t, st); len(c) != 0 {
		t.Errorf("queued %+v", c)
	}
	if r, err := st.DeskTaskRecord(ctx, g); err != nil || r.SentTo != "" {
		t.Errorf("the task is taken: %+v %v", r, err)
	}
}

// A confirmed send is GitHub's: a send to Asana with one is refused.
func TestConfirmIsNotForAsana(t *testing.T) {
	ctx := context.Background()
	_, d, g := deskToGitHub(t, false, desk.ByCLIAgent)
	_, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceAsana, Target: app.DeskAsanaTarget{Project: "p"},
		Confirm: func(string) error { return nil }}, nil)
	if err == nil {
		t.Fatal("a confirmed send to Asana went on")
	}
}
