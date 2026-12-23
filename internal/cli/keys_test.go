package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/tui"
)

// asagao keys says which set of keys is in use: verbs unless [ui] keymap says classic, and
// then when classic goes away (Issue #326).
func TestKeysTellsTheKeymap(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for keymap, want := range map[string]string{"": "今のキー集: verbs", "verbs": "今のキー集: verbs", "classic": "今のキー集: classic"} {
		cfg := settings.Default()
		cfg.UI.Keymap = keymap
		root := newRoot(&app{wiring: Wiring{
			MigrateLegacyDirs: func() error { return nil },
			LoadSettings:      func() (settings.Config, error) { return cfg, nil },
			Getenv:            func(k string) string { return map[string]string{"ASAGAO_LANG": "ja"}[k] },
		}})
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"keys"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("keymap %q: no %q in\n%s", keymap, want, out.String())
		}
		if ends := strings.Contains(out.String(), tui.ClassicEnds); ends != (keymap == "classic") {
			t.Errorf("keymap %q: says when classic ends: %v", keymap, ends)
		}
	}
}
