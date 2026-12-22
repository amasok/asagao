package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	localgid "github.com/amasok/asagao/internal/domain/gid"
)

// Nothing of the desk's reaches Asana's outbox, whichever row of the windows of the verbs
// is chosen, on a local task, on a local project's heading, or on marks of both.

// noDesk fails when an entry of the outbox names something of the desk's.
func (h *harness) noDesk(what string) {
	h.t.Helper()
	for _, op := range h.ops() {
		if s := fmt.Sprintf("%+v %s", op, op.Payload); strings.Contains(s, localgid.DeskPrefix) {
			h.t.Errorf("%s: queued %s", what, s)
		}
	}
}

func TestAttackEveryRowOnLocalStaysLocal(t *testing.T) {
	t.Parallel()
	var rows []string
	for _, k := range []string{"s", "a", "t", "b", "m", "x", "1", "2", "3", "w", "l", "k", "u"} {
		rows = append(rows, "s "+k)
	}
	for _, k := range []string{"m", "p", "o", "l"} {
		rows = append(rows, "m "+k)
	}
	rows = append(rows, "x", "d")
	for _, marked := range []bool{false, true} {
		for _, row := range rows {
			name := fmt.Sprintf("marked %v %s", marked, row)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := verbsOver(t, verbStore(t), Deps{})
				h.openTask("テストを足す")
				if marked {
					h.markRows(h.gidOf("テストを足す"), h.gidOf("文書を直す"))
				}
				h.key(strings.Fields(row)...)
				for range 5 { // choose the second of what is offered, and answer
					if h.m.picker != nil || h.m.bulkAsk != nil {
						h.key("down", "enter")
					} else if h.m.prompt.mode != promptNone {
						h.typeText("2")
						h.key("enter")
					}
				}
				h.noDesk(name)
				if n := len(h.ops()); n != 0 {
					t.Errorf("%d entries: %q", n, h.queued())
				}
			})
		}
	}
}

func TestAttackLocalHeadingsStayLocal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	open := func(t *testing.T) *harness {
		h := verbsOver(t, verbStore(t), Deps{})
		h.openTask("テストを足す")
		h.key("[")
		if h.m.headingRow() == nil {
			t.Fatalf("no heading:\n%s", h.screen())
		}
		return h
	}
	h := open(t)
	h.key("m", "k", "enter")
	h.wantQueued("m k")
	// (無題のセクション, then 下書き and やること as they were made)
	if got := h.m.currentScope().sections[1].Name; got != "やること" {
		t.Errorf("not moved: %q second; status %q", got, h.m.status)
	}

	h = open(t)
	h.key("e")
	h.typeText("!")
	h.key("enter")
	h.wantQueued("e")

	h = open(t)
	h.key("a")
	h.typeText("新しい段")
	h.key("enter")
	h.wantQueued("a")

	h = open(t)
	h.key("x")
	if h.m.bulkAsk == nil {
		t.Fatalf("x not asked: %q", h.m.status)
	}
	h.key("enter")
	h.wantQueued("x")
	r, err := h.m.deps.App.Query().ReadTask(ctx, h.gidOfDesk("仕様を確かめる"))
	if err != nil || !r.Task.Completed {
		t.Errorf("x on a local heading: %v %q", err, h.m.status)
	}

	h = open(t)
	h.key("d") // not empty: refused
	if h.m.picker != nil {
		t.Errorf("d on a section with tasks asks: %s", h.pickerText())
	}
	h.wantQueued("d")
}

// gidOfDesk is the gid of the local task named name, shown or not.
func (h *harness) gidOfDesk(name string) string {
	h.t.Helper()
	tasks, err := h.m.deps.App.Query().DeskProjects(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, p := range tasks {
		rows, err := h.m.deps.App.Desk(h.m.deps.Now).PlanDeleteProject(context.Background(), p.GID)
		if err != nil {
			h.t.Fatal(err)
		}
		for _, t := range rows.Tasks {
			if t.Name == name {
				return t.GID
			}
		}
	}
	h.t.Fatalf("no local task %q", name)
	return ""
}

// A reference and a local task marked together: each choice changes Asana for the
// reference only, and never deletes it.
func TestAttackMixedMarks(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{
		{"s", "s", "down", "enter", "enter"}, {"s", "a", "down", "enter", "enter"}, {"x", "enter"},
		{"m", "p", "enter", "enter", "enter"}, {"m", "m", "down", "enter", "enter"}, {"d", "down", "enter"},
	} {
		name := strings.Join(keys, " ")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := verbsOver(t, verbStore(t), Deps{})
			h.openDeskProject("ブログ下書き")
			h.markRows("phone", h.gidOf("年末の振り返り"))
			h.key(keys...)
			h.noDesk(name)
			for _, op := range h.ops() {
				if op.TaskGID != "phone" || op.Kind == "delete_task" || op.Kind == "remove_project" {
					t.Errorf("queued %s %s", op.Kind, op.TaskGID)
				}
			}
			if d, err := storeOf(h.m).GetTask(context.Background(), "phone"); err != nil || d.Name == "" {
				t.Errorf("the Asana task is gone: %v", err)
			}
		})
	}
}
