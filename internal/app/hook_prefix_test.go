package app

import "testing"

// With a prefix (asagao mcp --tool-prefix, Issue #258, design.md 4.2), the rules are looked
// up by what follows mcp__<server>__<prefix>, and a name without the prefix allows nothing.
func TestAllowLocalOnlyCallWithPrefix(t *testing.T) {
	rules := map[string]LocalOnlyRule{
		"create_task": {Flag: "local_only"},
		"link":        {Always: true},
	}
	local := map[string]any{"local_only": true}
	for _, tc := range []struct {
		name           string
		server, prefix string
		tool           string
		want           bool
	}{
		{"prefixed name, prefixed hook", "", "asagao_", "mcp__asana__asagao_create_task", true},
		{"server named", "work", "asagao_", "mcp__work__asagao_create_task", true},
		// design.md 4.3, row 1: the server has P, the hook does not
		{"no prefix in the hook", "", "", "mcp__asana__asagao_create_task", false},
		// row 2: the server has none, the hook has P
		{"no prefix in the name", "", "asagao_", "mcp__asana__create_task", false},
		// row 4: different values
		{"another prefix", "", "zz_", "mcp__asana__asagao_create_task", false},
		{"prefix twice", "", "asagao_", "mcp__asana__asagao_asagao_create_task", false},
		{"prefix after the tool", "", "asagao_", "mcp__asana__create_task_asagao_", false},
		{"prefix only", "", "asagao_", "mcp__asana__asagao_", false},
		{"prefix of another server", "", "asagao_", "mcp__other__asagao_create_task", false},
		{"server name with the prefix in it", "", "asagao_", "mcp__asana_asagao_create_task", false},
		{"upper case", "", "asagao_", "mcp__asana__ASAGAO_create_task", false},
		{"Always rule, prefixed", "", "p", "mcp__asana__plink", true},
		{"Always rule, unprefixed", "", "p", "mcp__asana__link", false},
	} {
		if got := AllowLocalOnlyCall(rules, tc.server, tc.prefix, tc.tool, local); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if AllowLocalOnlyCall(rules, "", "asagao_", "mcp__asana__asagao_create_task", map[string]any{"local_only": false}) {
		t.Error("the rule is still looked at with a prefix")
	}
	if AllowLocalOnlyCall(rules, "", "asagao_", "mcp__asana__asagao_create_task", nil) {
		t.Error("no input")
	}
}
