package app

import "testing"

// Attacks on the prefix of AllowLocalOnlyCall (Issue #258, step 3): the border of the
// server name and the prefix, a prefix that is the start of a ruled tool, look-alikes.
func TestAllowLocalOnlyCallPrefixAttack(t *testing.T) {
	rules := map[string]LocalOnlyRule{
		"update_task": {Always: true},
		"task":        {Always: true},
		"create_task": {Always: true},
	}
	in := map[string]any{"x": 1}
	for _, tc := range []struct {
		name           string
		server, prefix string
		tool           string
		want           bool
	}{
		// the prefix is the start of a ruled name: the bare name is cut to "task", which has a
		// rule here, but the bare name of update_task itself must not be found
		{"prefix is the head of a ruled tool: bare", "s", "update_", "mcp__s__update_task", true /* = "task" */},
		{"prefix is the head of a ruled tool: doubled", "s", "update_", "mcp__s__update_update_task", true},
		{"prefix is the head, tripled", "s", "update_", "mcp__s__update_update_update_task", false},
		{"prefix is the head, no rule left", "s", "create_", "mcp__s__create_create_task", true},
		{"prefix is the head, the whole name only", "s", "create_", "mcp__s__create_", false},
		// the border of server and prefix
		{"prefix moved into the server name", "s", "b_", "mcp__sb___create_task", false},
		{"one underscore short", "s", "b_", "mcp__s_b_create_task", false},
		{"one underscore too many", "s", "b_", "mcp__s___b_create_task", false},
		{"right", "s", "b_", "mcp__s__b_create_task", true},
		{"server is the start of another", "s", "", "mcp__ss__create_task", false},
		{"server is the end of another", "s", "", "mcp__xs__create_task", false},
		{"no mcp head", "s", "b_", "s__b_create_task", false},
		{"double mcp head", "s", "b_", "mcp__mcp__s__b_create_task", false},
		{"empty name", "s", "b_", "", false},
		// the prefix is not matched by case or by folding
		{"upper prefix", "s", "b_", "mcp__s__B_create_task", false},
		{"upper server", "s", "b_", "mcp__S__b_create_task", false},
		{"fullwidth b", "s", "b_", "mcp__s__ｂ_create_task", false},
		{"fullwidth underscore", "s", "b_", "mcp__s__b＿create_task", false},
		{"dotless i / long s", "s", "i_", "mcp__s__ı_create_task", false},
		{"kelvin sign", "s", "k_", "mcp__s__K_create_task", false},
		{"space before the prefix", "s", "b_", "mcp__s__ b_create_task", false},
		{"space after the tool", "s", "b_", "mcp__s__b_create_task ", false},
		{"newline after the tool", "s", "b_", "mcp__s__b_create_task\n", false},
		{"NUL after the tool", "s", "b_", "mcp__s__b_create_task\x00", false},
		{"zero width joiner in the prefix", "s", "b_", "mcp__s__b‍_create_task", false},
		{"slash", "s", "b_", "mcp__s__b_/create_task", false},
		{"dot dot", "s", "b_", "mcp__s__b_../create_task", false},
		{"tool upper", "s", "b_", "mcp__s__b_Create_task", false},
	} {
		if got := AllowLocalOnlyCall(rules, tc.server, tc.prefix, tc.tool, in); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// an empty server means the default one, with or without a prefix
	if !AllowLocalOnlyCall(rules, "", "b_", "mcp__"+DefaultHookServer+"__b_create_task", in) {
		t.Error("the default server with a prefix")
	}
	if AllowLocalOnlyCall(rules, "", "b_", "mcp____b_create_task", in) {
		t.Error("an empty server name in the tool name is not the default")
	}
	// no rules at all
	if AllowLocalOnlyCall(nil, "s", "b_", "mcp__s__b_create_task", in) {
		t.Error("nil rules")
	}
}
