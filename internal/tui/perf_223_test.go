package tui

import (
	"context"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #223: the subtasks of the expanded tasks are read a level at a time, in the order
// a read per parent gives; moving the cursor reads the detail only once it stops.

func TestWithSubtasksLevels223(t *testing.T) {
	ctx := context.Background()
	st := fixtureStore(t)
	sub := func(gid, name, parent, due string) asana.Task {
		return asana.Task{GID: gid, Name: name, DueOn: due, Workspace: &asana.Ref{GID: "w1"}, Parent: &asana.Ref{GID: parent},
			Assignee: &asana.Ref{GID: "me"}}
	}
	if err := st.UpsertTasks(ctx, []asana.Task{
		sub("t1a", "棚を組む", "t1", "2026-11-20"), sub("t1b", "ネジを買う", "t1", "2026-11-18"),
		sub("t1a1", "工具を借りる", "t1a", ""), sub("t1a2", "説明書を読む", "t1a", "2026-11-19"),
		sub("t2a", "印鑑を探す", "t2", ""),
	}); err != nil {
		t.Fatal(err)
	}
	ua := onStore(st, Deps{}).App
	top, err := ua.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ProjectGID: "p1"}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []row
	for i := range top {
		rows = append(rows, row{task: &top[i]})
	}
	expanded := map[string]bool{"t1": true, "t1a": true, "t2": true}

	// What a read per expanded task gives, as before #223.
	var want []string
	var add func(r row) error
	add = func(r row) error {
		want = append(want, r.task.GID)
		if !expanded[r.task.GID] || r.depth >= maxSubtaskDepth {
			return nil
		}
		subs, err := ua.Query().ListTasksWhere(ctx, app.TaskList{Filter: readmodel.TaskFilter{ParentGID: r.task.GID}})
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
			t.Fatal(err)
		}
	}

	out, err := withSubtasks(ctx, ua, rows, expanded, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	depth := map[string]int{}
	for _, r := range out {
		got = append(got, r.task.GID)
		depth[r.task.GID] = r.depth
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %v; want %v", got, want)
	}
	if depth["t1a"] != 1 || depth["t1a1"] != 2 || depth["t2a"] != 1 {
		t.Fatalf("depths %v; want t1a 1, t1a1 2, t2a 1", depth)
	}
}

// soonMsgs runs cmd (a batch or one command) and returns the messages it gives.
func soonMsgs(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, soonMsgs(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestMoveListReadsDetailWhenItStops223(t *testing.T) {
	h := newHarness(t, 140, 30)
	first := h.selected()
	if first == "" {
		t.Fatal("no task selected")
	}

	// A move does not read the detail at once: it waits.
	msgs := soonMsgs(t, h.m.moveList(1))
	var soon *detailLoadSoonMsg
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case detailLoadedMsg:
			t.Fatalf("a move read the detail at once (%s)", msg.gid)
		case detailLoadSoonMsg:
			soon = &msg
		}
	}
	if soon == nil || soon.gid != h.selected() || soon.gid == first {
		t.Fatalf("a move gave %v; want a wait for %s", msgs, h.selected())
	}

	// The cursor moves on before the wait is over: the first wait reads nothing.
	second := soonMsgs(t, h.m.moveList(1))
	if _, cmd := h.m.Update(*soon); cmd != nil {
		t.Fatalf("the wait of a row the cursor left gave a command")
	}
	for _, msg := range second {
		h.send(msg)
	}
	if h.m.detail.task == nil || h.m.detail.task.GID != h.selected() {
		t.Fatalf("detail %+v; want %s, where the cursor stopped", h.m.detail.task, h.selected())
	}

	// The logged-in user is kept for the next reads, and read again after a sync.
	if h.m.detail.meGID != "me" || h.m.detail.me != "me" {
		t.Fatalf("me %q / %q; want me kept", h.m.detail.meGID, h.m.detail.me)
	}
	h.m.onSyncDone(syncDoneMsg{err: context.Canceled})
	if h.m.detail.meGID != "" {
		t.Fatalf("me %q after a sync; want it forgotten", h.m.detail.meGID)
	}
}
