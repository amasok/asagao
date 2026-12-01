package cli

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// #115 through the CLI: the limit is accepted, one more character is refused, and a
// refused write changes nothing.
func TestDeskLimitsAttackCLI(t *testing.T) {
	path := deskCLIEnv(t)
	out, _ := mustRun(t, "--json", "task", "create", strings.Repeat("名", desk.MaxNameLen), "--local-only")
	g := decode[writeResult](t, out).TaskGID
	before := len(deskTasks(t, path))
	for _, args := range [][]string{
		{"task", "create", strings.Repeat("名", desk.MaxNameLen+1), "--local-only"},
		{"task", "create", "n", "--local-only", "--notes", strings.Repeat("あ", desk.MaxTextLen+1)},
		{"project", "create", strings.Repeat("a", desk.MaxNameLen+1), "--local-only"},
		{"comment", "add", g, strings.Repeat("a", desk.MaxTextLen+1)},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%.40v... accepted", args)
		}
	}
	if n := len(deskTasks(t, path)); n != before {
		t.Errorf("tasks %d -> %d", before, n)
	}
	mustRun(t, "comment", "add", g, strings.Repeat("あ", desk.MaxTextLen))
}
