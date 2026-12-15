package app

import "testing"

// Issue #255: an Always rule with Unless allows a call only when none of the Unless
// arguments is given as anything but the JSON boolean false, and no key differs from
// one of them only in case.
func TestAlwaysUnlessAttack(t *testing.T) {
	rules := map[string]LocalOnlyRule{
		"save":  {Always: true, Unless: []string{"overwrite"}},
		"multi": {Always: true, Unless: []string{"a", "b"}},
		"plain": {Always: true},
	}
	for _, tc := range []struct {
		name string
		tool string
		in   map[string]any
		want bool
	}{
		{"absent", "save", map[string]any{"name": "v"}, true},
		{"false", "save", map[string]any{"overwrite": false}, true},
		{"true", "save", map[string]any{"overwrite": true}, false},
		{"null", "save", map[string]any{"overwrite": nil}, false},
		{"string false", "save", map[string]any{"overwrite": "false"}, false},
		{"empty string", "save", map[string]any{"overwrite": ""}, false},
		{"zero number", "save", map[string]any{"overwrite": float64(0)}, false},
		{"empty list", "save", map[string]any{"overwrite": []any{}}, false},
		{"empty object", "save", map[string]any{"overwrite": map[string]any{}}, false},
		{"list with false", "save", map[string]any{"overwrite": []any{false}}, false},
		{"Overwrite false", "save", map[string]any{"Overwrite": false}, false},
		{"OVERWRITE true", "save", map[string]any{"OVERWRITE": true}, false},
		{"false plus Overwrite", "save", map[string]any{"overwrite": false, "Overwrite": false}, false},
		{"true plus other case", "save", map[string]any{"overwrite": false, "oVeRwRiTe": true}, false},
		{"prefix is not the key", "save", map[string]any{"overwrite_all": true}, true},
		{"multi: first", "multi", map[string]any{"a": true}, false},
		{"multi: second", "multi", map[string]any{"b": "x"}, false},
		{"multi: both false", "multi", map[string]any{"a": false, "b": false}, true},
		{"multi: other case of one", "multi", map[string]any{"a": false, "B": false}, false},
		{"no Unless", "plain", map[string]any{"overwrite": true}, true},
		{"empty input", "save", map[string]any{}, true},
	} {
		if got := AllowLocalOnlyCall(rules, "", "", "mcp__asana__"+tc.tool, tc.in); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if AllowLocalOnlyCall(rules, "", "", "mcp__asana__save", nil) {
		t.Error("nil input allowed")
	}
	if AllowLocalOnlyCall(rules, "", "", "mcp__other__save", map[string]any{}) {
		t.Error("another server's tool allowed")
	}
}

// A key given twice is refused by DuplicateKeys before the rule looks.
func TestUnlessWithDuplicateKeysJSON(t *testing.T) {
	if !DuplicateKeys([]byte(`{"overwrite":false,"overwrite":true}`)) {
		t.Fatal("duplicate not found")
	}
}
