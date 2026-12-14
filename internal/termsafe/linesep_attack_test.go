package termsafe

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Issue #246 段 4: U+2028 and U+2029 (a line break to an agent or a JSON viewer, none to a
// terminal) are dropped on every path, the writer split at any byte, and in JSON text
// (raw, or written as an escape) too.
func TestLineSeparatorsDroppedEverywhere(t *testing.T) {
	in := "一行目 二行目 三行目"
	want := "一行目二行目三行目"
	if got := String(in); got != want {
		t.Fatalf("String = %q", got)
	}
	for cut := 1; cut < len(in); cut++ {
		var buf bytes.Buffer
		w := Writer(&buf)
		if _, err := w.Write([]byte(in[:cut])); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(in[cut:])); err != nil {
			t.Fatal(err)
		}
		if buf.String() != want {
			t.Fatalf("cut at %d: %q", cut, buf.String())
		}
	}
	var v struct{ S string }
	if err := Unmarshal([]byte(`{"S":"a b c"}`), &v); err != nil || v.S != "abc" {
		t.Fatalf("Unmarshal of an escape = %q, %v", v.S, err)
	}
	raw, _ := json.Marshal(struct{ S string }{"x y"})
	v.S = ""
	if err := Unmarshal(raw, &v); err != nil || v.S != "xy" {
		t.Fatalf("Unmarshal = %q, %v", v.S, err)
	}
}
