package mcpserver

import (
	"slices"
	"testing"
)

// hookPrefixInputs are inputs that make each rule of LocalOnlyHookRules allow (desk gids
// in every argument a rule looks at, the flag set, a dry run) or not.
func hookPrefixInputs() []map[string]any {
	const d = "desk:0123456789abcdef"
	return []map[string]any{
		{"gid": d, "project": d, "parent": d, "section": d, "task_gid": d, "local_only": true},
		{"local_only": true},
		{"gid": d},
		{"project": d, "name": "x"},
		{"gid": "1209", "text": "x", "dry_run": true},
		{"gid": "1209", "dry_run": true, "confirm": "x"},
		{"gid": "1209"},
		{"name": "v", "overwrite": true},
		{"after": 1042, "limit": 100}, // list_local_activity (Issue #267), list_task_changes (#279: never allowed)
		{},
	}
}

// With --tool-prefix (Issue #258, design.md 4.2), every tool of LocalOnlyHookRules is
// judged by its prefixed name as it is without the prefix, and a name without the prefix
// (or with another one) is never allowed.
func TestHookPrefixSameDecisionForEveryRule(t *testing.T) {
	p, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	other, err := ParseToolPrefix("zz_")
	if err != nil {
		t.Fatal(err)
	}
	allowedSome := 0
	for _, tool := range LocalOnlyHookTools() {
		for _, in := range hookPrefixInputs() {
			for _, server := range []string{"", "work"} {
				reg := server
				if reg == "" {
					reg = "asana"
				}
				want := AllowLocalOnlyCall(server, ToolPrefix{}, "mcp__"+reg+"__"+tool, in)
				if want {
					allowedSome++
				}
				if got := AllowLocalOnlyCall(server, p, "mcp__"+reg+"__asagao_"+tool, in); got != want {
					t.Errorf("%s %v server %q: prefixed %v, unprefixed %v", tool, in, server, got, want)
				}
				if AllowLocalOnlyCall(server, p, "mcp__"+reg+"__"+tool, in) {
					t.Errorf("%s %v: the name without the prefix is allowed", tool, in)
				}
				if AllowLocalOnlyCall(server, other, "mcp__"+reg+"__asagao_"+tool, in) {
					t.Errorf("%s %v: another prefix is allowed", tool, in)
				}
				if AllowLocalOnlyCall(server, ToolPrefix{}, "mcp__"+reg+"__asagao_"+tool, in) {
					t.Errorf("%s %v: a prefixed name is allowed by a hook without the prefix", tool, in)
				}
			}
		}
	}
	if allowedSome == 0 {
		t.Fatal("no input allowed anything: the test checks nothing")
	}
}

// A tool the hook has no rule for is not allowed by its prefixed name either, whatever the
// input (send_to_asana and the like stay asked).
func TestHookPrefixNoRuleNeverAllowed(t *testing.T) {
	p, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range slices.Concat(toolNameList, promptNameList) {
		if _, ok := LocalOnlyHookRules[tool]; ok {
			continue
		}
		for _, in := range hookPrefixInputs() {
			if AllowLocalOnlyCall("", p, "mcp__asana__asagao_"+tool, in) {
				t.Errorf("%s %v is allowed", tool, in)
			}
		}
	}
}
