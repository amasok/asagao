package app_test

import (
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Issue #187 (design 3.1-3.3): the separator of an append, in a dry run, its token and the
// write.

func (e *deskEnv) planSep(g, sep string, appends map[string]string) app.FieldPlan {
	e.t.Helper()
	rel := e.relations()
	fields, err := rel.ResolveAppends(e.ctx, g, sep, appends)
	e.must(err)
	p, err := rel.PlanFields(e.ctx, g, fields)
	e.must(err)
	return p
}

func TestFieldPlanAppendNewline(t *testing.T) {
	e := confirmEnv(t) // メモ欄 is "A"
	nl := e.planSep("t1", outbox.AppendSepNewline, map[string]string{"メモ欄": "B"})
	if c := nl.Changes[0]; c.After != "A\nB" || c.Separator != outbox.AppendSepNewline || c.Unchanged {
		t.Fatalf("newline change = %+v", c)
	}
	sp := e.planSep("t1", outbox.AppendSepSpace, map[string]string{"メモ欄": "B"})
	none := e.planSep("t1", "", map[string]string{"メモ欄": "B"})
	if c := sp.Changes[0]; c.After != "A B" || c.Separator != "" {
		t.Fatalf("space change = %+v", c)
	}
	// A space's token is the one an append had before Issue #187; a newline's is another.
	if sp.Confirm == "" || sp.Confirm != none.Confirm || nl.Confirm == sp.Confirm {
		t.Fatalf("tokens: space %q, none %q, newline %q", sp.Confirm, none.Confirm, nl.Confirm)
	}
	e.noOutbox()
}

func TestWriteFieldsAppendNewline(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	fields, err := rel.ResolveAppends(e.ctx, "t1", outbox.AppendSepNewline, map[string]string{"メモ欄": "B"})
	e.must(err)
	p, err := rel.PlanFields(e.ctx, "t1", fields)
	e.must(err)
	// The token of the space append does not write the newline one.
	spFields, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"メモ欄": "B"})
	e.must(err)
	sp, err := rel.PlanFields(e.ctx, "t1", spFields)
	e.must(err)
	if err := rel.WriteFields(e.ctx, "t1", fields, &sp.Confirm); err == nil {
		t.Fatal("the space's token wrote the newline append")
	}
	e.must(rel.WriteFields(e.ctx, "t1", fields, &p.Confirm))
	if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A\nB" {
		t.Fatalf("メモ欄 = %+v", f)
	}
}

func TestAppendSeparatorNames(t *testing.T) {
	for name, want := range map[string]string{"": " ", "space": " ", "newline": "\n"} {
		if got, err := app.AppendSeparator(name); err != nil || got != want {
			t.Errorf("AppendSeparator(%q) = %q, %v", name, got, err)
		}
	}
	for _, bad := range []string{"Newline", "tab", "\n", " ", "comma"} {
		if _, err := app.AppendSeparator(bad); err == nil {
			t.Errorf("AppendSeparator(%q) took it", bad)
		}
	}
	if app.AppendSeparatorName("\n") != "newline" || app.AppendSeparatorName(" ") != "space" || app.AppendSeparatorName("") != "space" {
		t.Error("AppendSeparatorName")
	}
}
