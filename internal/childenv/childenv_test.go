package childenv

import (
	"slices"
	"testing"
)

func TestWithout(t *testing.T) {
	got := Without([]string{"PATH=/bin", "ASANA_TOKEN=s", "asana_token=s", "ASANA_CLIENT_SECRET=a=b", "ASANA_TOKEN", "GH_TOKEN=g",
		"OP_SERVICE_ACCOUNT_TOKEN=o", "ASANA_CLIENT_ID=1", "ASANA_TOKENS=x", "=C:=x"})
	want := []string{"PATH=/bin", "GH_TOKEN=g", "OP_SERVICE_ACCOUNT_TOKEN=o", "ASANA_CLIENT_ID=1", "ASANA_TOKENS=x", "=C:=x"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestEnviron(t *testing.T) {
	t.Setenv("ASANA_TOKEN", "s")
	t.Setenv("GH_TOKEN", "g")
	if e := Environ(); slices.Contains(e, "ASANA_TOKEN=s") || !slices.Contains(e, "GH_TOKEN=g") {
		t.Errorf("%q", e)
	}
}
