package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// changeActivityTask changes the task the newest change of name is about, as this TUI
// does, and reads the list again.
func (h *harness) changeActivityTask(name string, c desk.TaskChanges) string {
	h.t.Helper()
	h.selectChange(name, "足した")
	g := h.m.selectedDeskActivity().TargetGID
	if _, err := h.m.deps.App.Desk(h.m.deps.Now).UpdateTask(context.Background(), g, c); err != nil {
		h.t.Fatal(err)
	}
	h.run(h.m.loadTasks())
	return g
}

// selectChangeBy puts the cursor on the newest change of the thing name made by by.
func (h *harness) selectChangeBy(name, by string, action desk.Action) {
	h.t.Helper()
	h.key("g")
	for range h.m.list.rows {
		if a := h.m.selectedDeskActivity(); a != nil && a.Name == name && a.By == by && a.Action == string(action) {
			return
		}
		h.key("j")
	}
	h.t.Fatalf("no %s of %s by %s:\n%s", action, name, by, h.screen())
}

func (h *harness) deskTask(g string) readmodel.DeskTaskRow {
	h.t.Helper()
	r, err := h.m.deps.App.Desk(h.m.deps.Now).Store.DeskTaskRecord(context.Background(), g)
	if err != nil {
		h.t.Fatal(err)
	}
	return r
}

// e on a change asks (やめる first, and not at once), puts back what was, and the change it
// makes can be put back too.
func TestActivityUndo(t *testing.T) {
	t.Parallel()
	h := activityOver(t, settings.KeymapVerbs, 160, 40)
	h.selectChange("API の移行案", "変えた")
	h.wantOnScreen("期日  12/20 → 12/24", "説明  前: まず v1 を止める。", "今: まず一覧から移す。", "e で前の値に戻せます")
	if !strings.Contains(h.footer(), "e 元に戻す") {
		t.Errorf("footer: %s", h.footer())
	}
	g := h.m.selectedDeskActivity().TargetGID
	h.key("e")
	h.wantOnScreen("「API の移行案」を前の値に戻しますか？", "期日を 12/20 に、説明を前の文に戻します。")
	h.key("j", "enter") // (too soon)
	if h.m.picker == nil || h.deskTask(g).DueOn != "2026-12-24" {
		t.Fatalf("answered at once: %s", h.m.status)
	}
	h.key("k")
	h.settle()
	h.key("enter") // やめる
	if h.m.picker != nil || h.deskTask(g).DueOn != "2026-12-24" {
		t.Fatalf("やめる wrote: %+v", h.deskTask(g))
	}
	h.key("e")
	h.settle()
	h.key("j", "enter")
	h.wantStatus("「API の移行案」の期日・説明を戻しました。")
	if r := h.deskTask(g); r.DueOn != "2026-12-20" || r.NotesMD != "まず v1 を止める。" || r.ChangedBy != desk.ByTUI {
		t.Fatalf("not put back: %+v", r)
	}
	h.selectChangeBy("API の移行案", "mcp:claude", desk.ActionUpdateTask)
	h.wantOnScreen("期日  このあとも変わっています")
	if strings.Contains(h.footer(), "元に戻す") {
		t.Errorf("e is offered where nothing can be put back: %s", h.footer())
	}
	h.key("e")
	h.wantStatus("期日・説明は、このあとも変わっているので戻しません。")
	h.selectChangeBy("API の移行案", desk.ByTUI, desk.ActionUpdateTask)
	h.key("e")
	h.settle()
	h.key("j", "enter")
	if r := h.deskTask(g); r.DueOn != "2026-12-24" {
		t.Errorf("the undo is not put back: %+v (%s)", r, h.m.status)
	}
}

// One field changed since: only the other goes back, and it says so; also when it changes
// while the question is open.
func TestActivityUndoPartly(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"before", "while"} {
		h := activityOver(t, settings.KeymapVerbs, 160, 40)
		h.selectChange("API の移行案", "変えた")
		g := h.m.selectedDeskActivity().TargetGID
		due := "2026-12-28"
		change := func() {
			if _, err := h.m.deps.App.Desk(h.m.deps.Now).UpdateTask(context.Background(), g, desk.TaskChanges{DueOn: &due}); err != nil {
				t.Fatal(err)
			}
		}
		if when == "before" {
			change()
			h.run(h.m.loadTasks())
			h.selectChangeBy("API の移行案", "mcp:claude", desk.ActionUpdateTask)
			h.wantOnScreen("期日  このあとも変わっています")
		}
		h.key("e")
		if when == "before" {
			h.wantOnScreen("説明を前の文に戻します。", "期日は、このあとも変わっているので戻しません。")
		} else {
			change()
		}
		h.settle()
		h.key("j", "enter")
		h.wantStatus("「API の移行案」の説明を戻しました。 期日は、このあとも変わっているので戻しませんでした。")
		if r := h.deskTask(g); r.DueOn != due || r.NotesMD != "まず v1 を止める。" {
			t.Errorf("%s: %+v", when, r)
		}
	}
}

// What e says where nothing can be put back.
func TestActivityUndoRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := activityStore(t)
	ai := newDeskWriter(t, st, "mcp:claude", boardAt(22, 15, 2))
	c, err := ai.d.AddComment(ctx, "login", "もう一つ。")
	if err != nil {
		t.Fatal(err)
	}
	if err := ai.d.EditComment(ctx, c, "もう一つ、直した。"); err != nil {
		t.Fatal(err)
	}
	h := verbsOn(t, st, i18n.Ja, settings.KeymapVerbs, 160, 40, Deps{})
	h.openScopeKind(scopeDeskActivity)
	h.m.focus = paneList
	h.selectChange("ログイン画面の文言を直す", "発言を直した")
	h.wantOnScreen("前の形は残していません。今の値:", "もう一つ、直した。", "書いた人だけが直せます")
	h.key("e")
	h.wantStatus("書いた人だけが直せます")
	h.selectChange("検索の速さを測る", "足した")
	h.key("e")
	h.wantStatus("戻せるのは、消したものと、変えた欄だけです")

	long := strings.Repeat("長い文。", 9000)
	short := "短い。"
	h.changeActivityTask("検索の速さを測る", desk.TaskChanges{NotesMD: &long})
	h.changeActivityTask("検索の速さを測る", desk.TaskChanges{NotesMD: &short})
	h.selectChange("検索の速さを測る", "変えた")
	h.wantOnScreen("説明  長いので前の形は残していません")
	h.key("e")
	h.wantStatus("説明は、長いので前の形を残していません。")
	if h.m.picker != nil {
		t.Error("it asks")
	}
}

// Every field, in both languages and at every size, stays within the screen.
func TestActivityUndoDrawn(t *testing.T) {
	t.Parallel()
	st := activityStore(t)
	me := newDeskWriter(t, st, desk.ByTUI, boardAt(22, 15, 2))
	g := me.task(desk.NewTask{Name: "全部", NotesMD: strings.Repeat("前の長い文。", 80), DueOn: "2027-01-05", StartOn: "2026-12-01"})
	name, notes, none, agent, done := strings.Repeat("長い名前", 30), "一\n\n二\n三\n四", "", desk.AssigneeAgent, true
	if _, err := me.d.UpdateTask(context.Background(), g, desk.TaskChanges{Name: &name, NotesMD: &notes, DueOn: &none, StartOn: &none,
		Assignee: &agent, Completed: &done}); err != nil {
		t.Fatal(err)
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, size := range [][2]int{{160, 40}, {90, 30}, {60, 24}} {
			h := verbsOn(t, st, l, settings.KeymapVerbs, size[0], size[1], Deps{})
			h.openScopeKind(scopeDeskActivity)
			h.m.focus = paneList
			h.selectChange(name, "変えた")
			if size[0] == 160 {
				h.wantOnScreen(map[i18n.Lang]string{i18n.Ja: "2027/1/5 → なし", i18n.En: "2027/1/5 → none"}[l],
					map[i18n.Lang]string{i18n.Ja: "まだ → 済み", i18n.En: "Open → Done"}[l], map[i18n.Lang]string{i18n.Ja: "自分 → AI", i18n.En: "Me → AI"}[l])
			}
			for range 2 {
				lines := strings.Split(h.m.render(), "\n")
				if len(lines) > size[1] {
					t.Fatalf("%v: %d lines", size, len(lines))
				}
				for _, s := range lines {
					if ansi.StringWidth(s) > size[0] {
						t.Fatalf("%v: a line of %d: %s", size, ansi.StringWidth(s), ansi.Strip(s))
					}
				}
				h.key("e")
				if h.m.picker == nil {
					t.Fatalf("%v: e does not ask (%s)", size, h.m.status)
				}
			}
		}
	}
}
