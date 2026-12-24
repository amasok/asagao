package browser

import (
	"slices"
	"testing"
)

// The command that opens the browser (and the browser it starts) does not get Asana's
// secrets.
func TestCommandWithoutAsanaSecrets(t *testing.T) {
	t.Setenv("ASANA_TOKEN", "s")
	t.Setenv("DISPLAY", ":1")
	if e := command("open", "https://app.asana.com/").Env; slices.Contains(e, "ASANA_TOKEN=s") || !slices.Contains(e, "DISPLAY=:1") {
		t.Errorf("%q", e)
	}
}
