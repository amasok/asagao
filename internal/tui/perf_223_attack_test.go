package tui

import (
	"context"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #223, attacks: the level-at-a-time subtask read gives what one read per expanded
// task gave; the delayed detail read never reads a row the cursor left.

// oldWithSubtasks is withSubtasks as it was before #223: one read per expanded task.
func oldWithSubtasks(ctx context.Context, st *app.UseCases, rows []row, expanded map[string]bool, completed *bool) ([]row, error) {
	var out []row
	var add func(r row) error
	add = func(r row) error {
		out = append(out, r)
		if r.task == nil || !expanded[r.task.GID] || r.depth >= maxSubtaskDepth {
			return nil
		}
		subs, err := st.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ParentGID: r.task.GID, Completed: completed}})
		if err != nil {
			return err
		}
		for i := range subs {
			if err := add(row{task: &subs[i], depth: r.depth + 1}); err != nil {
				return err
			}
		}
		return nil
	}
	for _, r := range rows {
		if err := add(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func rowIDs(rs []row) []string {
	var out []string
	for _, r := range rs {
		id := r.header
		if r.task != nil {
			id = r.task.GID
		}
		out = append(out, id+"@"+string(rune('0'+r.depth)))
	}
	return out
}

func TestAttack223WithSubtasksSameAsPerParent(t *testing.T) {
	ctx := context.Background()
	st := fixtureStore(t)
	ref := &asana.Ref{GID: "w1"}
	sub := func(gid, parent, due string, done bool) asana.Task {
		return asana.Task{GID: gid, Name: gid, DueOn: due, Completed: done, Workspace: ref, Parent: &asana.Ref{GID: parent}}
	}
	ts := []asana.Task{
		sub("a1", "t1", "2026-12-03", false), sub("a2", "t1", "", false), sub("a3", "t1", "2026-12-01", true),
		sub("b1", "t2", "", false),
	}
	// A chain deeper than the limit under a1.
	prev := "a1"
	for i := 1; i <= maxSubtaskDepth+2; i++ {
		g := "d" + string(rune('0'+i))
		ts = append(ts, sub(g, prev, "", i%2 == 0))
		prev = g
	}
	if err := st.UpsertTasks(ctx, ts); err != nil {
		t.Fatal(err)
	}
	w := newDeskWriter(t, st, "mcp:x", time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC))
	dp := w.project("手元")
	dparent := w.task(desk.NewTask{ProjectGID: dp, Name: "手元の親"})
	dchild1 := w.task(desk.NewTask{ProjectGID: dp, Name: "手元の子1", ParentGID: dparent})
	w.task(desk.NewTask{ProjectGID: dp, Name: "手元の子2", ParentGID: dparent})
	w.task(desk.NewTask{ProjectGID: dp, Name: "手元の孫", ParentGID: dchild1})

	ua := onStore(st, Deps{}).App.WithDesk(desk.ByTUI, t.TempDir())
	testStores.Store(ua, st)
	top, err := ua.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: "p1"}})
	if err != nil {
		t.Fatal(err)
	}
	deskTop, err := ua.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: dp}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []row
	rows = append(rows, row{header: "見出し", key: "h"})
	for i := range top {
		rows = append(rows, row{task: &top[i]})
	}
	for i := range deskTop {
		rows = append(rows, row{task: &deskTop[i]})
	}
	rows = append(rows, row{header: "あと", key: "h2"})

	yes, no := true, false
	expandSets := map[string]map[string]bool{
		"none":      {},
		"t1 only":   {"t1": true},
		"deep":      {"t1": true, "a1": true, "d1": true, "d2": true, "d3": true, "d4": true, "d5": true, "d6": true, "d7": true},
		"desk":      {dparent: true, dchild1: true},
		"mixed":     {"t1": true, "t2": true, dparent: true, dchild1: true, "a1": true, "d1": true},
		"not shown": {"zzz": true, "a2": true},
	}
	for name, expanded := range expandSets {
		for cname, completed := range map[string]*bool{"all": nil, "open": &no, "done": &yes} {
			want, err := oldWithSubtasks(ctx, ua, rows, expanded, completed)
			if err != nil {
				t.Fatal(err)
			}
			got, err := withSubtasks(ctx, ua, rows, expanded, completed)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(rowIDs(got), rowIDs(want)) {
				t.Errorf("%s/%s: rows\n got %v\nwant %v", name, cname, rowIDs(got), rowIDs(want))
			}
		}
	}
	// The limit really bites: nothing deeper than maxSubtaskDepth.
	got, _ := withSubtasks(ctx, ua, rows, expandSets["deep"], nil)
	for _, r := range got {
		if r.depth > maxSubtaskDepth {
			t.Fatalf("row %s at depth %d; limit %d", r.task.GID, r.depth, maxSubtaskDepth)
		}
	}
}

// A read error is returned, not swallowed into partial rows.
func TestAttack223WithSubtasksCanceled(t *testing.T) {
	st := fixtureStore(t)
	ua := onStore(st, Deps{}).App
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	top := readmodel.TaskSummary{GID: "t1"}
	if _, err := withSubtasks(ctx, ua, []row{{task: &top}}, map[string]bool{"t1": true}, nil); err == nil {
		t.Fatal("a canceled read gave no error")
	}
}

// Holding j: every move waits, only the row the cursor stops on is read.
func TestAttack223HeldKeyReadsOnlyLastRow(t *testing.T) {
	h := newHarness(t, 140, 30)
	var waits []detailLoadSoonMsg
	for i := 0; i < 8 && len(waits) < 3; i++ {
		for _, msg := range soonMsgs(t, h.m.moveList(1)) {
			switch msg := msg.(type) {
			case detailLoadedMsg:
				t.Fatalf("move %d read %s at once", i, msg.gid)
			case detailLoadSoonMsg:
				waits = append(waits, msg)
			}
		}
	}
	if len(waits) < 2 {
		t.Fatalf("%d waits; want at least 2", len(waits))
	}
	lastIdx := len(waits) - 1
	last := h.selected()
	for i, w := range waits {
		_, cmd := h.m.Update(w)
		if i < lastIdx && cmd != nil {
			t.Fatalf("wait %d (%s) of a row left behind read it", i, w.gid)
		}
		if i == lastIdx {
			if cmd == nil || w.gid != last {
				t.Fatalf("the last wait gave no read (gid %s, cursor %s)", w.gid, last)
			}
			h.run(cmd)
		}
	}
	if h.m.detail.task == nil || h.m.detail.task.GID != last {
		t.Fatalf("detail %+v; want %s", h.m.detail.task, last)
	}
}

// The wait of a row is also dropped when the cursor came back to the same row by another
// move (the newer wait owns the read), or the detail was reloaded meanwhile.
func TestAttack223StaleWaitForSameRowAfterBounce(t *testing.T) {
	h := newHarness(t, 140, 30)
	first := h.selected()
	a := soonMsgs(t, h.m.moveList(1))
	b := soonMsgs(t, h.m.moveList(-1))
	if h.selected() != first {
		t.Fatalf("cursor %s; want back on %s", h.selected(), first)
	}
	var wa, wb *detailLoadSoonMsg
	for _, m := range a {
		if x, ok := m.(detailLoadSoonMsg); ok {
			wa = &x
		}
	}
	for _, m := range b {
		if x, ok := m.(detailLoadSoonMsg); ok {
			wb = &x
		}
	}
	if wa == nil || wb == nil {
		t.Fatal("moves gave no waits")
	}
	if _, cmd := h.m.Update(*wa); cmd != nil {
		t.Fatal("the wait of the row left read it")
	}
	if _, cmd := h.m.Update(*wb); cmd == nil {
		t.Fatal("the wait of the row the cursor is on read nothing")
	}
}

// Moving the board cursor also waits.
func TestAttack223BoardMoveWaits(t *testing.T) {
	h := newHarnessWithExtras(t, 140, 30)
	h.key("h", "j", "j", "j", "j", "j", "l", "v", "v")
	if !h.m.boardActive() {
		t.Fatalf("board not active:\n%s", h.screen())
	}
	var cmds []tea.Cmd
	h.m.board.row = 0
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	cmds = append(cmds, cmd)
	for _, c := range cmds {
		for _, msg := range soonMsgs(t, c) {
			if d, ok := msg.(detailLoadedMsg); ok {
				t.Fatalf("a board move read %s at once", d.gid)
			}
		}
	}
}

// Two waits for the same row (the cursor stayed, or the read was asked twice): only the
// newer one reads.
func TestAttack223OlderWaitForSameRowIsDropped(t *testing.T) {
	h := newHarness(t, 140, 30)
	gid := h.selected()
	old := soonMsgs(t, h.m.loadDetailSoon(gid))
	newer := soonMsgs(t, h.m.loadDetailSoon(gid))
	if _, cmd := h.m.Update(old[0]); cmd != nil {
		t.Fatal("the older wait for the same row read it")
	}
	if _, cmd := h.m.Update(newer[0]); cmd == nil {
		t.Fatal("the newer wait read nothing")
	}
}

// The user read once is kept for later reads, and a sync makes the next read ask again
// (a different account after a login).
func TestAttack223MeReadAgainAfterSync(t *testing.T) {
	h := newHarness(t, 140, 30)
	h.run(h.m.loadDetail(h.selected()))
	if h.m.detail.meGID != "me" {
		t.Fatalf("meGID %q; want me", h.m.detail.meGID)
	}
	h.m.onSyncDone(syncDoneMsg{})
	if h.m.detail.meGID != "" {
		t.Fatalf("meGID %q after a sync; want it forgotten", h.m.detail.meGID)
	}
	h.run(h.m.loadDetail(h.selected()))
	if h.m.detail.meGID != "me" || h.m.detail.me != "me" {
		t.Fatalf("meGID %q me %q after the next read; want me", h.m.detail.meGID, h.m.detail.me)
	}
}
