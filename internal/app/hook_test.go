package app

import "testing"

func TestAllowLocalOnlyCallFollowsTheGivenRules(t *testing.T) {
	rules := map[string]LocalOnlyRule{
		"make": {Flag: "local_only", Desk: []string{"parent"}},
		"move": {Desk: []string{"gid"}, DeskOrAbsent: []string{"to"}},
		"none": {},
	}
	for _, tc := range []struct {
		tool string
		in   map[string]any
		want bool
	}{
		{"make", map[string]any{"local_only": true}, true},
		{"make", map[string]any{"local_only": "true"}, false},
		{"make", map[string]any{"parent": "desk:1"}, true},
		{"make", map[string]any{"parent": "123"}, false},
		{"move", map[string]any{"gid": "desk:1"}, true},
		{"move", map[string]any{"gid": "desk:1", "to": ""}, true},
		{"move", map[string]any{"gid": "desk:1", "to": "desk:2"}, true},
		{"move", map[string]any{"gid": "desk:1", "to": "123"}, false},
		{"move", map[string]any{"gid": "123"}, false},
		{"move", map[string]any{"gid": []any{"desk:1"}}, false},
		{"none", map[string]any{"gid": "desk:1"}, false}, // a rule with nothing allows nothing
		{"other", map[string]any{"gid": "desk:1"}, false},
	} {
		if got := AllowLocalOnlyCall(rules, "", "", "mcp__asana__"+tc.tool, tc.in); got != tc.want {
			t.Errorf("%s %v = %v, want %v", tc.tool, tc.in, got, tc.want)
		}
	}
	if AllowLocalOnlyCall(rules, "work", "", "mcp__asana__move", map[string]any{"gid": "desk:1"}) {
		t.Error("another server's tool must not be allowed")
	}
	if !AllowLocalOnlyCall(rules, "work", "", "mcp__work__move", map[string]any{"gid": "desk:1"}) {
		t.Error("the server's own name")
	}
	if AllowLocalOnlyCall(rules, "", "", "mcp__asana__move", nil) {
		t.Error("no input")
	}
}
