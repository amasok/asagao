package gitrepo

import (
	"slices"
	"testing"
)

// git does not get Asana's secrets.
func TestEnvWithoutAsanaSecrets(t *testing.T) {
	t.Setenv("ASANA_TOKEN", "s")
	t.Setenv("ASANA_CLIENT_SECRET", "s")
	t.Setenv("LC_TIME", "C")
	e := env()
	if slices.Contains(e, "ASANA_TOKEN=s") || slices.Contains(e, "ASANA_CLIENT_SECRET=s") || !slices.Contains(e, "LC_TIME=C") {
		t.Errorf("%q", e)
	}
}
