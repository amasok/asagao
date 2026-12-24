package github

import (
	"context"
	"os/exec"
	"testing"
)

// gh does not get Asana's secrets, and keeps its own.
func TestGHEnvironment(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip(err)
	}
	t.Setenv("ASANA_TOKEN", "asana")
	t.Setenv("ASANA_CLIENT_SECRET", "client")
	t.Setenv("GH_TOKEN", "gh")
	out, _, err := execRun(context.Background(), "sh", "-c", `printf %s "[$ASANA_TOKEN$ASANA_CLIENT_SECRET][$GH_TOKEN]"`)
	if err != nil || string(out) != "[][gh]" {
		t.Errorf("%q, %v", out, err)
	}
}
