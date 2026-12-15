package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// sendToGitHub queues desk task g's send to PVT_1 (an issue of repo when set).
func sendToGitHub(t *testing.T, st *Store, g, repo string) readmodel.DeskSendResult {
	t.Helper()
	res, err := st.QueueGitHubSend(context.Background(), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1", Repo: repo,
		Viewer: "U_1", By: desk.ByTUI,
		Fields: []readmodel.GitHubFieldWrite{{Field: "F_status", FieldName: "Status", Type: outbox.FieldSingleSelect, Value: "O_done", Display: "Done"}},
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, testNow)
	must(t, err)
	return res
}

func deskTaskToSend(t *testing.T, st *Store) string {
	t.Helper()
	g, err := st.DeskCreateTask(context.Background(), desk.NewTask{Name: "送る", NotesMD: "メモ"}, desk.ByTUI, testNow)
	must(t, err)
	return g
}

// sendRow is the state of desk task g's send, and where it points.
func sendRow(t *testing.T, st *Store, g string) (state, dst string) {
	t.Helper()
	must(t, st.db.QueryRow("SELECT state, dst_id FROM item_links WHERE kind = 'sent' AND src_id = ?", g).Scan(&state, &dst))
	return state, dst
}

// The placeholder of an item being made stays through a round of the project fetched to
// its end; the item made in its place stays too.
func TestGitHubPlaceholderKeptByRound(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	res := sendToGitHub(t, st, g, "")
	w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
	w.Pass = "pass2"
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}})
	var n int
	must(t, st.db.QueryRow("SELECT count(*) FROM gh_project_items WHERE id = ?", res.TaskGID).Scan(&n))
	if n != 1 {
		t.Fatal("the placeholder went with the round")
	}
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	var create Op
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			create = op
		}
	}
	must(t, st.GitHubCreateMade(ctx, create.ID, ghmodel.Made{ID: "PVTI_new"}, testNow))
	w.Pass = "pass3"
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}})
	// pass3's round saw only PVTI_1, as the real GitHub lists a new item a little later: the
	// item made just now stays.
	must(t, st.db.QueryRow("SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_new'").Scan(&n))
	if n != 1 {
		t.Error("a round right after the send dropped the item it made")
	}
	var task string
	must(t, st.db.QueryRow("SELECT task_gid FROM outbox WHERE place = 'github'").Scan(&task))
	if task != "gh:PVTI_new" {
		t.Errorf("the Status waits on %q", task)
	}
	if state, dst := sendRow(t, st, g); state != "done" || dst != "gh:PVTI_new" {
		t.Errorf("send %s %s", state, dst)
	}
}

// An item a send made is kept by the rounds that do not see it for GitHubSentKeep only:
// a round that ends later drops it (deleted on GitHub) and forgets the record.
func TestGitHubMadeItemKeptForAWhile(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	sendToGitHub(t, st, g, "")
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			must(t, st.GitHubCreateMade(ctx, op.ID, ghmodel.Made{ID: "PVTI_new"}, testNow))
		}
	}
	round := func(pass string, at time.Time) int {
		w := projectWrite("amasok/1", "PVT_1", "PVTI_1")
		w.Project.CanUpdate = true
		w.Pass = pass
		_, err := st.SaveGitHub(ctx, 0, readmodel.GitHubSave{Projects: &readmodel.GitHubProjectsSave{
			Specs: []string{"amasok/1"}, Projects: []readmodel.GitHubProjectWrite{w}}}, at)
		must(t, err)
		return count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_new'")
	}
	if n := round("pass2", testNow.Add(GitHubSentKeep-time.Second)); n != 1 {
		t.Fatal("dropped within GitHubSentKeep of its making")
	}
	if n := round("pass3", testNow.Add(GitHubSentKeep)); n != 0 {
		t.Error("kept after GitHubSentKeep, though GitHub does not list it")
	}
	if n := count(t, st, "SELECT count(*) FROM gh_state WHERE key LIKE 'made:%'"); n != 0 {
		t.Errorf("%d records of the making left", n)
	}
	// The item the rounds saw stays.
	if n := count(t, st, "SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_1'"); n != 1 {
		t.Errorf("the item seen: %d", n)
	}
}

// A logout returns the desk tasks being sent: one sent without an answer maybe on GitHub
// (looked for when sent again), one never sent returned; the Asana entries stay.
func TestResetGitHubReturnsSends(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	sent, never := deskTaskToSend(t, st), deskTaskToSend(t, st)
	sendToGitHub(t, st, sent, "")
	sendToGitHub(t, st, never, "amasok/asagao")
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft {
			must(t, st.MarkGitHubOpVerify(ctx, op.ID, "lost"))
		}
	}
	must(t, st.ResetGitHub(ctx))
	if state, _ := sendRow(t, st, sent); state != "maybe" {
		t.Errorf("sent without an answer: %s", state)
	}
	if state, _ := sendRow(t, st, never); state != "returned" {
		t.Errorf("never sent: %s", state)
	}
	var n int
	must(t, st.db.QueryRow("SELECT count(*) FROM outbox").Scan(&n))
	if n != 0 {
		t.Errorf("%d entries left", n)
	}
	// Maybe on GitHub: not looked for in Asana.
	maybes, err := st.DeskMaybeSends(ctx)
	must(t, err)
	if len(maybes) != 0 {
		t.Errorf("Asana looks for %+v", maybes)
	}
}

// An add to the project dropped: the issue is made, so the desk task is a mark of it.
func TestDiscardAddToProjectMarksIssue(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	res := sendToGitHub(t, st, g, "amasok/asagao")
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	must(t, st.GitHubCreateMade(ctx, ops[0].ID, ghmodel.Made{ID: "I_7", Number: 7}, testNow))
	op, err := st.GetOp(ctx, ops[0].ID)
	must(t, err)
	if op.Kind != outbox.KindGitHubAddToProject || op.TaskGID != res.TaskGID {
		t.Fatalf("entry %+v", op)
	}
	must(t, st.DiscardOp(ctx, op.ID))
	if state, dst := sendRow(t, st, g); state != "done" || dst != "gh:I_7" {
		t.Errorf("send %s %s", state, dst)
	}
	var n int
	must(t, st.db.QueryRow("SELECT count(*) FROM outbox WHERE place = 'github'").Scan(&n))
	if n != 0 {
		t.Errorf("%d entries left (the Status waiting on the placeholder)", n)
	}
}

// maybeOnGitHub leaves desk task g maybe on GitHub: its draft (to PVT_1, or an issue of repo)
// sent without an answer, then dropped.
func maybeOnGitHub(t *testing.T, st *Store, g, repo string) {
	t.Helper()
	ctx := context.Background()
	sendToGitHub(t, st, g, repo)
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	for _, op := range ops {
		if op.Kind == outbox.KindGitHubCreateDraft || op.Kind == outbox.KindGitHubCreateIssue {
			must(t, st.MarkGitHubOpVerify(ctx, op.ID, "lost"))
			must(t, st.DiscardOp(ctx, op.ID))
		}
	}
	if state, _ := sendRow(t, st, g); state != "maybe" {
		t.Fatalf("send %s", state)
	}
}

// A draft refused for its project gone was not made: the desk task is returned, not maybe.
func TestGoneDraftIsReturned(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	g := deskTaskToSend(t, st)
	sendToGitHub(t, st, g, "")
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	ok, err := st.BeginGitHubCreate(ctx, ops[0].ID, testNow, testNow)
	must(t, err)
	if !ok {
		t.Fatal("not begun")
	}
	_, err = st.DiscardGitHubGoneOp(ctx, ops[0].ID, "github_item_gone", true, testNow)
	must(t, err)
	if state, _ := sendRow(t, st, g); state != "returned" {
		t.Errorf("send %s", state)
	}
}

// A task maybe on GitHub: refused in Asana as on GitHub; an issue may go to another
// project of its repository (looked for there); a draft whose project GitHub no longer
// has goes anywhere.
func TestMaybeOnGitHubWaysOut(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	w := projectWrite("amasok/2", "PVT_2")
	w.Project.CanUpdate = true
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "amasok/2"}, Projects: []readmodel.GitHubProjectWrite{w}})
	draft, issue := deskTaskToSend(t, st), deskTaskToSend(t, st)
	maybeOnGitHub(t, st, draft, "")
	maybeOnGitHub(t, st, issue, "amasok/asagao")

	_, err := st.DeskSendTask(ctx, readmodel.DeskSend{TaskGID: draft, Target: readmodel.DeskSendTarget{Project: "1"},
		TaskNotes: func(md string) (string, string) { return md, md }, Comment: func(md, _ string) (string, string, error) { return md, md, nil }},
		desk.ByTUI, testNow)
	if !errors.Is(err, readmodel.ErrDeskMaybeOnGitHub) {
		t.Errorf("to Asana: %v", err)
	}
	send := readmodel.GitHubSend{TaskGID: issue, Project: "gh:PVT_2", Repo: "amasok/asagao", Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody("", nil, "", marker)
			return root.Name, body, err
		}}
	_, err = st.QueueGitHubSend(ctx, send, testNow)
	must(t, err)
	ops, err := st.PendingGitHubOps(ctx)
	must(t, err)
	if len(ops) != 1 || !ops[0].Verify {
		t.Fatalf("ops %+v", ops)
	}
	if p, _ := outbox.PayloadOf[outbox.GitHubCreate](ops[0]); p.Project != "gh:PVT_2" {
		t.Errorf("issue %+v", p)
	}
	send.TaskGID, send.Repo = draft, ""
	if _, err := st.QueueGitHubSend(ctx, send, testNow); !errors.Is(err, readmodel.ErrDeskMaybeOnGitHub) {
		t.Errorf("a draft maybe in PVT_1 sent to PVT_2: %v", err)
	}
	saveProjects(t, st, 0, readmodel.GitHubProjectsSave{Specs: []string{"amasok/1", "amasok/2"},
		Projects: []readmodel.GitHubProjectWrite{{Spec: "amasok/1", Missing: "not_found"}}})
	_, err = st.QueueGitHubSend(ctx, send, testNow)
	must(t, err)
	if state, _ := sendRow(t, st, draft); state != "sending" {
		t.Errorf("draft %s", state)
	}
}

// A desk task put back from its backup keeps where it was sent: GitHub's send is GitHub's.
func TestRestoreKeepsGitHubSend(t *testing.T) {
	ctx := context.Background()
	st := openGH(t)
	projectWithStatus(t, st, "", testNow)
	maybe, sending := deskTaskToSend(t, st), deskTaskToSend(t, st)
	maybeOnGitHub(t, st, maybe, "")
	sendToGitHub(t, st, sending, "")
	rows, err := st.DeskExport(ctx)
	must(t, err)
	other := openGH(t)
	_, err = other.DeskRestore(ctx, readmodel.DeskRows{Tasks: rows.Tasks}, desk.ByTUI, testNow)
	must(t, err)
	for _, g := range []string{maybe, sending} {
		var place, state string
		must(t, other.db.QueryRow("SELECT dst_place, state FROM item_links WHERE kind = 'sent' AND src_id = ?", g).Scan(&place, &state))
		if place != "github" || state != "maybe" {
			t.Errorf("%s: %s %s", g, place, state)
		}
	}
}

// A placeholder is never sent to GitHub, nor put in Asana's outbox.
func TestGitHubPlaceholderForms(t *testing.T) {
	if !gid.IsGitHubNew("gh:new:abcdefghijklmnopqrstuv") || gid.IsGitHub("gh:new:abcdefghijklmnopqrstuv") {
		t.Error("placeholder form")
	}
	if outbox.ValidNodeID("new:abcdefghijklmnopqrstuv") {
		t.Error("a placeholder passes as a node id")
	}
}
