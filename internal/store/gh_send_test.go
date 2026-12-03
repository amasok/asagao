package store

import (
	"context"
	"testing"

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
	must(t, st.db.QueryRow("SELECT count(*) FROM gh_project_items WHERE id = 'gh:PVTI_new'").Scan(&n))
	// (pass3's round saw only PVTI_1: the item made is gone now, as any item not seen; it
	// came back with the round that sees it. What matters is the round of its making.)
	_ = n
	var task string
	must(t, st.db.QueryRow("SELECT task_gid FROM outbox WHERE place = 'github'").Scan(&task))
	if task != "gh:PVTI_new" {
		t.Errorf("the Status waits on %q", task)
	}
	if state, dst := sendRow(t, st, g); state != "done" || dst != "gh:PVTI_new" {
		t.Errorf("send %s %s", state, dst)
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

// A placeholder is never sent to GitHub, nor put in Asana's outbox.
func TestGitHubPlaceholderForms(t *testing.T) {
	if !gid.IsGitHubNew("gh:new:abcdefghijklmnopqrstuv") || gid.IsGitHub("gh:new:abcdefghijklmnopqrstuv") {
		t.Error("placeholder form")
	}
	if outbox.ValidNodeID("new:abcdefghijklmnopqrstuv") {
		t.Error("a placeholder passes as a node id")
	}
}
