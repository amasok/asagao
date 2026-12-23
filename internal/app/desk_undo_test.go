package app_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/desk"
)

// What a change replaced is read and put back only by the user in the TUI (Issue #329);
// nothing that an agent reads has it.
func TestUndoChangeOnlyInTheTUI(t *testing.T) {
	e := newDeskEnv(t)
	secret := "BEFORE-MARK"
	g := e.task(desk.NewTask{Name: "手順", NotesMD: secret})
	after := "後の文"
	_, err := e.desk().UpdateTask(e.ctx, g, desk.TaskChanges{NotesMD: &after})
	e.must(err)
	acts, err := e.st.DeskActivity(e.ctx, 0, 1)
	e.must(err)
	id := acts[0].ID
	fields := []string{"notes"}
	for _, by := range []string{desk.ByMCP, desk.ByMCPClient("claude-code"), desk.ByMCPClient("tui"), desk.ByCLI, desk.ByCLIAgent, "", "TUI", " tui"} {
		d := newDeskWriter(e, by)
		if c, err := d.Changed(e.ctx, id); !errors.Is(err, desk.ErrUndoOnlyTUI) || len(c.Fields) != 0 {
			t.Errorf("%q reads it: %+v, %v", by, c, err)
		}
		if _, err := d.UndoChange(e.ctx, id, fields); err == nil || by != "" && !errors.Is(err, desk.ErrUndoOnlyTUI) {
			t.Errorf("%q puts it back: %v", by, err)
		}
	}

	page, err := e.uc.Query().LocalActivity(e.ctx, app.LocalActivityInput{Limit: 100})
	e.must(err)
	export, err := e.desk().Export(e.ctx)
	e.must(err)
	all, err := e.uc.Query().DeskActivity(e.ctx, 0, 0)
	e.must(err)
	for what, v := range map[string]any{"list_local_activity": page, "export": export, "the rows": all} {
		b, err := json.Marshal(v)
		e.must(err)
		if s := string(b); strings.Contains(s, secret) || strings.Contains(s, "after_hash") || strings.Contains(s, `"before"`) {
			t.Errorf("%s has it: %s", what, s)
		}
	}

	tui := newDeskWriter(e, desk.ByTUI)
	if c, err := tui.Changed(e.ctx, id); err != nil || len(c.Fields) != 1 || c.Fields[0].Before != secret || c.Fields[0].Now != after {
		t.Errorf("the TUI reads %+v, %v", c, err)
	}
	if r, err := tui.UndoChange(e.ctx, id, fields); err != nil || len(r.Restored) != 1 {
		t.Errorf("the TUI: %+v, %v", r, err)
	}
	if r, err := e.st.DeskTaskRecord(e.ctx, g); err != nil || r.NotesMD != secret {
		t.Errorf("not put back: %+v, %v", r, err)
	}
}
