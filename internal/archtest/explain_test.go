package archtest

import (
	"slices"
	"testing"
)

// The user's own command of [explain] is run by the user only (Issue #445, explain-command
// design.md 1.4・7 章): from the TUI (o p) and the cli (asagao explain), put together by the
// wiring. internal/explain is in entryAdapters, which lets every entry point import it, so
// who imports it is listed here: the MCP server, asagao web and the Chrome extension's host
// get no way to run it. (The host's own list of imports, chromehostImports, refuses it too.)

const explainPkg = "internal/explain"

// explainImporters are the only packages that may import internal/explain.
var explainImporters = []string{"internal/cli", "internal/tui", "internal/wire"}

// explainOutsiders are the packages of g, other than allowed, that import internal/explain.
func explainOutsiders(g *graph, allowed []string) []string {
	var bad []string
	for _, p := range g.packages() {
		if !slices.Contains(allowed, p) && slices.Contains(g.pkgs[p].imports, explainPkg) {
			bad = append(bad, p)
		}
	}
	return bad
}

func TestOnlyTheTUIAndCLIRunExplain(t *testing.T) {
	report(t, explainOutsiders(loadModule(t), explainImporters),
		"packages that import internal/explain (only the TUI, the cli and the wiring run the command of [explain]; the MCP server, asagao web and the Chrome host get no tool for it):")
	if slices.Contains(chromehostImports, modulePath+explainPkg) {
		t.Errorf("chromehostImports lets the Chrome extension's host import %s", explainPkg)
	}
}

func TestOnlyTheTUIAndCLIRunExplainFinds(t *testing.T) {
	g := fakeGraph(map[string][]string{
		"internal/cli":        {explainPkg},
		"internal/wire":       {explainPkg},
		"internal/mcpserver":  {explainPkg},
		"internal/webui":      {"internal/app", explainPkg},
		"internal/chromehost": {explainPkg},
		"internal/tui":        {"internal/app"},
	}, nil)
	want := []string{"internal/chromehost", "internal/mcpserver", "internal/webui"}
	if got := explainOutsiders(g, explainImporters); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
