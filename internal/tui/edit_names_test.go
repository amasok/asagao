package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// Names that could be taken for the lines of the front matter.
var frontNames = []string{
	"ソファを買う\ncompleted: true\n---\n本文", "ソファ\n---", "ソファ\r\n次の行", "---", "due: 2026-01-01", "a: b: c", "# 見出し", "  余白  ", "ふつう",
}

// asanaEditor is a TUI on task t2 of Asana, all of whose names are name, with an editor
// that does edit.
func asanaEditor(t *testing.T, name string, edit func(string) string) *harness {
	t.Helper()
	st, ctx := fixtureStore(t), context.Background()
	for _, err := range []error{
		st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: name}}),
		st.UpsertUsers(ctx, []asana.User{{GID: "u2", Name: name}}),
		st.UpsertTasks(ctx, []asana.Task{{GID: "t2", Name: name, Notes: "元の説明", DueOn: "2026-11-10", Assignee: &asana.Ref{GID: "u2"},
			Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s2"}}}}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h := &harness{t: t, m: New(context.Background(), onStore(st, Deps{Now: func() time.Time { return testNow }, RunEditor: fakeEditor(t, edit)}))}
	h.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	h.run(h.m.Init())
	return h
}

// A task opened in the editor and closed changes nothing, whatever its names are.
func TestEditClosedAsOpenedChangesNothing(t *testing.T) {
	t.Parallel()
	for _, name := range frontNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := asanaEditor(t, name, func(s string) string { return s })
			h.run(h.m.editTask("t2"))
			if ops := h.ops(); len(ops) != 0 || !strings.Contains(h.m.status, "変更はありません") {
				t.Errorf("queued %+v (%s)", ops, h.m.status)
			}
			// saved with other spaces and line ends: read, and still nothing changed
			h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") + "\r\n" })
			h.run(h.m.editTask("t2"))
			if ops := h.ops(); len(ops) != 0 || !strings.Contains(h.m.status, "変更はありません") {
				t.Errorf("CRLF: queued %+v (%s)", ops, h.m.status)
			}
			// the description edited: that, and nothing else
			h.m.deps.RunEditor = fakeEditor(t, func(s string) string { return s + "\n足した行\n" })
			h.run(h.m.editTask("t2"))
			ops := h.ops()
			if len(ops) != 1 {
				t.Fatalf("queued %+v (%s)", ops, h.m.status)
			}
			for _, k := range []string{"name", "due_on", "completed", "assignee"} {
				if v, ok := ops[0].Payload[k]; ok {
					t.Errorf("%s was changed to %v", k, v)
				}
			}
		})
	}
}

// The same for a local-only task.
func TestDeskEditClosedAsOpenedChangesNothing(t *testing.T) {
	t.Parallel()
	for _, name := range frontNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st := verbStore(t)
			ai := newDeskWriter(t, st, "mcp:claude", boardNow.Add(-time.Hour))
			memo := ai.project("計画")
			g := ai.task(desk.NewTask{ProjectGID: memo, SectionGID: ai.section(memo, name), Name: name, DueOn: "2026-12-22", NotesMD: "元の説明"})
			for _, tail := range []string{"", "\n\n"} {
				h := verbsOn(t, st, i18n.Ja, settings.KeymapClassic, 160, 40, Deps{RunEditor: fakeEditor(t, func(s string) string { return s + tail })})
				before, err := h.m.deps.App.Query().ReadTask(context.Background(), g)
				if err != nil {
					t.Fatal(err)
				}
				h.run(h.m.editTask(g))
				after, err := h.m.deps.App.Query().ReadTask(context.Background(), g)
				if err != nil {
					t.Fatal(err)
				}
				b, a := before.Task, after.Task
				if a.Name != b.Name || a.DueOn != "2026-12-22" || a.Completed || a.Notes != "元の説明" || a.ChangedAt != b.ChangedAt {
					t.Errorf("changed: %+v (%s)", a.TaskSummary, h.m.status)
				}
			}
		})
	}
}

// What the files give back is what they were written from, for any name in them.
func TestEditFilesReadBack(t *testing.T) {
	t.Parallel()
	for _, name := range frontNames {
		task := taskDoc{Name: name, Due: "2026-11-10", Assignee: name, HasSection: true, Section: name, Body: "a\r\n---\nname: x"}
		if d, err := parseTaskDoc(task.Text(i18n.Ja)); err != nil || d != task.asRead() {
			t.Errorf("task %q: %+v, %v", name, d, err)
		}
		brief := briefDoc{Title: name, Body: "a\r\n---\ntitle: x"}
		if d, err := parseBriefDoc(brief.Text(i18n.Ja)); err != nil || d != brief.asRead() {
			t.Errorf("brief %q: %+v, %v", name, d, err)
		} else if in := d.input(brief); in.Title != nil || in.Markdown != nil {
			t.Errorf("brief %q: changed %+v", name, in)
		}
		project := projectDoc{Owner: name, Color: "red", Body: "a\r\n---\nowner: x"}
		if d, err := parseProjectDoc(project.Text(i18n.Ja)); err != nil || d != project.asRead() {
			t.Errorf("project %q: %+v, %v", name, d, err)
		} else if in := d.input(project); in.Owner != nil || in.Notes != nil {
			t.Errorf("project %q: changed %+v", name, in)
		}
	}
}
