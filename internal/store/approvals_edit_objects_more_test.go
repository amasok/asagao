package store

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4b (4b.4): the kinds the first tests leave, one each: changed, the entry sends the
// new value, the cache shows it, and the payload reads as its kind's.

func payloadOK(t *testing.T, op Op) {
	t.Helper()
	if err := outbox.CheckFields(op.Kind, op.Payload); err != nil {
		t.Errorf("[%d] payload %v: %v", op.ApprovalSeq, op.Payload, err)
	}
}

// A brief's title and text; an enum option's name; a time entry's minutes.
func TestEditBriefOptionTime(t *testing.T) {
	s := fieldsStore(t)
	_, err := s.db.Exec("INSERT INTO time_entries(gid, task_gid, duration_minutes, entered_on) VALUES('te1', 't1', 30, '2026-12-17')")
	must(t, err)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateProjectBriefLocal(ctx, "p1", BriefEdit{Title: "題", Text: "本文", HTMLText: "<body>本文</body>"}, testNow))
	opt, _, err := s.AddEnumOptionLocal(ctx, "cf1", "中", testNow)
	must(t, err)
	must(t, s.UpdateTimeEntryLocal(ctx, "te1", 40, "2026-12-17", testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}, {3}}))
	sealed(t, s, testApprovalID)
	for _, c := range []struct {
		seq int
		set map[string]any
	}{
		{1, map[string]any{"title": "新しい題"}},
		{2, map[string]any{"name": "ふつう"}},
		{3, map[string]any{"duration_minutes": 50}},
	} {
		if _, err := editSet(s, c.seq, c.set); err != nil {
			t.Fatalf("[%d]: %v", c.seq, err)
		}
	}
	for q, want := range map[string]string{
		"SELECT brief_title FROM project_overviews WHERE project_gid = 'p1'": "新しい題",
		"SELECT duration_minutes FROM time_entries WHERE gid = 'te1'":        "50",
	} {
		if got := cacheStr(t, s, q); got != want {
			t.Errorf("%s = %q, want %q", q, got, want)
		}
	}
	if got := cacheStr(t, s, "SELECT enum_options FROM custom_fields WHERE gid = 'cf1'"); !strings.Contains(got, `"name":"ふつう"`) || strings.Contains(got, `"name":"中"`) {
		t.Errorf("options = %s (%s)", got, opt)
	}
	for seq, want := range map[int][2]any{1: {"title", "新しい題"}, 2: {"name", "ふつう"}, 3: {"duration_minutes", float64(50)}} {
		op := entryOf(t, s, seq)
		if op.Payload[want[0].(string)] != want[1] {
			t.Errorf("[%d] payload = %v", seq, op.Payload)
		}
		payloadOK(t, op)
	}
	// (the brief's text, not changed, is still sent as it was)
	if op := entryOf(t, s, 1); op.Payload["text"] != "本文" {
		t.Errorf("[1] = %v", op.Payload)
	}
}

// s1 moved after s2 is moved before it instead: the other position goes; a section
// created after s1 is put at the end (its position removed).
func TestEditSectionPositions(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.MoveSectionLocal(ctx, "s1", "", "s2", testNow))
	made, err := s.CreateSectionLocal(ctx, "p1", "作る", "", "s1", testNow)
	must(t, err)
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}, {2}}))
	sealed(t, s, testApprovalID)
	if _, err := editSet(s, 1, map[string]any{"before": "s2"}); err != nil {
		t.Fatal(err)
	}
	if op := entryOf(t, s, 1); op.Payload["before"] != "s2" || op.Payload["after"] != nil {
		t.Errorf("[1] = %v", op.Payload)
	} else {
		payloadOK(t, op)
	}
	pos := func(g string) string {
		return cacheStr(t, s, "SELECT position FROM sections WHERE gid = ?", g)
	}
	if !(pos("s1") < pos("s2")) {
		t.Errorf("s1 at %s, s2 at %s", pos("s1"), pos("s2"))
	}
	if _, err := editSet(s, 1, map[string]any{"before": ""}); err == nil {
		t.Error("a move with no position taken")
	}
	if _, err := editSet(s, 2, nil, "after"); err != nil {
		t.Fatal(err)
	}
	if op := entryOf(t, s, 2); op.Payload["after"] != nil || op.Payload["before"] != nil {
		t.Errorf("[2] = %v", op.Payload)
	}
	if last := cacheStr(t, s, "SELECT gid FROM sections WHERE project_gid = 'p1' ORDER BY position DESC LIMIT 1"); last != made {
		t.Errorf("last section = %q, want %q", last, made)
	}
}

// L3: a start date put back (not sent) is not the one the due date is checked with.
func TestEditProjectDatesPutBack(t *testing.T) {
	s := fieldsStore(t)
	ctx := asBatch(testApprovalID, "理由")
	must(t, s.UpdateProjectLocal(ctx, "p1", map[string]any{"start_on": "2026-12-10", "due_on": "2026-12-31"}, testNow))
	must(t, s.FinishBatch(ctx, testApprovalID, [][]int{{1}}))
	sealed(t, s, testApprovalID)
	if _, err := editSet(s, 1, map[string]any{"due_on": "2026-12-05"}, "start_on"); err != nil {
		t.Fatalf("the start date removed is still checked: %v", err)
	}
	if got := cacheStr(t, s, "SELECT start_on || '/' || due_on FROM projects WHERE gid = 'p1'"); got != "/2026-12-05" {
		t.Errorf("project = %q", got)
	}
}

// A draft's title and body: the item shows the title, the body keeps its marker last.
func TestEditGitHubDraft(t *testing.T) {
	st := ghEditStore(t)
	g := deskTaskToSend(t, st)
	_, err := st.QueueGitHubSend(asQueue(apvA, "send_to_github"), readmodel.GitHubSend{TaskGID: g, Project: "gh:PVT_1",
		Viewer: "U_1", By: desk.ByTUI,
		Build: func(root readmodel.DeskTaskRow, _ []readmodel.DeskSubtask, marker string) (string, string, error) {
			body, err := outbox.GitHubBody(root.NotesMD, nil, "", marker)
			return root.Name, body, err
		}}, testNow)
	must(t, err)
	sealed(t, st, apvA)
	op := approvalOpsOf(t, st, apvA)[0]
	if op.Kind != outbox.KindGitHubCreateDraft {
		t.Fatalf("kind = %s", op.Kind)
	}
	marker := outbox.FieldStr(op, "marker")
	if _, err := editApv(st, apvA, op.ApprovalSeq, map[string]any{"title": "下書きの題", "body": "下書き"}); err != nil {
		t.Fatal(err)
	}
	op = approvalOpsOf(t, st, apvA)[0]
	if body := outbox.FieldStr(op, "body"); !strings.HasPrefix(body, "下書き") || !outbox.HasGitHubMarker(body, marker) {
		t.Errorf("body = %q", body)
	}
	payloadOK(t, op)
	if got := cacheStr(t, st, "SELECT title FROM gh_project_items WHERE id = ?", op.TaskGID); got != "下書きの題" {
		t.Errorf("item = %q", got)
	}
}
