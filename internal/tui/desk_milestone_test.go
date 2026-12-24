package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// A local milestone in the TUI (Issue #293, design.md 6 章, 9 章の 9・15).

// deskSubtypeOf is the kind of the local task g as the desk reads it.
func (h *harness) deskSubtypeOf(g string) string {
	h.t.Helper()
	read, err := h.m.deps.App.Query().ReadTask(context.Background(), g)
	if err != nil || read.Task == nil {
		h.t.Fatalf("read %s: %+v %v", g, read, err)
	}
	return read.Task.ResourceSubtype
}

// The list shows ◆ on a local milestone, the detail its 種類, and enter on it offers a
// task and a milestone only, with the line telling why; choosing changes the kind. A task
// with a start date is not made a milestone: the refusal is told, nothing changes.
func TestDeskMilestoneDetailAndPicker(t *testing.T) {
	st := fixtureStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
	memo := me.project("依頼 A 対応")
	ms := me.task(desk.NewTask{ProjectGID: memo, Name: "設計の合意", DueOn: "2026-12-20", Subtype: desk.SubtypeMilestone})
	started := me.task(desk.NewTask{ProjectGID: memo, Name: "モックを作る", StartOn: "2026-11-10", DueOn: "2026-11-20"})
	h := deskHarness(t, st, 160, 40)
	h.openDeskProject("依頼 A 対応")
	if s := h.screen(); !strings.Contains(s, "◆ 設計の合意") || strings.Contains(s, "◆ モックを作る") {
		t.Fatalf("the list:\n%s", s)
	}
	h.selectTaskNamed("設計の合意")
	if s := h.screen(); !strings.Contains(s, "種類") || !strings.Contains(s, "◆ マイルストーン") {
		t.Fatalf("the detail has no kind:\n%s", s)
	}
	h.cursorTo(itemSubtype)
	h.key("enter")
	if got := h.pickerLabels(); !slices.Equal(got, []string{"タスク", "マイルストーン"}) {
		t.Fatalf("choices %q", got)
	}
	if p := h.m.picker; p.cursor != 1 || p.items[1].hint != "現在" {
		t.Errorf("current kind not marked: %+v", p.items)
	}
	if s := h.screen(); !strings.Contains(s, "ローカルのタスクは、タスクとマイルストーンだけを選べます") {
		t.Errorf("no help line:\n%s", s)
	}
	h.choose("タスク")
	if got := h.deskSubtypeOf(ms); got != desk.SubtypeDefault {
		t.Fatalf("kind after choosing タスク = %q (status %q)", got, h.m.status)
	}

	h.key("esc") // back to the list
	h.selectTaskNamed("モックを作る")
	h.cursorTo(itemSubtype)
	h.key("enter")
	h.choose("マイルストーン")
	if got := h.deskSubtypeOf(started); got != desk.SubtypeDefault {
		t.Errorf("a task with a start date became %q", got)
	}
	if !strings.Contains(h.m.status, "開始日") {
		t.Errorf("no refusal: status %q", h.m.status)
	}
}

// The send's confirmation says a milestone stays one, and how many subtasks are milestones;
// a task with ordinary subtasks keeps the old line.
func TestDeskMilestoneSendConfirm(t *testing.T) {
	for _, c := range []struct {
		name           string
		root           string
		subs           []string
		want           string
		noMilestoneTip bool
	}{
		{"milestone with subtasks", desk.SubtypeMilestone, []string{desk.SubtypeMilestone, ""}, "◆ マイルストーンのまま上げます。サブタスク 2 件（うちマイルストーン 1 件）も上げます。", false},
		{"milestone alone", desk.SubtypeMilestone, nil, "◆ マイルストーンのまま上げます。", false},
		{"task with a milestone", "", []string{desk.SubtypeMilestone}, "サブタスク 1 件（うちマイルストーン 1 件）も上げます。", true},
		{"plain", "", []string{"", ""}, "サブタスク 2", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := fixtureStore(t)
			me := newDeskWriter(t, st, desk.ByTUI, testNow.Add(-time.Hour))
			memo := me.project("依頼 A 対応")
			root := me.task(desk.NewTask{ProjectGID: memo, Name: "設計の合意", Subtype: c.root})
			for i, s := range c.subs {
				me.task(desk.NewTask{ParentGID: root, Name: "下" + string(rune('A'+i)), Subtype: s})
			}
			h := deskHarness(t, st, 160, 40)
			h.openDeskProject("依頼 A 対応")
			h.selectTaskNamed("設計の合意")
			h.key("m", "u")
			h.choose("新居プロジェクト")
			h.choose("手続き")
			p := h.m.picker
			if p == nil || !strings.Contains(h.pickerText(), c.want) {
				t.Fatalf("confirm lacks %q:\n%s", c.want, h.pickerText())
			}
			if c.noMilestoneTip && strings.Contains(strings.Join(p.body, "\n"), "マイルストーンのまま") {
				t.Errorf("a task's confirm says milestone: %q", p.body)
			}
		})
	}
}

// The English line reads well whatever the counts are.
func TestDeskMilestoneSendConfirmEnglish(t *testing.T) {
	for _, c := range []struct {
		subs, milestones int
		want             string
	}{
		{1, 1, "Its 1 subtask is sent too (milestones: 1)."},
		{3, 1, "Its 3 subtasks are sent too (milestones: 1)."},
		{3, 2, "Its 3 subtasks are sent too (milestones: 2)."},
	} {
		if got := tDeskAlsoMilestones.N(i18n.En, c.subs, c.subs, c.milestones); got != c.want {
			t.Errorf("%d/%d: %q", c.subs, c.milestones, got)
		}
	}
}

// A local milestone's multi-line card among Asana's tasks has ⌂ before ◆ (each in its
// color) inside the gold border; a local task's card keeps ⌂ alone in blue.
func TestDeskMilestoneCardName(t *testing.T) {
	_, m := cardModel(t)
	ms := &readmodel.TaskSummary{GID: "desk:0123456789abcdef", Name: "設計の合意", Place: gid.PlaceDesk, ResourceSubtype: "milestone"}
	name, spans := m.cardName(ms)
	if !strings.HasPrefix(name, "⌂ ◆ 設計の合意") || strings.Count(name, "◆") != 1 {
		t.Errorf("name %q", name)
	}
	if len(spans) != 2 || spans[0].role != spanLocal || name[spans[0].start:spans[0].end] != markLocal ||
		spans[1].role != spanMilestone || name[spans[1].start:spans[1].end] != markMilestone {
		t.Errorf("spans %+v of %q", spans, name)
	}
	top := "╭" + strings.Repeat("─", 18) + "╮"
	if box := m.cardBox(ms, 20, 20, cardToday, false); box[0] != lipgloss.NewStyle().Foreground(m.st.milestone).Render(top) {
		t.Errorf("border %q", box[0])
	}
	plain := &readmodel.TaskSummary{GID: "desk:0123456789abcdee", Name: "手元", Place: gid.PlaceDesk}
	if name, spans := m.cardName(plain); !strings.HasPrefix(name, "⌂ 手元") || len(spans) != 1 || spans[0].role != spanLocal {
		t.Errorf("local task %q %+v", name, spans)
	}
}
