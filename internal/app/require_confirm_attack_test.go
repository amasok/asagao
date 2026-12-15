package app

import (
	"strings"
	"testing"
)

// Attacks on the hook's reading of a dry run (Issue #189): DuplicateKeys and the rule's
// DryRun, on inputs a reader could take differently.
func TestAttackDuplicateKeys(t *testing.T) {
	for _, tc := range []struct {
		json string
		dup  bool
	}{
		{`{}`, false},
		{`{"a":1}`, false},
		{`{"a":1,"a":1}`, true},
		{`{"a":1,"A":1}`, false}, // told apart by the case rule, not here
		{`{"a":{"b":1,"b":2}}`, true},
		{`{"a":[{"b":1},{"b":2}]}`, false}, // two objects, one key each
		{`{"a":[{"b":1,"b":2}]}`, true},
		{`[{"a":1,"a":2}]`, true},
		{`{"a":1,"a":2}`, true}, // the same key spelled by an escape
		{`{"dry_run":true,"dry_run":false}`, true},
		{`{"a":{"x":1},"b":{"x":1}}`, false},
		{`{"a":null,"a":null}`, true},
		{`{"":1,"":2}`, true},
		{`{"a":1}{"a":1}`, true}, // something after the value
		{`{"a":1} x`, true},
		{`{"a":1`, true},
		{`{"a":}`, true},
		{`{"a":1,}`, true},
		{`{a:1}`, true},
		{``, true},
		{` `, true},
		{`null`, false},
		{`"x"`, false},
		{`{"a":1}  `, false},
		{"\xef\xbb\xbf{\"a\":1}", true}, // a byte order mark is not JSON
		{`{"a":1e999999}`, false},
		{`{"a":"` + strings.Repeat("x", 1<<16) + `"}`, false},
	} {
		if got := DuplicateKeys([]byte(tc.json)); got != tc.dup {
			t.Errorf("DuplicateKeys(%.60q) = %v, want %v", tc.json, got, tc.dup)
		}
	}
	// a deep input is not a crash
	deep := strings.Repeat(`{"a":`, 5000) + `1` + strings.Repeat(`}`, 5000)
	if DuplicateKeys([]byte(deep)) {
		t.Error("a deep object without a key twice")
	}
}

func TestAttackDryRunRule(t *testing.T) {
	rules := map[string]LocalOnlyRule{"w": {DryRun: true}, "d": {Desk: []string{"gid"}}}
	allow := func(tool string, in map[string]any) bool {
		return AllowLocalOnlyCall(rules, "s", "", "mcp__s__"+tool, in)
	}
	for _, tc := range []struct {
		name string
		in   map[string]any
		want bool
	}{
		{"dry run", map[string]any{"dry_run": true}, true},
		{"dry run, other keys", map[string]any{"dry_run": true, "gid": "1", "x": map[string]any{"confirm": "t"}}, true},
		{"string true", map[string]any{"dry_run": "true"}, false},
		{"number", map[string]any{"dry_run": float64(1)}, false},
		{"false", map[string]any{"dry_run": false}, false},
		{"nil", map[string]any{"dry_run": nil}, false},
		{"list", map[string]any{"dry_run": []any{true}}, false},
		{"none", map[string]any{}, false},
		{"confirm", map[string]any{"dry_run": true, "confirm": "t"}, false},
		{"empty confirm", map[string]any{"dry_run": true, "confirm": ""}, false},
		{"null confirm", map[string]any{"dry_run": true, "confirm": nil}, false},
		{"Confirm", map[string]any{"dry_run": true, "Confirm": "t"}, false},
		{"CONFIRM", map[string]any{"dry_run": true, "CONFIRM": "t"}, false},
		{"Dry_Run", map[string]any{"dry_run": true, "Dry_Run": false}, false},
		{"only Dry_Run", map[string]any{"Dry_Run": true}, false},
		{"kelvin-free fold", map[string]any{"dry_run": true, "DRY_RUN": true}, false},
	} {
		if got := allow("w", tc.in); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// a tool without the rule is not widened by dry_run
	if allow("d", map[string]any{"dry_run": true, "gid": "1"}) {
		t.Error("dry_run allowed a tool whose rule has no DryRun")
	}
	if !allow("d", map[string]any{"gid": "desk:1"}) {
		t.Error("the desk rule is broken")
	}
	if allow("x", map[string]any{"dry_run": true}) {
		t.Error("a tool without a rule")
	}
}
