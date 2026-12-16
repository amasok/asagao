package cli

import (
	"reflect"
	"testing"
)

// --field name=value of task create (Issue #280): split at the first "=", names trimmed,
// several options or people kept as one text with commas.
func TestParseFieldFlags(t *testing.T) {
	got, err := parseFieldFlags([]string{"タグ=A,B", " 見積 =3", "式=a=b"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"タグ": "A,B", "見積": "3", "式": "a=b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, bad := range [][]string{
		{"名前"},              // no "="
		{"名前="},             // no value
		{"名前= "},            // a blank value
		{"=値"},              // no name
		{"優先度=高", " 優先度=中"}, // the same name twice
	} {
		if _, err := parseFieldFlags(bad); err == nil {
			t.Errorf("parseFieldFlags(%q) should fail", bad)
		}
	}
	if got, err := parseFieldFlags(nil); err != nil || got != nil {
		t.Errorf("no --field: %v, %v", got, err)
	}
}
