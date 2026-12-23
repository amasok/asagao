package app_test

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #329: what was rewritten is not in the text handed to an agent.
func TestUndoAttackAskTextHasNoBefore(t *testing.T) {
	e := newDeskEnv(t)
	g := e.task(desk.NewTask{Name: "NAME-MARK", NotesMD: "NOTES-MARK"})
	d := e.desk()
	d.By = desk.ByTUI
	c, err := d.AddComment(e.ctx, g, "TEXT-MARK")
	e.must(err)
	e.must(d.EditComment(e.ctx, c, "後の発言"))
	name, notes := "後の名前", "後の説明"
	_, err = d.UpdateTask(e.ctx, g, desk.TaskChanges{Name: &name, NotesMD: &notes})
	e.must(err)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, in := range []app.AskInput{{Task: g, Question: "何?"}, {Task: g, Question: "何?", For: app.AskForMCP}} {
			r, err := e.uc.Query().AskText(e.ctx, l, in)
			e.must(err)
			if !strings.Contains(r.Text, "後の説明") || strings.Contains(r.Text, "-MARK") {
				t.Errorf("%v: %s", in.For, r.Text)
			}
		}
	}
}
