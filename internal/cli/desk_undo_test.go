package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a change replaced (Issue #329) is in nothing the CLI writes.
func TestDeskCLIHasNoBefore(t *testing.T) {
	deskCLIEnv(t)
	const before, after = "2031-03-07", "2031-04-08"
	out, _ := mustRun(t, "--json", "task", "create", "手順", "--local-only", "--due", before)
	g := decode[writeResult](t, out).TaskGID
	mustRun(t, "--json", "task", "due", g, after)
	file := filepath.Join(t.TempDir(), "x.json")
	mustRun(t, "local", "export", "--output", file)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	asJSON, _ := mustRun(t, "--json", "local", "activity")
	lines, _ := mustRun(t, "local", "activity")
	if !strings.Contains(asJSON, "update_task") || !strings.Contains(string(b), after) {
		t.Fatalf("no change to look at:\n%s\n%s", asJSON, b)
	}
	for what, s := range map[string]string{"local export": string(b), "local activity --json": asJSON, "local activity": lines} {
		if strings.Contains(s, before) || strings.Contains(s, "after_hash") || strings.Contains(s, `"before"`) {
			t.Errorf("%s has what it was before:\n%s", what, s)
		}
	}
}
