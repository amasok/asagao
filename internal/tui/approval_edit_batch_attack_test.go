package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Stage 4a attacks on the TUI: names from the cache never drive the terminal in the lists
// and the fields.

func noControl(t *testing.T, what string, lines []string) {
	t.Helper()
	for _, line := range lines {
		for _, r := range line {
			bad := r == '\n' || r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r == 0x2028 || r == 0x7
			if bad {
				t.Errorf("%s carries %U: %q", what, r, line)
			}
		}
		if strings.Contains(line, "\x1b]") || strings.Contains(line, "\x1b[2J") {
			t.Errorf("%s: an escape sequence came through: %q", what, line)
		}
	}
}

func TestAttackPickListNamesAreVisible(t *testing.T) {
	st := fixtureStore(t)
	h := storeHarness(t, st, 140, 50)
	evil := "\x1b]52;c;ZXZpbA==\x07a‮b\x9b2J\nfake"
	e := &apvEdit{seq: 1, kind: outbox.KindUpdateTask, target: "t1", fields: []string{"assignee"},
		shown: app.EditDoc{"assignee": ""}, draft: app.EditDoc{"assignee": "u1"}, labels: map[string]string{"assignee": evil}}
	e.pick = &apvPick{field: "assignee", typ: approval.TypePerson, none: true, filter: evil,
		opts: []readmodel.EditOption{{GID: "u1", Name: evil}, {GID: "local:1", Name: evil, Local: true, Seq: 2}}}
	e.row = &apvRow{kind: outbox.KindSetParent, doc: app.EditDoc{}}
	v := &approvalView{id: editApvID, edit: e}
	noControl(t, "pick", h.m.pickLines(e))
	e.pick.filter = ""
	noControl(t, "pick unfiltered", h.m.pickLines(e))
	e.pick.plus = true
	noControl(t, "plus", h.m.pickLines(e))
	v.sc.Entries = []readmodel.ApprovalEntry{{Op: outbox.Op{Kind: outbox.KindUpdateTask, ApprovalSeq: 1, TaskGID: "t1", TaskName: evil,
		Payload: map[string]any{"assignee": "u1"}}, Before: map[string]any{"assignee": "u2"}}}
	v.people = map[string]string{"u1": evil, "u2": evil}
	noControl(t, "choosing", tableDrawn(h, v))
	e.pick, e.row = nil, nil
	noControl(t, "the table", tableDrawn(h, v))
}

// tableDrawn are the lines of the table that rewrites v, with the frame below for each row.
func tableDrawn(h *harness, v *approvalView) []string {
	v.table = &apvTable{}
	var out []string
	for _, r := range h.m.tableRows(v) {
		title, detail := h.m.tableDetail(v, r, 80)
		out = append(append(out, h.m.tableRowLine(v, r, false, tableWidths(80), 80), title), detail...)
	}
	return out
}

// The filter is limited to 64 characters, control keys are not typed into it, and the
// cursor stays inside the list whatever is typed.
func TestAttackPickFilterLimits(t *testing.T) {
	st := fixtureStore(t)
	h := storeHarness(t, st, 140, 50)
	e := &apvEdit{seq: 1, kind: outbox.KindUpdateTask, target: "t1", fields: []string{"assignee"},
		shown: app.EditDoc{"assignee": ""}, draft: app.EditDoc{"assignee": ""}, labels: map[string]string{}}
	e.pick = &apvPick{field: "assignee", typ: approval.TypePerson, opts: []readmodel.EditOption{{GID: "u1", Name: "a"}, {GID: "u2", Name: "b"}}}
	v := &approvalView{id: editApvID, edit: e}
	for range 100 {
		h.m.handleApvPickKey(v, "a")
	}
	if n := len([]rune(e.pick.filter)); n != 64 {
		t.Errorf("filter has %d characters", n)
	}
	for _, k := range []string{"\x1b", "\x00", "\x7f", "ctrl+a", "tab"} {
		before := e.pick.filter
		h.m.handleApvPickKey(v, k)
		if e.pick.filter != before && !strings.HasPrefix(k, "ctrl") {
			t.Errorf("key %q typed into the filter: %q", k, e.pick.filter)
		}
	}
	e.pick.filter = ""
	for range 5 {
		h.m.handleApvPickKey(v, "down")
	}
	if e.pick.cursor != 1 {
		t.Errorf("cursor = %d", e.pick.cursor)
	}
	for range 5 {
		h.m.handleApvPickKey(v, "up")
	}
	if e.pick.cursor != 0 {
		t.Errorf("cursor = %d", e.pick.cursor)
	}
	// enter on an empty result writes nothing and does not panic
	e.pick.filter = "zzzz"
	e.pick.cursor = 3
	if cmd := h.m.handleApvPickKey(v, "enter"); cmd != nil {
		t.Error("a command for an empty list")
	}
	// enter while loading
	e.pick.filter, e.pick.cursor, e.pick.loading = "", 0, true
	if cmd := h.m.handleApvPickKey(v, "enter"); cmd != nil {
		t.Error("a choice while loading")
	}
}
