package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #326 (openspec/changes/archive/2026-12-23-tui-verbs design-4.md 3 章): "no reply needed".

func TestDeskWaiveReply(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	at := func(m int) time.Time { return testNow.Add(time.Duration(m) * time.Minute) }
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, at(1))
	must(t, err)
	a := wantAwaiting(t, s, g, true, "an agent asked")
	if a.Comment != c || a.Comments != 1 || a.ChangedAt == "" {
		t.Fatalf("awaiting = %+v, want comment %s of 1", a, c)
	}
	var rows int
	countRows := func() int {
		t.Helper()
		var n int
		must(t, s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_activity").Scan(&n))
		return n
	}
	rows = countRows()
	rev, err := s.DeskRev(ctx)
	must(t, err)

	// Only the user in the TUI may.
	for _, by := range []string{agentBy, desk.ByCLIAgent, desk.ByCLI, desk.BySystem, "mcp:tui"} {
		if _, _, err := s.DeskWaiveReply(ctx, a, true, by, at(2)); !errors.Is(err, desk.ErrOnlyTUI) {
			t.Errorf("waive by %q = %v, want ErrOnlyTUI", by, err)
		}
	}
	wantAwaiting(t, s, g, true, "nobody else waived it")

	w, changed, err := s.DeskWaiveReply(ctx, a, true, desk.ByTUI, at(2))
	must(t, err)
	if changed || w.WaivedAt == "" {
		t.Fatalf("waived = %+v, changed %v", w, changed)
	}
	wantAwaiting(t, s, g, false, "waived")
	if n := countRows(); n != rows {
		t.Errorf("%d activity rows, want %d: nothing was said", n, rows)
	}
	if r, err := s.DeskRev(ctx); err != nil || r == rev {
		t.Errorf("rev = %d, %v, want it raised", r, err)
	}

	// Said again: it does need one.
	w, changed, err = s.DeskWaiveReply(ctx, w, false, desk.ByTUI, at(3))
	if must(t, err); changed || w.WaivedAt != "" {
		t.Fatalf("back = %+v, changed %v", w, changed)
	}
	wantAwaiting(t, s, g, true, "taken back")

	// Another comment of the agent's asks again, whatever was said of the one before.
	_, _, err = s.DeskWaiveReply(ctx, w, true, desk.ByTUI, at(4))
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "もう 1 つ", agentBy, at(5))
	must(t, err)
	b := wantAwaiting(t, s, g, true, "the agent wrote again")
	// The one shown before is not the last any more: nothing is written.
	if _, changed, err = s.DeskWaiveReply(ctx, w, false, desk.ByTUI, at(6)); err != nil || !changed {
		t.Errorf("waive of an old one: changed %v, %v", changed, err)
	}
	if b.Comment == c {
		t.Error("the awaiting comment is still the old one")
	}
}

// The agent wrote, or edited its comment, after the user's screen read it: the mark is not
// put on what the user did not see.
func TestDeskWaiveReplyChangedUnder(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	at := func(m int) time.Time { return testNow.Add(time.Duration(m) * time.Minute) }
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	c, err := s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, at(1))
	must(t, err)
	shown := wantAwaiting(t, s, g, true, "asked")

	must(t, s.DeskEditComment(ctx, c, "本番を消してよいですか？", agentBy, at(2)))
	if _, changed, err := s.DeskWaiveReply(ctx, shown, true, desk.ByTUI, at(3)); err != nil || !changed {
		t.Fatalf("edited under: changed %v, %v", changed, err)
	}
	shown = wantAwaiting(t, s, g, true, "edited")

	// An edit clears the mark, by the plain edit and by the one with a confirm token.
	for i, edit := range []func(string) error{
		func(md string) error { return s.DeskEditComment(ctx, c, md, agentBy, at(10)) },
		func(md string) error { return s.DeskEditCommentExpect(ctx, c, md, agentBy, nil, at(11)) },
	} {
		if _, changed, err := s.DeskWaiveReply(ctx, shown, true, desk.ByTUI, at(5)); err != nil || changed {
			t.Fatalf("%d: waive: changed %v, %v", i, changed, err)
		}
		wantAwaiting(t, s, g, false, "waived")
		must(t, edit("直した質問です"))
		shown = wantAwaiting(t, s, g, true, "edited after the waive")
	}

	_, err = s.DeskAddComment(ctx, g, "次の質問", agentBy, at(20))
	must(t, err)
	if _, changed, err := s.DeskWaiveReply(ctx, shown, true, desk.ByTUI, at(21)); err != nil || !changed {
		t.Fatalf("written under: changed %v, %v", changed, err)
	}
	// The user's answer: no agent's comment is last, so there is nothing to waive.
	last := wantAwaiting(t, s, g, true, "written")
	_, err = s.DeskAddComment(ctx, g, "はい", desk.ByTUI, at(22))
	must(t, err)
	if _, changed, err := s.DeskWaiveReply(ctx, last, true, desk.ByTUI, at(23)); err != nil || !changed {
		t.Fatalf("answered: changed %v, %v", changed, err)
	}
}

// Deleted and put back (the backup's JSON line in between), the comment keeps its mark.
func TestDeskWaiveReplyRestored(t *testing.T) {
	ctx := context.Background()
	s := openDeskStore(t)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, testNow.Add(time.Minute))
	must(t, err)
	_, _, err = s.DeskWaiveReply(ctx, wantAwaiting(t, s, g, true, "asked"), true, desk.ByTUI, testNow.Add(2*time.Minute))
	must(t, err)
	rows, err := s.DeskDeleteTask(ctx, g, desk.ByTUI, testNow, nil)
	must(t, err)
	b, err := json.Marshal(rows)
	must(t, err)
	var back readmodel.DeskRows
	must(t, json.Unmarshal(b, &back))
	_, err = s.DeskRestore(ctx, back, desk.ByTUI, testNow)
	must(t, err)
	wantAwaiting(t, s, g, false, "put back")
	var kept string
	must(t, s.db.QueryRowContext(ctx, "SELECT reply_waived_at FROM desk_comments WHERE task_gid = ?", g).Scan(&kept))
	if kept == "" {
		t.Error("the mark was not put back")
	}
}

// A store of the version before gets the column, empty: its questions still wait.
func TestMigrateReplyWaivedAt(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s := openNew(t, path)
	g, err := s.DeskCreateTask(ctx, desk.NewTask{Name: "調べる"}, desk.ByTUI, testNow)
	must(t, err)
	_, err = s.DeskAddComment(ctx, g, "どちらにしますか？", agentBy, testNow.Add(time.Minute))
	must(t, err)
	rollbackTo(t, s.db, 47)
	must(t, s.Close())
	s, err = Open(ctx, path)
	must(t, err)
	defer s.Close()
	a := wantAwaiting(t, s, g, true, "from the version before")
	if _, changed, err := s.DeskWaiveReply(ctx, a, true, desk.ByTUI, testNow.Add(time.Hour)); err != nil || changed {
		t.Fatalf("waive after the migration: changed %v, %v", changed, err)
	}
	wantAwaiting(t, s, g, false, "waived")
}
