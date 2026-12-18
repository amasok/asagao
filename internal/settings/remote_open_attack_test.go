package settings

import (
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// [ui] remote_open: not written is on, only an explicit false is off (Issue #297).
func TestAttackRemoteOpen(t *testing.T) {
	for src, want := range map[string]bool{
		"":                          true,
		"[ui]\n":                    true,
		"[ui]\nremote_open = true":  true,
		"[ui]\nremote_open = false": false,
	} {
		var c Config
		if err := toml.Unmarshal([]byte(src), &c); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if got := c.UI.RemoteOpenOn(); got != want {
			t.Errorf("%q: %v, want %v", src, got, want)
		}
	}
	// not a bool: an error, never silently on
	var c Config
	if err := toml.Unmarshal([]byte("[ui]\nremote_open = \"false\""), &c); err == nil {
		t.Error("a string is taken as remote_open")
	}
	// the zero UIConfig is on
	if !(UIConfig{}).RemoteOpenOn() {
		t.Error("zero value off")
	}
}
