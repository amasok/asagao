package mcpserver

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// A searches.toml with 501 searches, or past 1 MiB, is an error of the tools that says what
// to fix; the file is not changed.
func TestAttackSavedSearchToolsLimits(t *testing.T) {
	many := make([]readmodel.SavedSearch, 501)
	for i := range many {
		many[i] = readmodel.SavedSearch{Name: fmt.Sprint("s", i)}
	}
	f := searchFile(t)
	if err := f.SaveSearches(many[:500]); err != nil {
		t.Fatal(err)
	}
	// 501 written past the app's check (the file layer has no count limit)
	if err := f.SaveSearches(many); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), Searches: f})
	for _, tool := range []struct {
		name string
		args map[string]any
	}{{"list_saved_searches", nil}, {"run_saved_search", map[string]any{"name": "s0"}}} {
		res := call(t, cs, tool.name, tool.args, nil)
		if msg := toolError(res); !strings.Contains(msg, "500") || !strings.Contains(msg, "searches rm") {
			t.Errorf("%s with 501: %q", tool.name, msg)
		}
	}

	big := searchFile(t)
	if err := os.WriteFile(big.Path, []byte(strings.Repeat("#", readmodel.MaxSearchesFileSize+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	cs = connect(t, &Server{app: wire.AgentUseCases(seed(t)), Searches: big})
	for _, name := range []string{"list_saved_searches", "run_saved_search"} {
		args := map[string]any(nil)
		if name == "run_saved_search" {
			args = map[string]any{"name": "a"}
		}
		if msg := toolError(call(t, cs, name, args, nil)); !strings.Contains(msg, "[[search]]") {
			t.Errorf("%s with a large file: %q", name, msg)
		}
	}

	long := searchFile(t)
	if err := os.WriteFile(long.Path, []byte("[[search]]\nname = \"a\"\nquery = \""+strings.Repeat("x", 1025)+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cs = connect(t, &Server{app: wire.AgentUseCases(seed(t)), Searches: long})
	if msg := toolError(call(t, cs, "run_saved_search", map[string]any{"name": "a"}, nil)); !strings.Contains(msg, "query") || !strings.Contains(msg, "1024") {
		t.Errorf("long value: %q", msg)
	}
}
