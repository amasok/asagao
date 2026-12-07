package store

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #187 (design 3.3): an append after a newline is queued with its separator, and an
// append folded into an unsent one keeps each text's separator.

func TestSetCustomFieldsAppendNewline(t *testing.T) {
	s := setupTextField(t) // cf4 is "A"
	ctx := context.Background()
	out, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B", Separator: "\n"}}, testNow)
	must(t, err)
	if out[0] != "A\nB" || fieldOf(t, s, "t1", "cf4").Value != "A\nB" {
		t.Fatalf("display = %q, field = %+v", out[0], fieldOf(t, s, "t1", "cf4"))
	}
	if p := setPayload(t, onlyOp(t, s)); !slices.Equal(p.Append, []string{"B"}) || !slices.Equal(p.AppendSeps, []string{"\n"}) {
		t.Fatalf("payload = %+v", p)
	}
	// After a newline, the same text with a space is there already.
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow)
	must(t, err)
	if p := setPayload(t, onlyOp(t, s)); len(p.Append) != 1 || p.Value != "A\nB" {
		t.Fatalf("payload after B again = %+v", p)
	}
	// A space after it: folded, each with its separator.
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "C"}}, testNow)
	must(t, err)
	if p := setPayload(t, onlyOp(t, s)); p.Value != "A\nB C" || !slices.Equal(p.Append, []string{"B", "C"}) ||
		!slices.Equal(p.AppendSeps, []string{"\n", " "}) {
		t.Fatalf("folded payload = %+v", p)
	}
}

func TestSetCustomFieldsAppendSpaceKeepsOldPayload(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	for _, add := range []string{"B", "C"} {
		_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: add, Separator: " "}}, testNow)
		must(t, err)
	}
	if p := setPayload(t, onlyOp(t, s)); p.Value != "A B C" || p.AppendSeps != nil {
		t.Fatalf("spaces only: payload = %+v (append_seps should be left out)", p)
	}
}

// A payload queued before Issue #187 has no append_seps: a newline folded after it pads
// the texts before with spaces.
func TestSetCustomFieldsAppendNewlineAfterOldPayload(t *testing.T) {
	s := setupTextField(t)
	ctx := context.Background()
	_, err := s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "B"}}, testNow)
	must(t, err)
	_, err = s.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf4", Append: "C", Separator: outbox.AppendSepNewline}}, testNow)
	must(t, err)
	if p := setPayload(t, onlyOp(t, s)); p.Value != "A B\nC" || !slices.Equal(p.AppendSeps, []string{" ", "\n"}) {
		t.Fatalf("payload = %+v", p)
	}
}
