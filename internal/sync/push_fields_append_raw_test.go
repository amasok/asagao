package sync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #165: an append is made again from Asana's value as Asana has it, not from the
// local value it was made from (which went through termsafe), even when the two compare
// the same.
func TestPushAppendKeepsAsanasRawValue(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A\rB") // cached as termsafe leaves it
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "C"})
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.pr != "A\rB C" {
		t.Fatalf("Asana has %q, want %q", a.pr, "A\rB C")
	}
}
