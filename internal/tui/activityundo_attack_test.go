package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Issue #329, the breaking side.

// The task goes while e asks: nothing is written, and it says so.
func TestActivityUndoAttackTaskGoneWhileAsked(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("API の移行案", "変えた")
	g := h.m.selectedDeskActivity().TargetGID
	h.key("e")
	if h.m.picker == nil {
		t.Fatalf("no question: %s", h.m.status)
	}
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).DeleteTask(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.settle()
	h.key("j", "enter")
	if h.m.picker != nil || h.m.status == "" || strings.Contains(h.m.status, "戻しました") {
		t.Errorf("status %q", h.m.status)
	}
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).Store.DeskTaskRecord(context.Background(), g); err == nil {
		t.Error("the task is back")
	}
}

// The list is read again while e asks, with newer rows above: the change asked about is
// the one put back.
func TestActivityUndoAttackReloadWhileAsked(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("API の移行案", "変えた")
	g := h.m.selectedDeskActivity().TargetGID
	h.key("e")
	name := "別の名前"
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).UpdateTask(context.Background(), g, desk.TaskChanges{Name: &name}); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.settle()
	h.key("j", "enter")
	if r := h.deskTask(g); r.Name != name || r.DueOn != "2026-12-20" {
		t.Errorf("%+v (%s)", r, h.m.status)
	}
}

// All of it changes while e asks: nothing is written, and it says it stayed.
func TestActivityUndoAttackAllChangedWhileAsked(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("API の移行案", "変えた")
	g := h.m.selectedDeskActivity().TargetGID
	h.key("e")
	due, notes := "2026-12-29", "別"
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).UpdateTask(context.Background(), g, desk.TaskChanges{DueOn: &due, NotesMD: &notes}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.key("j", "enter")
	h.wantStatus("期日・説明は、このあとも変わっているので戻しませんでした。")
	if r := h.deskTask(g); r.DueOn != due || r.NotesMD != notes {
		t.Errorf("%+v", r)
	}
}

// Control characters in what was never reach the screen, the question or the status, on a
// narrow screen in either language.
func TestActivityUndoAttackControlCharacters(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, size := range [][2]int{{160, 40}, {60, 24}} {
			st := activityStore(t)
			me := newDeskWriter(t, st, desk.ByTUI, boardAt(22, 15, 2))
			g := me.task(desk.NewTask{Name: "前\x1b[31m\u202e名", NotesMD: "一\x1b]52;c;aGk=\x07\r\n\t二\u2028三\xff"})
			name, notes := "後の名前", "後"
			if _, err := me.d.UpdateTask(context.Background(), g, desk.TaskChanges{Name: &name, NotesMD: &notes}); err != nil {
				t.Fatal(err)
			}
			h := verbsOn(t, st, l, settings.KeymapVerbs, size[0], size[1], Deps{})
			h.openScopeKind(scopeDeskActivity)
			h.m.focus = paneList
			h.selectChangeBy(name, desk.ByTUI, desk.ActionUpdateTask)
			clean := func(what string) {
				t.Helper()
				raw := h.m.render()
				for _, bad := range []string{"\x1b]52", "\x07", "\u202e", "\u2028", "\r"} {
					if strings.Contains(raw, bad) {
						t.Errorf("%v %s: %q on the screen", size, what, bad)
					}
				}
				for _, s := range strings.Split(raw, "\n") {
					if ansi.StringWidth(s) > size[0] {
						t.Errorf("%v %s: a line of %d", size, what, ansi.StringWidth(s))
					}
				}
			}
			clean("the list")
			h.key("e")
			if h.m.picker == nil {
				t.Fatalf("%v: no question: %s", size, h.m.status)
			}
			clean("the question")
			h.settle()
			h.key("j", "enter")
			clean("after")
			if strings.ContainsAny(h.m.status, "\x1b\x07\r\n\u202e") {
				t.Errorf("status %q", h.m.status)
			}
			r, err := h.m.deps.App.Desk(h.m.deps.Now).Store.DeskTaskRecord(context.Background(), g)
			if err != nil || r.Name == name || r.NotesMD == notes {
				t.Errorf("%v: not put back: %+v, %v (%s)", size, r, err, h.m.status)
			}
		}
	}
}

// A comment that was deleted: e says so, and asks nothing.
func TestActivityUndoAttackCommentGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := activityStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, boardAt(22, 15, 2))
	g := me.task(desk.NewTask{Name: "消える発言"})
	c, err := me.d.AddComment(ctx, g, "元の文")
	if err != nil {
		t.Fatal(err)
	}
	if err := me.d.EditComment(ctx, c, "直した文"); err != nil {
		t.Fatal(err)
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
	h.openScopeKind(scopeDeskActivity)
	h.m.focus = paneList
	h.selectChangeBy("消える発言", desk.ByTUI, desk.ActionEditComment)
	h.wantOnScreen("前: 元の文", "今: 直した文")
	rows, err := st.DeskActivity(ctx, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := me.d.DeleteComment(ctx, c); err != nil {
		t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	h.selectChangeBy("消える発言", desk.ByTUI, desk.ActionEditComment)
	if h.m.selectedDeskActivity().ID != rows[0].ID {
		t.Fatal("another row")
	}
	if s := h.screen(); strings.Contains(s, "元の文") || strings.Contains(h.footer(), "元に戻す") {
		t.Errorf("a deleted comment:\n%s", s)
	}
	h.key("e")
	if h.m.picker != nil || h.m.status == "" {
		t.Errorf("status %q", h.m.status)
	}
	if ch, err := h.m.deps.App.Desk(h.m.deps.Now).Changed(ctx, rows[0].ID); err != nil || ch.Refused == nil {
		t.Errorf("%+v %v", ch, err)
	}
}
