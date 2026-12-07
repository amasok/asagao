package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// A field's token is what it was before comments got a token of their own (Issue #191):
// the SHA-256 of [version, task, account, [field, op, before, after]...], 20 hex digits.
func TestAttackFieldTokenUnchanged(t *testing.T) {
	b, err := json.Marshal([]any{"asagao-field-confirm/1", "t1", "me",
		[]any{"cf1", "set", "低", "高"}, []any{"cf2", "append", "a", "a b", " "}})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	want := hex.EncodeToString(sum[:])[:20]
	got := confirmToken("t1", "me", []FieldChange{
		{FieldGID: "cf1", Op: "set", before: "低", after: "高"},
		{FieldGID: "cf2", Op: "append", before: "a", after: "a b", Separator: " "},
	})
	if got != want {
		t.Errorf("field token %s, want %s", got, want)
	}
	if confirmHash(commentConfirmVersion, "t1", "me") == confirmHash(confirmVersion, "t1", "me") {
		t.Error("comment and field tokens share a version")
	}
}
