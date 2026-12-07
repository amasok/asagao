package sync

import (
	"context"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #187 (design 3.3): an append is made again from Asana's value with each text's
// separator; a payload without separators (queued before) appends after spaces.

func TestPushAppendNewlineToAsanasValue(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "C", Separator: "\n"})
	a.set("o1", "A\nB") // someone added B on a line of its own meanwhile
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.pr != "A\nB\nC" {
		t.Fatalf("Asana has %q, want %q", a.pr, "A\nB\nC")
	}
}

func TestPushAppendFoldedSeparators(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})                  // space (no append_seps)
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "C", Separator: "\n"}) // folded after it
	a.set("o1", "X")
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.pr != "X B\nC" {
		t.Fatalf("Asana has %q, want %q", a.pr, "X B\nC")
	}
}

// Asana's value has the text after a newline: an append after a space sends nothing.
func TestPushAppendSpaceFindsTextAfterNewline(t *testing.T) {
	a, s, st := newConfirmPush(t, "o1", "A")
	writeFields(t, st, readmodel.FieldWrite{FieldGID: "cf4", Append: "B"})
	a.set("o1", "A\nB")
	before := a.putCount()
	if _, err := s.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.pr != "A\nB" || a.putCount() != before {
		t.Fatalf("Asana has %q after %d puts; want it unchanged", a.pr, a.putCount()-before)
	}
}
