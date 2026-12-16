package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #282: the tasks awaiting the user's reply (design 2 章・5.3).

var agentBy = desk.ByMCPClient("claude-code")

// awaitingOf is what DeskAwaitingReplies says of g (ok false: not awaiting), and checks
// that DeskAwaitingReplyOf says the same.
func awaitingOf(t *testing.T, s *Store, g string) (readmodel.AwaitingReply, bool) {
	t.Helper()
	ctx := context.Background()
	all, err := s.DeskAwaitingReplies(ctx)
	must(t, err)
	var got readmodel.AwaitingReply
	ok := false
	for _, a := range all {
		if a.TaskGID == g {
			got, ok = a, true
		}
	}
	one, ok1, err := s.DeskAwaitingReplyOf(ctx, g)
	must(t, err)
	if ok1 != ok || one != got {
		t.Fatalf("DeskAwaitingReplyOf(%s) = %+v %v, DeskAwaitingReplies has %+v %v", g, one, ok1, got, ok)
	}
	return got, ok
}

func wantAwaiting(t *testing.T, s *Store, g string, want bool, why string) readmodel.AwaitingReply {
	t.Helper()
	a, ok := awaitingOf(t, s, g)
	if ok != want {
		t.Fatalf("%s: awaiting(%s) = %v (%+v), want %v", why, g, ok, a, want)
	}
	return a
}

func execT(t *testing.T, s *Store, q string, args ...any) {
	t.Helper()
	if _, err := s.db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func TestDeskAwaitingReplyRule(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	at := func(m int) time.Time { return testNow.Add(time.Duration(m) * time.Minute) }
	wantAwaiting(t, s, g, false, "no comment")

	_, err = s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, at(1))
	must(t, err)
	a := wantAwaiting(t, s, g, true, "an agent asked")
	if a.By != agentBy || a.Text != "どちらにしますか？" || a.At == "" {
		t.Errorf("awaiting = %+v", a)
	}
	row, err := s.DeskTaskRecord(ctx, g)
	must(t, err)
	if row.ChangedBy != desk.ByTUI {
		t.Errorf("changed_by = %q, want the comment not to change it", row.ChangedBy)
	}

	_, err = s.DeskAddComment(ctx, g, "A で", desk.ByTUI, at(2))
	must(t, err)
	wantAwaiting(t, s, g, false, "the user replied")

	_, err = s.DeskAddComment(ctx, g, "了解、もう 1 つ", desk.ByCLIAgent, at(3))
	must(t, err)
	wantAwaiting(t, s, g, true, "an agent asked again")

	// Deleting the agent's last comment decides by the one before it (the user's).
	last, err := s.DeskAddComment(ctx, g, "追記", agentBy, at(4))
	must(t, err)
	_, err = s.DeskDeleteComment(ctx, last, agentBy, at(5), nil)
	must(t, err)
	wantAwaiting(t, s, g, true, "cli:agent's is the last again")

	// What is not counted: system, copied (source_by), and one written with the task.
	sys, err := s.DeskAddComment(ctx, g, "戻しました", desk.ByTUI, at(6))
	must(t, err)
	execT(t, s, "UPDATE desk_comments SET created_by = ? WHERE gid = ?", desk.BySystem, sys)
	wantAwaiting(t, s, g, true, "system is not counted")
	cp, err := s.DeskAddComment(ctx, g, "Asana の誰か: はい", desk.ByTUI, at(7))
	must(t, err)
	execT(t, s, "UPDATE desk_comments SET source_by = 'someone' WHERE gid = ?", cp)
	wantAwaiting(t, s, g, true, "a copied comment is not counted")

	// The same created_at: the newer rowid decides.
	h, err := s.DeskAddComment(ctx, g, "人", desk.ByTUI, at(8))
	must(t, err)
	ai, err := s.DeskAddComment(ctx, g, "AI", agentBy, at(8))
	must(t, err)
	wantAwaiting(t, s, g, true, "the same time: the later row (AI)")
	execT(t, s, "UPDATE desk_comments SET created_by = CASE gid WHEN ? THEN ? ELSE ? END WHERE gid IN (?, ?)", h, agentBy, desk.ByTUI, h, ai)
	wantAwaiting(t, s, g, false, "the same time: the later row (the user)")
}

// A comment written at the same time as its local-only task (a copy, or one put back)
// is not counted, even with source_by ” (design 2 章).
func TestDeskAwaitingReplyCopiedWithTask(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "写したもの"}, agentBy, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "Asana の発言", agentBy, testNow)
	must(t, err)
	wantAwaiting(t, s, g, false, "a comment at the task's created_at")
	_, err = s.DeskAddComment(ctx, g, "あとの発言", agentBy, testNow.Add(time.Second))
	must(t, err)
	wantAwaiting(t, s, g, true, "a later agent's comment")
}

func TestDeskAwaitingReplyClosed(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	must(t, s.UpsertTasks(ctx, []model.Task{
		{GID: "1301", Name: "完了", Workspace: &model.Ref{GID: "w1"}, Completed: true},
		{GID: "1302", Name: "消す", Workspace: &model.Ref{GID: "w1"}},
	}))
	ask := func(g string) {
		t.Helper()
		_, err := s.DeskAddComment(ctx, g, "聞きます", agentBy, testNow.Add(time.Minute))
		must(t, err)
	}
	l, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "ローカル"}, desk.ByTUI, testNow)
	must(t, err)
	gone, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "消すローカル"}, desk.ByTUI, testNow)
	must(t, err)
	sent, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "上げたローカル"}, desk.ByTUI, testNow)
	must(t, err)
	for _, g := range []string{l, gone, sent, anchorGID, "1301", "1302"} {
		ask(g)
	}
	wantAwaiting(t, s, anchorGID, true, "an Asana task's thread")
	wantAwaiting(t, s, "1301", false, "a completed Asana task")

	done := true
	_, err = s.DeskUpdateTask(ctx, l, desk.TaskChanges{Completed: &done}, desk.ByTUI, testNow.Add(2*time.Minute), nil)
	must(t, err)
	wantAwaiting(t, s, l, false, "completed")
	undone := false
	_, err = s.DeskUpdateTask(ctx, l, desk.TaskChanges{Completed: &undone}, desk.ByTUI, testNow.Add(3*time.Minute), nil)
	must(t, err)
	wantAwaiting(t, s, l, true, "reopened")

	_, err = s.DeskDeleteTask(ctx, gone, desk.ByTUI, testNow.Add(2*time.Minute), nil)
	must(t, err)
	wantAwaiting(t, s, gone, false, "deleted")

	execT(t, s, `INSERT INTO item_links(kind, src_place, src_id, dst_place, dst_id, state, created_at, updated_at)
		VALUES('sent', 'desk', ?, 'asana', '9999', 'done', ?, ?)`, sent, deskTime(testNow), deskTime(testNow))
	wantAwaiting(t, s, sent, false, "sent to Asana")

	_, err = s.DeleteTaskLocal(ctx, "1302", testNow.Add(2*time.Minute))
	must(t, err)
	wantAwaiting(t, s, "1302", false, "its delete is queued")

	dropFromCache(t, s, anchorGID)
	wantAwaiting(t, s, anchorGID, false, "not in the cache")
}

// The order: the newest question first; and the summaries of anchored tasks carry it.
func TestDeskAwaitingRepliesOrder(t *testing.T) {
	ctx := context.Background()
	s := anchoredStore(t)
	l, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "ローカル"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, anchorGID, "スレッドで聞く", agentBy, testNow.Add(time.Minute))
	must(t, err)
	_, err = s.DeskAddComment(ctx, l, "ローカルで聞く", desk.ByCLIAgent, testNow.Add(2*time.Minute))
	must(t, err)
	all, err := s.DeskAwaitingReplies(ctx)
	must(t, err)
	if len(all) != 2 || all[0].TaskGID != l || all[1].TaskGID != anchorGID || all[0].By != desk.ByCLIAgent {
		t.Fatalf("awaiting = %+v, want the local one then the thread", all)
	}
	sums, err := s.DeskAnchorSummaries(ctx)
	must(t, err)
	if len(sums) != 1 || !sums[0].AwaitingReply || sums[0].AwaitingAt != all[1].At {
		t.Errorf("summaries = %+v, want the thread awaiting since %s", sums, all[1].At)
	}
}

// Who an awaiting comment counts as is cut to a line of 64 characters (design 5.1).
func TestDeskAwaitingReplyByCut(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "長い名前"}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskAddComment(ctx, g, "聞く", agentBy, testNow.Add(time.Minute))
	must(t, err)
	execT(t, s, "UPDATE desk_comments SET created_by = ? WHERE gid = ?", "mcp:a\x1b[31mb\nc"+strings.Repeat("x", 100), c)
	a := wantAwaiting(t, s, g, true, "a long name")
	if n := len([]rune(a.By)); n != awaitingByMax || strings.ContainsAny(a.By, "\x1b\n") || !strings.HasPrefix(a.By, "mcp:a") {
		t.Errorf("by = %q (%d)", a.By, n)
	}
}

// A thread comment sent to Asana counts as whoever sent it (design 2 章 数える書き手).
func TestDeskAwaitingReplySent(t *testing.T) {
	ctx := context.Background()
	send := func(t *testing.T, s *Store, c string, auto bool, by string) {
		t.Helper()
		_, err := s.DeskSendComment(ctx, readmodel.DeskCommentSend{GID: c, Text: "x", HTML: "<body>x</body>", Me: "me", Auto: auto},
			by, testNow.Add(2*time.Minute))
		must(t, err)
	}
	tx := func(t *testing.T, s *Store, f func(*sql.Tx) error) {
		t.Helper()
		x, err := s.db.BeginTx(ctx, nil)
		must(t, err)
		if err := f(x); err != nil {
			x.Rollback()
			t.Fatal(err)
		}
		must(t, x.Commit())
	}
	setup := func(t *testing.T) (*Store, string) {
		s := anchoredStore(t)
		c, err := s.DeskAddComment(ctx, anchorGID, "これで合っていますか？", agentBy, testNow.Add(time.Minute))
		must(t, err)
		wantAwaiting(t, s, anchorGID, true, "an agent asked in the thread")
		return s, c
	}
	at := deskTime(testNow.Add(3 * time.Minute))

	t.Run("the user checks and sends it", func(t *testing.T) {
		s, c := setup(t)
		send(t, s, c, false, desk.ByTUI)
		wantAwaiting(t, s, anchorGID, false, "sending")
		tx(t, s, func(x *sql.Tx) error { return returnSendTx(ctx, x, deskRef(c), at, "", at) })
		wantAwaiting(t, s, anchorGID, false, "maybe in Asana")
		tx(t, s, func(x *sql.Tx) error { return repointSendTx(ctx, x, deskRef(c), gid.PlaceAsana, "5001", at) })
		wantAwaiting(t, s, anchorGID, false, "done")
	})
	t.Run("the agent sends it by itself", func(t *testing.T) {
		s, c := setup(t)
		send(t, s, c, true, agentBy)
		a := wantAwaiting(t, s, anchorGID, true, "sending by the agent")
		if a.By != agentBy {
			t.Errorf("by = %q", a.By)
		}
		tx(t, s, func(x *sql.Tx) error { return repointSendTx(ctx, x, deskRef(c), gid.PlaceAsana, "5001", at) })
		wantAwaiting(t, s, anchorGID, true, "done by the agent")
	})
	t.Run("the send comes back", func(t *testing.T) {
		s, c := setup(t)
		send(t, s, c, false, desk.ByCLI)
		wantAwaiting(t, s, anchorGID, false, "sending")
		tx(t, s, func(x *sql.Tx) error { return returnSendTx(ctx, x, deskRef(c), "", "", at) })
		a := wantAwaiting(t, s, anchorGID, true, "returned: its writer again")
		if a.By != agentBy || a.At != deskTime(testNow.Add(time.Minute)) {
			t.Errorf("awaiting = %+v, want by its writer at when it was written", a)
		}
	})
}

// CountsForReply (Go) and the SQL of DeskAwaitingReplies say the same (design 2 章).
func TestCountsForReplyMatchesSQL(t *testing.T) {
	ctx := context.Background()
	for i, c := range []struct {
		by, source string
		copied     bool
	}{
		{agentBy, "", false}, {agentBy, "someone", false}, {agentBy, "", true},
		{desk.BySystem, "", false}, {desk.ByCLIAgent, "", false}, {desk.ByMCP, "x", false},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s := openDeskStore(t)
			g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "表"}, desk.ByTUI, testNow)
			must(t, err)
			_, err = s.DeskAddComment(ctx, g, "人", desk.ByTUI, testNow.Add(time.Minute))
			must(t, err)
			cm, err := s.DeskAddComment(ctx, g, "表の発言", desk.ByTUI, testNow.Add(2*time.Minute))
			must(t, err)
			created := deskTime(testNow.Add(2 * time.Minute))
			if c.copied {
				created = deskTime(testNow)
			}
			execT(t, s, "UPDATE desk_comments SET created_by = ?, source_by = ?, created_at = ? WHERE gid = ?", c.by, c.source, created, cm)
			want := desk.CountsForReply(c.by, c.source, c.copied) && desk.AwaitsReply(c.by)
			wantAwaiting(t, s, g, want, fmt.Sprintf("%+v", c))
		})
	}
}

// The read follows the index: one search of desk_comments per candidate, no scan
// (design 5.3; not timed).
func TestDeskAwaitingRepliesPlan(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	tx, err := s.db.BeginTx(ctx, nil)
	must(t, err)
	for i := range 2000 {
		g := fmt.Sprintf("desk:t%05d", i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO desk_tasks(gid, name, created_at, changed_at) VALUES(?, 'x', '2026-01-01', '2026-01-01')`, g); err != nil {
			t.Fatal(err)
		}
		for j := range 10 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO desk_comments(gid, task_gid, text_md, created_at, created_by) VALUES(?, ?, 'x', ?, ?)`,
				fmt.Sprintf("desk:c%05d-%d", i, j), g, fmt.Sprintf("2026-02-%02d", j+1), agentBy); err != nil {
				t.Fatal(err)
			}
		}
	}
	must(t, tx.Commit())
	execT(t, s, "ANALYZE")
	all, err := s.DeskAwaitingReplies(ctx)
	must(t, err)
	if len(all) != 2000 {
		t.Fatalf("awaiting = %d, want 2000", len(all))
	}
	rows, err := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+awaitingQuery(false), anchorKindTask, desk.BySystem, anchorLastTextMax)
	must(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		must(t, rows.Scan(&id, &parent, &unused, &detail))
		plan = append(plan, detail)
	}
	text := strings.Join(plan, "\n")
	if !strings.Contains(text, "desk_comments_task") {
		t.Errorf("plan does not search desk_comments_task:\n%s", text)
	}
	for _, p := range plan {
		if p == "SCAN c" || strings.HasPrefix(p, "SCAN c ") || strings.Contains(p, "SCAN desk_comments") {
			t.Errorf("plan scans desk_comments: %q\n%s", p, text)
		}
	}
}
