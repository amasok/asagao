package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Attack tests for SetCustomFieldsLocal (Issue #165, design 2.3 and 3.3).

func TestAttackConfirmedOneFieldChangedWritesNothing(t *testing.T) {
	// Either field of the two being the one that changed refuses the whole write.
	for name, writes := range map[string][]readmodel.FieldWrite{
		"first right, second wrong": {
			{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"},
			{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "stale"},
		},
		"first wrong, second right": {
			{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o3"},
			{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "A"},
		},
		"expect nil but the field has a value": {
			{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: nil},
		},
		"expect a value but the field is empty": {
			{FieldGID: "cf2", Value: 3.0, Confirmed: true, Expect: 1.0},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := setupTextField(t)
			ctx := context.Background()
			if _, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow); !errors.Is(err, ErrFieldConfirm) {
				t.Fatalf("err = %v", err)
			}
			if ops, _ := s.ListOps(ctx); len(ops) != 0 {
				t.Fatalf("ops = %+v", ops)
			}
			if f := fieldOf(t, s, "t1", "cf1"); f.Value != "o1" {
				t.Fatalf("優先度 = %+v", f)
			}
			if f := fieldOf(t, s, "t1", "cf4"); f.Value != "A" {
				t.Fatalf("PR = %+v", f)
			}
		})
	}
}

func TestAttackConfirmedExpectNilOnEmptyField(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf2", Value: 3.0, Confirmed: true, Expect: nil}}, testNow); err != nil {
		t.Fatal(err)
	}
	if p := setPayload(t, onlyOp(t, s)); !p.Confirmed || p.Value != 3.0 {
		t.Fatalf("payload = %+v", p)
	}
}

func TestAttackConfirmedUnsentFieldOtherFieldRightStillNothing(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", "X", testNow); err != nil {
		t.Fatal(err)
	}
	writes := []readmodel.FieldWrite{
		{FieldGID: "cf1", Value: nil, NewOptions: []string{"最優先"}, Confirmed: true, Expect: "o1"},
		{FieldGID: "cf4", Value: "Y", Confirmed: true, Expect: "X"}, // unsent
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow); !errors.Is(err, ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	ops, _ := s.ListOps(ctx)
	if len(ops) != 1 || ops[0].Kind != OpSetCustomField {
		t.Fatalf("ops = %+v (only the earlier set; no create_enum_option)", ops)
	}
}

func TestAttackUnconfirmedIgnoresExpectAndUnsent(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", "X", testNow); err != nil {
		t.Fatal(err)
	}
	// Without a token a stale Expect means nothing, and unsent changes fold.
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Value: "Y", Expect: "zzz"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if p := setPayload(t, onlyOp(t, s)); p.Value != "Y" || p.Confirmed {
		t.Fatalf("payload = %+v", p)
	}
}

func TestAttackAppendIntoConflictOp(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow); err != nil {
		t.Fatal(err)
	}
	op := onlyOp(t, s)
	if err := s.MarkOpConflict(ctx, op.ID, map[string]any{"value": "A Z", "display": "A Z"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "C"}}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := s.ListOps(ctx)
	if len(ops) != 1 {
		t.Fatalf("ops = %+v", ops)
	}
	p := setPayload(t, ops[0])
	if p.Confirmed || !strings.HasSuffix(p.Value.(string), "C") || !strings.Contains(p.Value.(string), "B") {
		t.Fatalf("payload after append into a conflict = %+v (state %s)", p, ops[0].State)
	}
	// Whatever the fold made, it must never be a confirmed change.
	if f := fieldOf(t, s, "t1", "cf4"); f.Value != p.Value {
		t.Fatalf("cache %v != payload %v", f.Value, p.Value)
	}
}

func TestAttackConfirmedSetThenPlainAppendIsNotConfirmed(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Value: "X", Confirmed: true, Expect: "A"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow); err != nil {
		t.Fatal(err)
	}
	op := onlyOp(t, s)
	if p := setPayload(t, op); p.Confirmed || p.Value != "X B" || len(p.Append) != 0 || op.Base["value"] != "A" {
		t.Fatalf("payload = %+v, base %v", p, op.Base)
	}
}

func TestAttackConfirmedAppendThenPlainAppendKeepsBothTexts(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "A"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "C"}}, testNow); err != nil {
		t.Fatal(err)
	}
	p := setPayload(t, onlyOp(t, s))
	if p.Confirmed {
		t.Fatalf("a plain append folded into a confirmed one stays confirmed: %+v", p)
	}
	if p.Value != "A B C" || strings.Join(p.Append, ",") != "B,C" {
		t.Fatalf("payload = %+v", p)
	}
}

func TestAttackAppendThenSetBackToBaseRemovesOp(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", "A", testNow); err != nil {
		t.Fatal(err)
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestAttackAppendToEmptyValue(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", nil, testNow); err != nil {
		t.Fatal(err)
	}
	// back to empty for a text field is a clear: the op holds nil
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "  B  "}}, testNow); err != nil {
		t.Fatal(err)
	}
	if p := setPayload(t, onlyOp(t, s)); p.Value != "B" {
		t.Fatalf("payload = %+v", p)
	}
}

func TestAttackAppendRejectedInputsLeaveNothing(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	for name, in := range map[string]string{
		"C1":      "a\u0085b",
		"bidi":    "a⁧b",
		"invalid": "a\xffb",
		"NUL":     "a\x00b",
		"blank":   " 　 ",
	} {
		if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: in}}, testNow); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestAttackLaterFailureRollsBackEarlierOptions(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	writes := []readmodel.FieldWrite{
		{FieldGID: "cf1", NewOptions: []string{"最優先"}},
		{FieldGID: "cf4", Append: strings.Repeat("x", outbox.MaxAppendBytes+1)},
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow); err == nil {
		t.Fatal("no error")
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v: the option stays queued after a failure", ops)
	}
	if f := fieldOf(t, s, "t1", "cf1"); f.Value != "o1" {
		t.Fatalf("優先度 = %+v", f)
	}
}

func TestAttackAppendSizeAtTheLimitWithExistingText(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	// "A" + " " + 1022 = 1024 characters: allowed; one more: refused, nothing queued.
	ok := strings.Repeat("y", 1022)
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: ok}}, testNow); err != nil {
		t.Fatalf("1024 characters: %v", err)
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "z"}}, testNow); err == nil {
		t.Fatal("1026 characters accepted by a folded append")
	}
	if p := setPayload(t, onlyOp(t, s)); len([]rune(p.Value.(string))) != 1024 || len(p.Append) != 1 {
		t.Fatalf("payload = %d runes, %v", len([]rune(p.Value.(string))), p.Append)
	}
}

func TestAttackDiscardChangedFieldOpKeepsOtherOps(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{
		{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"},
		{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "A"},
	}, testNow); err != nil {
		t.Fatal(err)
	}
	ops, _ := s.ListOps(ctx)
	var pri, memo Op
	for _, op := range ops {
		if setPayload(t, op).Field == "cf1" {
			pri = op
		} else {
			memo = op
		}
	}
	if _, err := s.DiscardChangedFieldOp(ctx, pri.ID, "r", "o3", "低", testNow); err != nil {
		t.Fatal(err)
	}
	rest, _ := s.ListOps(ctx)
	if len(rest) != 1 || rest[0].ID != memo.ID {
		t.Fatalf("ops = %+v", rest)
	}
	if f := fieldOf(t, s, "t1", "cf1"); f.Value != "o3" {
		t.Fatalf("優先度 = %+v", f)
	}
	if f := fieldOf(t, s, "t1", "cf4"); f.Value != "A B" {
		t.Fatalf("PR = %+v: the other op's value must stay", f)
	}
	// Not a custom field op, and a missing one.
	if _, err := s.DiscardChangedFieldOp(ctx, 99999, "r", nil, "", testNow); err == nil {
		t.Fatal("missing op: no error")
	}
}

func TestAttackDiscardChangedFieldOpSendingState(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"}}, testNow); err != nil {
		t.Fatal(err)
	}
	op := onlyOp(t, s)
	if ok, err := s.BeginSend(ctx, op.ID, testNow); err != nil || !ok {
		t.Fatalf("begin: %v %v", ok, err)
	}
	d, err := s.DiscardChangedFieldOp(ctx, op.ID, "r", nil, "", testNow)
	if err != nil || !d.BeforeChanged {
		t.Fatalf("discard = %+v, %v", d, err)
	}
	if f := fieldOf(t, s, "t1", "cf1"); f.Value != nil {
		t.Fatalf("cleared in Asana, cache = %+v", f)
	}
}
