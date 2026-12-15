package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// Attack tests of linking pull requests to desk tasks (Issue #263 段 1, design 8 章 3).

// racer is the store as PullLinkWriter, running before once just before SetPullLink writes
// (what another process does between the check and the write).
type racer struct {
	app.PullLinkWriter
	before func()
}

func (r *racer) SetPullLink(ctx context.Context, w readmodel.ManualLink, now time.Time) error {
	if r.before != nil {
		f := r.before
		r.before = nil
		f()
	}
	return r.PullLinkWriter.SetPullLink(ctx, w, now)
}

func plainNotes(md string) (string, string) { return "<body>" + md + "</body>", md }

func plainComment(md, _ string) (string, string, error) { h, p := plainNotes(md); return h, p, nil }

// sendDeskTo sends desk task g to Asana p1/s1; when done, the create is made as real.
func sendDeskTo(t *testing.T, st *store.Store, g, real string, done bool) {
	t.Helper()
	ctx := context.Background()
	res, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: g, Target: readmodel.DeskSendTarget{Project: "p1", Section: "s1"},
		IncludeSubtasks: true, TaskNotes: plainNotes, Comment: plainComment}, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	if !done {
		return
	}
	ops, err := st.ListOps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if op.TaskGID == res.TaskGID && op.Kind == outbox.KindCreateTask {
			if err := st.CompleteCreate(ctx, op.ID, res.TaskGID, real, nil); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no create of %s", res.TaskGID)
}

func linkEnv(t *testing.T) (*deskEnv, string, readmodel.PullSpec) {
	t.Helper()
	e := newDeskEnv(t)
	g, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{Name: "PR を結ぶ"}, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	pr := readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_1", Repo: "amasok/asagao", Number: 1, State: "open", UpdatedAt: ghNow},
		Refs: []readmodel.PullRef{{TaskGID: "1999999999999999"}}} // (kept only when something refers to it)
	if _, err := e.st.SaveGitHub(e.ctx, 0, readmodel.GitHubSave{Pulls: []readmodel.PulledPR{pr}}, ghNow); err != nil {
		t.Fatal(err)
	}
	return e, g, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}
}

func linkedAnywhere(t *testing.T, st *store.Store, tasks ...string) {
	t.Helper()
	for _, g := range tasks {
		if ok, err := st.PullLinked(context.Background(), "gh:PR_1", g); err != nil || ok {
			t.Errorf("gh:PR_1 is linked to %s (%v, %v)", g, ok, err)
		}
	}
}

// 8 章 3: the task is put in Asana (DeskSendTask, then the create made) after the check and
// before the write: Link says it was put in Asana, as which task, and writes nothing; and
// the same for being sent, and for being sent to GitHub.
func TestAttackManualLinkSentBetweenCheckAndWrite(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(e *deskEnv, g string)
		want error
		in   string
		not  string
	}{
		{"put in Asana", func(e *deskEnv, g string) { sendDeskTo(t, e.st, g, "1209876543210", true) }, app.ErrLinkDeskSent, "1209876543210", "local:"},
		{"being put in Asana", func(e *deskEnv, g string) { sendDeskTo(t, e.st, g, "", false) }, app.ErrLinkDeskSending, "", "local:"},
		{"on GitHub", func(e *deskEnv, g string) {
			e.sql(`INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state) VALUES('sent', 'desk', ?, 'github', 'gh:PVTI_x', 'done')`, g)
		}, app.ErrLinkDeskOnGitHub, "", "PVTI"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, g, spec := linkEnv(t)
			m := &app.ManualLinks{Store: &racer{PullLinkWriter: e.st, before: func() { c.do(e, g) }}, By: "mcp:x", Clock: func() time.Time { return ghNow }}
			_, err := m.Link(e.ctx, g, spec)
			if !errors.Is(err, c.want) {
				t.Fatalf("Link: %v", err)
			}
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				msg := i18n.Message(l, err)
				if !strings.Contains(msg, c.in) || (c.not != "" && strings.Contains(msg, c.not)) {
					t.Errorf("%v: %q", l, msg)
				}
			}
			linkedAnywhere(t, e.st, g, "1209876543210")
			if pulls, _ := e.st.TaskPulls(e.ctx, []string{g, "1209876543210"}); len(pulls) != 0 {
				t.Errorf("shown %v", pulls)
			}
		})
	}
}

// The same race for an unlink: a link made before stays, moved to the Asana task, and the
// unlink says the task was put in Asana; it is not taken for done.
func TestAttackManualUnlinkSentBetweenCheckAndWrite(t *testing.T) {
	e, g, spec := linkEnv(t)
	m := &app.ManualLinks{Store: e.st, By: "mcp:x", Clock: func() time.Time { return ghNow }}
	if _, err := m.Link(e.ctx, g, spec); err != nil {
		t.Fatal(err)
	}
	m.Store = &racer{PullLinkWriter: e.st, before: func() { sendDeskTo(t, e.st, g, "777", true) }}
	if _, err := m.Unlink(e.ctx, g, spec); !errors.Is(err, app.ErrLinkDeskSent) {
		t.Fatalf("Unlink: %v", err)
	}
	if ok, _ := e.st.PullLinked(e.ctx, "gh:PR_1", "777"); !ok {
		t.Error("the link did not move to the Asana task")
	}
	if pulls, _ := e.st.TaskPulls(e.ctx, []string{"777"}); len(pulls["777"]) != 1 {
		t.Errorf("777 shows %v", pulls)
	}
	// and now the desk gid is refused at the check
	if _, err := m.Link(e.ctx, g, spec); !errors.Is(err, app.ErrLinkDeskSent) {
		t.Errorf("after: %v", err)
	}
}

// 8 章 4: gone (deleted), maybe in Asana, a desk gid that is not one, and an agent's too
// long gid, against the real store.
func TestAttackManualLinkDeskBoundaries(t *testing.T) {
	e, g, spec := linkEnv(t)
	m := &app.ManualLinks{Store: e.st, By: "mcp:x", Clock: func() time.Time { return ghNow }}
	for _, task := range []string{"desk:ffffffffffffffff", "desk:" + strings.Repeat("a", 200), "desk:", "local:abc", "gh:PVTI_x"} {
		if _, err := m.Link(e.ctx, task, spec); !errors.Is(err, app.ErrLinkTask) {
			t.Errorf("%q: %v", task, err)
		}
	}
	// deleted
	if _, err := e.st.DeskDeleteTask(e.ctx, g, desk.ByTUI, ghNow, func(readmodel.DeskRows) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Link(e.ctx, g, spec); !errors.Is(err, app.ErrLinkTask) {
		t.Errorf("deleted: %v", err)
	}
	if _, err := m.Unlink(e.ctx, g, spec); !errors.Is(err, app.ErrLinkTask) {
		t.Errorf("unlink of a deleted one: %v", err)
	}
	linkedAnywhere(t, e.st, g)

	// maybe in Asana: linkable
	e, g, spec = linkEnv(t)
	m = &app.ManualLinks{Store: e.st, By: "mcp:x", Clock: func() time.Time { return ghNow }}
	sendDeskTo(t, e.st, g, "", false)
	e.sql("DELETE FROM outbox")
	if n, err := e.st.SettleDeskSends(e.ctx, ghNow.Add(time.Hour)); err != nil || n == 0 {
		t.Fatalf("settle: %d %v", n, err)
	}
	if _, err := m.Link(e.ctx, g, spec); err != nil {
		t.Fatalf("maybe in Asana: %v", err)
	}
	if ok, _ := e.st.PullLinked(e.ctx, "gh:PR_1", g); !ok {
		t.Error("not linked")
	}
}

// The limit of 20 by hand is counted on each desk gid (the parent's and a subtask's apart).
func TestAttackManualLinkDeskLimit(t *testing.T) {
	e, g, _ := linkEnv(t)
	sub, err := e.st.DeskCreateTask(e.ctx, desk.NewTask{ParentGID: g, Name: "子"}, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	m := &app.ManualLinks{Store: e.st, By: "mcp:x", Clock: func() time.Time { return ghNow }}
	var prs []readmodel.PulledPR
	for i := 1; i <= app.MaxManualPulls+1; i++ {
		prs = append(prs, readmodel.PulledPR{Pull: ghmodel.Pull{ID: "PR_L" + string(rune('A'+i)), Repo: "amasok/asagao", Number: 100 + i, State: "open", UpdatedAt: ghNow},
			Refs: []readmodel.PullRef{{TaskGID: "1999999999999999"}}})
	}
	if _, err := e.st.SaveGitHub(e.ctx, 0, readmodel.GitHubSave{Pulls: prs}, ghNow); err != nil {
		t.Fatal(err)
	}
	for _, task := range []string{g, sub} {
		for i, pr := range prs {
			_, err := m.Link(e.ctx, task, readmodel.PullSpec{Repo: "amasok/asagao", Number: pr.Pull.Number})
			if i < app.MaxManualPulls && err != nil {
				t.Fatalf("%s #%d: %v", task, i, err)
			}
			if i == app.MaxManualPulls && !errors.Is(err, readmodel.ErrPullLinkLimit) {
				t.Fatalf("%s the %dth: %v", task, i+1, err)
			}
		}
	}
}

// 8 章 7: the dry run of a send to GitHub counts the pull requests linked to the task and
// its subtasks (a pull request once), says so (none: nothing); the send keeps the rows and
// shows them nowhere, and linking is refused after it.
func TestAttackGitHubPreviewPullsNotCarried(t *testing.T) {
	ctx := context.Background()
	st, d, g := deskToGitHub(t, false, desk.ByTUI) // g has one subtask
	sub, err := st.DeskCreateTask(ctx, desk.NewTask{ParentGID: g, Name: "もう一つの子"}, desk.ByTUI, ghNow)
	if err != nil {
		t.Fatal(err)
	}
	link := func(pull, task string, remove bool) {
		t.Helper()
		if err := st.SetPullLink(ctx, readmodel.ManualLink{Pull: pull, Task: task, Actor: "tui", Remove: remove}, ghNow); err != nil {
			t.Fatal(err)
		}
	}
	dry := func() *app.GitHubSendPreview {
		t.Helper()
		out, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, DryRun: true, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil)
		if err != nil || out.GitHub == nil {
			t.Fatalf("dry run %v", err)
		}
		return out.GitHub
	}
	if pv := dry(); pv.PullsNotCarried != 0 || pv.PullsNote(i18n.Ja) != "" || pv.PullsNote(i18n.En) != "" {
		t.Fatalf("none linked: %+v", pv)
	}
	link("gh:PR_1", g, false)
	link("gh:PR_1", sub, false)
	link("gh:PR_2", sub, false)
	link("gh:PR_3", sub, false)
	link("gh:PR_3", sub, true)
	link("gh:PR_4", "1204567890123456", false) // an Asana task's
	pv := dry()
	if pv.PullsNotCarried != 2 || !strings.Contains(pv.PullsNote(i18n.Ja), "PR 2 件") || !strings.Contains(pv.PullsNote(i18n.En), "2 linked pull requests") {
		t.Fatalf("two linked: %d %q", pv.PullsNotCarried, pv.PullsNote(i18n.En))
	}
	digest := pv.Digest
	link("gh:PR_5", g, false)
	if pv := dry(); pv.PullsNotCarried != 3 || pv.Digest != digest {
		t.Errorf("three, and the digest (what is sent) the same: %d, %v", pv.PullsNotCarried, pv.Digest == digest)
	}

	// The send itself: drafts are queued, the rows are kept, and once it is made they are not
	// shown.
	if _, err := d.SendTo(ctx, app.SendInput{From: g, To: gid.PlaceGitHub, Target: app.DeskGitHubTarget{Project: "amasok/1"}}, nil); err != nil {
		t.Fatal(err)
	}
	ops, _ := st.PendingGitHubOps(ctx)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			if err := st.GitHubCreateMade(ctx, op.ID, ghmodel.Made{ID: "PVTI_new"}, ghNow); err != nil {
				t.Fatal(err)
			}
		}
	}
	if pulls, _ := st.TaskPulls(ctx, []string{g, sub}); len(pulls) != 0 {
		t.Errorf("shown after the send: %v", pulls)
	}
	if ok, _ := st.PullLinked(ctx, "gh:PR_1", g); !ok {
		t.Error("the row went")
	}
	m := &app.ManualLinks{Store: st, By: "mcp:x", Clock: func() time.Time { return ghNow }}
	if _, err := m.Link(ctx, g, readmodel.PullSpec{Repo: "amasok/asagao", Number: 1}); !errors.Is(err, app.ErrLinkDeskOnGitHub) {
		t.Errorf("link after the send: %v", err)
	}
}
