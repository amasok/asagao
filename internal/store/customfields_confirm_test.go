package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #165: SetCustomFieldsLocal (expect, unsent, folding appends) and the discard of a
// confirmed change whose value changed in Asana.

// setupTextField is setupFields with a text field "PR" (cf4) set to "A" on t1.
func setupTextField(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	ctx := context.Background()
	no := false
	must(t, s.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{CustomField: asana.CustomField{GID: "cf1", Name: "優先度", ResourceSubtype: CFEnum, EnumOptions: []asana.EnumOption{
			{GID: "o1", Name: "高"}, {GID: "o2", Name: "中"}, {GID: "o3", Name: "低", Enabled: &no}}}},
		{CustomField: asana.CustomField{GID: "cf4", Name: "PR", ResourceSubtype: CFText}},
		{CustomField: asana.CustomField{GID: "cf2", Name: "見積もり", ResourceSubtype: CFNumber}},
	}))
	must(t, s.UpsertTasks(ctx, []asana.Task{{GID: "t1", Name: "ソファを買う",
		Memberships: []asana.Membership{{Project: &asana.Ref{GID: "p1"}, Section: &asana.Ref{GID: "s1"}}},
		CustomFields: []asana.CustomField{priorityField("o1"),
			{GID: "cf4", Name: "PR", ResourceSubtype: CFText, TextValue: strp("A"), DisplayValue: strp("A")}}}}))
	return s
}

func setPayload(t *testing.T, op Op) outbox.SetCustomField {
	t.Helper()
	p, err := outbox.PayloadOf[outbox.SetCustomField](op)
	must(t, err)
	return p
}

func TestSetCustomFieldsAppend(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	out, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "  B "}}, testNow)
	must(t, err)
	if out[0] != "A B" || fieldOf(t, s, "t1", "cf4").Value != "A B" {
		t.Fatalf("display = %q, field = %+v", out[0], fieldOf(t, s, "t1", "cf4"))
	}
	op := onlyOp(t, s)
	if p := setPayload(t, op); p.Value != "A B" || len(p.Append) != 1 || p.Append[0] != "B" || p.Confirmed || op.Base["value"] != "A" {
		t.Fatalf("payload = %+v, base = %v", p, op.Base)
	}
	// The same text again: nothing changes, nothing more is queued.
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow)
	must(t, err)
	if p := setPayload(t, onlyOp(t, s)); len(p.Append) != 1 {
		t.Fatalf("payload after the same append = %+v", p)
	}
	// An append to an unsent append: its text goes after the first.
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "C"}}, testNow)
	must(t, err)
	op = onlyOp(t, s)
	if p := setPayload(t, op); p.Value != "A B C" || strings.Join(p.Append, ",") != "B,C" || op.Base["value"] != "A" {
		t.Fatalf("folded payload = %+v, base = %v", p, op.Base)
	}
}

func TestSetCustomFieldsAppendFolding(t *testing.T) {
	ctx := context.Background()
	t.Run("append onto a set is a set", func(t *testing.T) {
		s := setupTextField(t)
		_, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", "X", testNow)
		must(t, err)
		_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow)
		must(t, err)
		if p := setPayload(t, onlyOp(t, s)); p.Value != "X B" || len(p.Append) != 0 {
			t.Fatalf("payload = %+v", p)
		}
	})
	t.Run("set onto an append is a set", func(t *testing.T) {
		s := setupTextField(t)
		_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow)
		must(t, err)
		_, err = s.SetCustomFieldLocal(ctx, "t1", "cf4", "Y", testNow)
		must(t, err)
		if p := setPayload(t, onlyOp(t, s)); p.Value != "Y" || len(p.Append) != 0 {
			t.Fatalf("payload = %+v", p)
		}
	})
	t.Run("a change without a token onto a confirmed one is not confirmed", func(t *testing.T) {
		s := setupTextField(t)
		_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"}}, testNow)
		must(t, err)
		op := onlyOp(t, s)
		if p := setPayload(t, op); !p.Confirmed || p.Value != "o2" {
			t.Fatalf("confirmed payload = %+v", p)
		}
		_, err = s.SetCustomFieldLocal(ctx, "t1", "cf1", nil, testNow)
		must(t, err)
		op = onlyOp(t, s)
		if p := setPayload(t, op); p.Confirmed || p.Value != nil || op.Base["value"] != "o1" {
			t.Fatalf("folded payload = %+v, base %v", p, op.Base)
		}
	})
}

func TestSetCustomFieldsConfirmedChecksEveryFieldFirst(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	writes := []readmodel.FieldWrite{
		{FieldGID: "cf1", Value: nil, NewOptions: []string{"最優先"}, Confirmed: true, Expect: "o1"},
		{FieldGID: "cf4", Append: "B", Confirmed: true, Expect: "changed"}, // not its value
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow); !errors.Is(err, ErrFieldConfirm) {
		t.Fatalf("err = %v, want ErrFieldConfirm", err)
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("queued %+v (no option, no value)", ops)
	}
	if f := fieldOf(t, s, "t1", "cf1"); f.Value != "o1" || len(f.Options) != 2 {
		t.Fatalf("priority = %+v", f)
	}
	if f := fieldOf(t, s, "t1", "cf4"); f.Value != "A" {
		t.Fatalf("PR = %+v", f)
	}
	// With the values as they are, both are written, the option added first.
	writes[1].Expect = "A"
	out, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow)
	must(t, err)
	if out[0] != "最優先" || out[1] != "A B" {
		t.Fatalf("out = %q", out)
	}
	ops, _ := s.ListOps(ctx)
	if len(ops) != 3 || ops[0].Kind != OpCreateEnumOption {
		t.Fatalf("ops = %+v", ops)
	}
	for _, op := range ops[1:] {
		if p := setPayload(t, op); !p.Confirmed {
			t.Fatalf("not confirmed: %+v", p)
		}
	}
}

func TestSetCustomFieldsConfirmedRefusesUnsent(t *testing.T) {
	for _, state := range []string{"pending", "conflict", "sending"} {
		t.Run(state, func(t *testing.T) {
			s := setupTextField(t)
			ctx := context.Background()
			_, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", "X", testNow)
			must(t, err)
			op := onlyOp(t, s)
			_, err = s.db.ExecContext(ctx, "UPDATE outbox SET state = ? WHERE id = ?", state, op.ID)
			must(t, err)
			unsent, err := s.UnsentCustomFields(ctx, "t1")
			must(t, err)
			if !unsent["cf4"] || unsent["cf1"] {
				t.Fatalf("unsent = %v", unsent)
			}
			_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Value: "Y", Confirmed: true, Expect: "X"}}, testNow)
			if !errors.Is(err, ErrFieldConfirm) {
				t.Fatalf("err = %v", err)
			}
			if f := fieldOf(t, s, "t1", "cf4"); f.Value != "X" {
				t.Fatalf("PR = %+v", f)
			}
		})
	}
}

func TestSetCustomFieldsUnchangedStillChecked(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	// Unchanged (the value it has), but no longer the value confirmed: refused.
	_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"}}, testNow)
	if !errors.Is(err, ErrFieldConfirm) {
		t.Fatalf("err = %v", err)
	}
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o1"}}, testNow)
	must(t, err)
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
}

func TestSetCustomFieldsAppendRefusals(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	for name, w := range map[string]readmodel.FieldWrite{
		"not text": {FieldGID: "cf1", Append: "高"},
		"newline":  {FieldGID: "cf4", Append: "B\nC"},
		"too long": {FieldGID: "cf4", Append: strings.Repeat("x", outbox.MaxAppendBytes+1)},
		"bidi":     {FieldGID: "cf4", Append: "B" + string(rune(0x202e)) + "C"},
		"twice":    {FieldGID: "cf4", Append: "B"},
	} {
		writes := []readmodel.FieldWrite{w}
		if name == "twice" {
			writes = append(writes, w)
		}
		if _, err := s.SetCustomFieldsLocal(ctx, "t1", writes, testNow); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Append: "高"}}, testNow); !errors.Is(err, outbox.ErrAppendNotText) {
		t.Errorf("not text: %v", err)
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	// What Asana takes of a text field: 1024 characters with the append.
	_, err := s.SetCustomFieldLocal(ctx, "t1", "cf4", strings.Repeat("あ", 1020), testNow)
	must(t, err)
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "いうえ"}}, testNow); err != nil {
		t.Fatalf("1024 characters: %v", err)
	}
	if _, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "お"}}, testNow); err == nil {
		t.Fatal("1026 characters: no error")
	}
}

func TestDiscardChangedFieldOp(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o2", Confirmed: true, Expect: "o1"}}, testNow)
	must(t, err)
	op := onlyOp(t, s)
	d, err := s.DiscardChangedFieldOp(ctx, op.ID, "変わっていた", "o3", "低", testNow)
	must(t, err)
	if !d.BeforeChanged || d.Reason != "変わっていた" || d.TaskGID != "t1" {
		t.Fatalf("discard = %+v", d)
	}
	if ops, _ := s.ListOps(ctx); len(ops) != 0 {
		t.Fatalf("ops = %+v", ops)
	}
	if f := fieldOf(t, s, "t1", "cf1"); f.Value != "o3" || f.Display != "低" {
		t.Fatalf("priority = %+v, want Asana's", f)
	}
	pending, err := s.PendingDiscards(ctx)
	must(t, err)
	if len(pending) != 1 || pending[0].Reason != "変わっていた" {
		t.Fatalf("pending discards = %+v", pending)
	}
}
