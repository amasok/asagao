package mcpserver

import "testing"

// A prefix that is the start of a ruled tool's own name (update_, add_local_, ...): the bare
// name of the tool is cut to what is left of it, so it must be allowed only when that is
// itself a ruled tool. Every valid prefix of every ruled name is tried (Issue #258).
func TestHookPrefixIsHeadOfRuledTool(t *testing.T) {
	const d = "desk:0123456789abcdef"
	inputs := append(hookPrefixInputs(), map[string]any{"gid": d, "project": d, "parent": d, "section": d, "local_only": true, "dry_run": true})
	tried := 0
	for _, tool := range LocalOnlyHookTools() {
		for n := 1; n < len(tool); n++ {
			p, err := ParseToolPrefix(tool[:n])
			if err != nil || p.String() == "" {
				continue
			}
			rest := tool[n:]
			_, restRuled := LocalOnlyHookRules[rest]
			for _, in := range inputs {
				tried++
				bare := AllowLocalOnlyCall("", p, "mcp__asana__"+tool, in)
				if !restRuled && bare {
					t.Errorf("prefix %q: the bare %s is allowed with %v", p.String(), tool, in)
				}
				if restRuled {
					want := AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__"+rest, in)
					if bare != want {
						t.Errorf("prefix %q: the bare %s is %v, %s without the prefix is %v", p.String(), tool, bare, rest, want)
					}
				}
				// the public name is judged as the internal one
				want := AllowLocalOnlyCall("", ToolPrefix{}, "mcp__asana__"+tool, in)
				if got := AllowLocalOnlyCall("", p, "mcp__asana__"+p.Public(tool), in); got != want {
					t.Errorf("prefix %q: %s public %v, internal %v, %v", p.String(), tool, got, want, in)
				}
			}
		}
	}
	if tried == 0 {
		t.Fatal("tried nothing")
	}
}

// The hook never allows a tool without a rule, whatever the prefix is made of (the
// colliding prefixes are refused by ParseToolPrefix, so they never get here).
func TestHookPrefixNoRuleStaysAsked(t *testing.T) {
	if _, err := ParseToolPrefix("un"); err == nil {
		t.Fatal("un makes unlink_pull_request of link_pull_request")
	}
	for _, v := range []string{"asagao_", "x", "update_", "send_"} {
		p, err := ParseToolPrefix(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"send_to_asana", "delete_local_project", "copy_to_local", "delete_view", "sync", "get_context", ""} {
			for _, in := range hookPrefixInputs() {
				if AllowLocalOnlyCall("", p, "mcp__asana__"+v+name, in) {
					t.Errorf("%q %q %v allowed", v, name, in)
				}
			}
		}
	}
}
