package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/outbox"
)

// Attack tests for ResolveAppends, PlanFields and WriteFields (Issue #165).

func TestAttackResolveAppendsInputs(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	for name, in := range map[string]string{
		"C1":        "a\u0085b",
		"bidi":      "a‮b",
		"isolate":   "a⁦b",
		"invalid":   "a\xffb",
		"NUL":       "a\x00b",
		"tab":       "a\tb",
		"newline":   "a\n",
		"blank":     " 　",
		"1025 byte": strings.Repeat("x", outbox.MaxAppendBytes+1),
	} {
		var fe *app.FieldError
		if _, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"メモ欄": in}); !errors.As(err, &fe) || fe.Field != "append_custom_fields" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"nosuch": "x"}); err == nil {
		t.Error("unknown field: no error")
	}
	for _, name := range []string{"優先度", "見積もり", "担当者"} {
		if _, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{name: "x"}); !errors.Is(err, outbox.ErrAppendNotText) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// By gid too.
	if got, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"cf3": " x "}); err != nil || len(got) != 1 || got[0].Append != "x" {
		t.Errorf("by gid: %+v, %v", got, err)
	}
	if got, err := rel.ResolveAppends(e.ctx, "t1", "", nil); err != nil || got != nil {
		t.Errorf("empty: %+v, %v", got, err)
	}
	if _, err := rel.ResolveAppends(e.ctx, "local:zzz", "", map[string]string{"メモ欄": "x"}); err == nil {
		t.Error("a task that does not exist: no error")
	}
}

func TestAttackPlanAppendOverTheLimit(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	long := strings.Repeat("y", 1023) // "A" + " " + 1023 = 1025
	f, err := rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"メモ欄": long})
	e.must(err)
	var fe *app.FieldError
	if _, err := rel.PlanFields(e.ctx, "t1", f); !errors.As(err, &fe) {
		t.Fatalf("1025 characters planned: %v", err)
	}
	e.noOutbox()
	ok := strings.Repeat("y", 1022) // exactly 1024
	f, err = rel.ResolveAppends(e.ctx, "t1", "", map[string]string{"メモ欄": ok})
	e.must(err)
	p, err := rel.PlanFields(e.ctx, "t1", f)
	if err != nil || p.Confirm == "" {
		t.Fatalf("1024 characters: %+v, %v", p, err)
	}
}

func TestAttackConfirmTokenForms(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	flip := []byte(tok)
	if flip[19] == '0' {
		flip[19] = '1'
	} else {
		flip[19] = '0'
	}
	for name, bad := range map[string]string{
		"last digit": string(flip),
		"upper case": strings.ToUpper(tok) + "",
		"prefix 19":  tok[:19],
		"prefix 1":   tok[:1],
		"doubled":    tok + tok,
		"NUL":        tok + "\x00",
		"embedded":   tok[:10] + " " + tok[10:],
		"tab only":   "\t",
		"newline":    "\n",
	} {
		if name == "upper case" && strings.ToUpper(tok) == tok {
			continue // digits only
		}
		bad := bad
		if err := rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &bad); !errors.Is(err, app.ErrFieldConfirm) {
			t.Errorf("%s: %v", name, err)
		}
	}
	e.noOutbox()
	// Surrounding white space is trimmed, as a pasted token may carry some.
	padded := " " + tok + "\n"
	e.must(rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &padded))
	ops, err := e.st.ListOps(e.ctx)
	e.must(err)
	if len(ops) != 2 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestAttackConfirmTokenDoesNotDependOnInputOrder(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	fields := e.fields("t1", map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}, false)
	p1, err := rel.PlanFields(e.ctx, "t1", fields)
	e.must(err)
	rev := slices.Clone(fields)
	slices.Reverse(rev)
	p2, err := rel.PlanFields(e.ctx, "t1", rev)
	e.must(err)
	if p1.Confirm != p2.Confirm {
		t.Fatalf("tokens differ with the order: %q, %q", p1.Confirm, p2.Confirm)
	}
	e.must(rel.WriteFields(e.ctx, "t1", rev, &p1.Confirm))
}

func TestAttackConfirmWhenEveryChangeIsUnchanged(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations()
	sets, appends := map[string]any{"優先度": "高"}, map[string]string{"メモ欄": "A"}
	for _, tok := range []string{"", "x", strings.Repeat("0", 20)} {
		tok := tok
		if err := rel.WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &tok); !errors.Is(err, app.ErrFieldConfirm) {
			t.Errorf("token %q with nothing to change: %v", tok, err)
		}
	}
	e.noOutbox()
}

func TestAttackConfirmFirstFieldChangedMeanwhileWritesNothing(t *testing.T) {
	e := confirmEnv(t)
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	fields := e.fields("t1", sets, appends, false)
	e.must(e.setFields("t1", map[string]any{"優先度": "低"}, false)) // the TUI set the same value as planned
	before, _ := e.st.ListOps(e.ctx)
	if err := e.relations().WriteFields(e.ctx, "t1", fields, &tok); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	after, _ := e.st.ListOps(e.ctx)
	if len(after) != len(before) {
		t.Fatalf("ops %d -> %d", len(before), len(after))
	}
	if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A" {
		t.Fatalf("メモ欄 = %+v written although the other field changed", f)
	}
}

func TestAttackConfirmTokenTiedToTheTask(t *testing.T) {
	e := confirmEnv(t)
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	// Same values on a1: the token of t1 must not write a1.
	if err := e.relations().WriteFields(e.ctx, "a1", e.fields("a1", sets, appends, false), &tok); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	e.noOutbox()
}

func TestAttackConfirmTokenAfterAccountChange(t *testing.T) {
	e := confirmEnv(t)
	sets, appends := map[string]any{"優先度": "低"}, map[string]string{"メモ欄": "B"}
	tok := e.plan("t1", sets, appends).Confirm
	e.must(e.st.SetMeGID(e.ctx, "someone-else"))
	if err := e.relations().WriteFields(e.ctx, "t1", e.fields("t1", sets, appends, false), &tok); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	e.noOutbox()
}

func TestAttackConfirmTokenIsSetVersusAppend(t *testing.T) {
	e := confirmEnv(t)
	// The same before and after, by an append and by a set: different tokens.
	ap := e.plan("t1", nil, map[string]string{"メモ欄": "B"}).Confirm
	set := e.plan("t1", map[string]any{"メモ欄": "A B"}, nil).Confirm
	if ap == "" || ap == set {
		t.Fatalf("append %q, set %q", ap, set)
	}
	e.must(nil)
	if err := e.relations().WriteFields(e.ctx, "t1", e.fields("t1", map[string]any{"メモ欄": "A B"}, nil, false), &ap); !errors.Is(err, app.ErrFieldConfirm) {
		t.Fatalf("a set with an append's token: %v", err)
	}
}

func TestAttackConfirmTokenSurvivesJSONLookalikes(t *testing.T) {
	// Values that would run into each other if joined without structure.
	e := confirmEnv(t)
	seen := map[string]string{}
	for _, v := range []string{`B`, `B","x`, `B"],["cf3","append","A","A B`, "B\\", `B\"`, "あ"} {
		in := map[string]string{"メモ欄": v}
		f, err := e.relations().ResolveAppends(e.ctx, "t1", "", in)
		if err != nil {
			continue // refused inputs are fine
		}
		p, err := e.relations().PlanFields(e.ctx, "t1", f)
		e.must(err)
		if prev, dup := seen[p.Confirm]; dup {
			t.Fatalf("%q and %q share the token %q", prev, v, p.Confirm)
		}
		seen[p.Confirm] = v
	}
}
