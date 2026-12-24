package tokenstore

import (
	"context"
	"slices"
	"testing"
)

// op does not get Asana's secrets, and keeps its own.
func TestOPWithoutAsanaSecrets(t *testing.T) {
	t.Setenv("ASANA_TOKEN", "s")
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "o")
	if e := opCommand(context.Background(), "item").Env; slices.Contains(e, "ASANA_TOKEN=s") || !slices.Contains(e, "OP_SERVICE_ACCOUNT_TOKEN=o") {
		t.Errorf("%q", e)
	}
}
