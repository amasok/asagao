package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/tui"
)

// asagao keys lists every action with its keys; settings that still say classic, the keys
// that went away in v0.22.0, work and are told so, and nothing is said otherwise.
func TestKeysTellsClassicIsGone(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for lang, gone := range map[string]string{
		"ja": "前のキー (classic) はなくなりました。設定の [ui] keymap の行は消してかまいません",
		"en": "The classic keys are gone: you can delete the [ui] keymap line of the settings",
	} {
		for _, keymap := range []string{"", "verbs", "classic"} {
			cfg := settings.Default()
			cfg.UI.Keymap = keymap
			root := newRoot(&app{wiring: Wiring{
				MigrateLegacyDirs: func() error { return nil },
				LoadSettings:      func() (settings.Config, error) { return cfg, nil },
				Getenv:            func(k string) string { return map[string]string{"ASAGAO_LANG": lang}[k] },
			}})
			var out bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&out)
			root.SetArgs([]string{"keys"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if told := strings.Contains(out.String(), gone); told != (keymap == "classic") {
				t.Errorf("%s, keymap %q: told %v:\n%s", lang, keymap, told, out.String())
			}
			if keymap != "classic" && strings.Contains(out.String(), "classic") {
				t.Errorf("%s, keymap %q: names classic:\n%s", lang, keymap, out.String())
			}
			lines := map[string]string{}
			for _, l := range strings.Split(out.String(), "\n") {
				if f := strings.Fields(l); len(f) > 1 {
					lines[f[0]] = strings.Join(f[1:], " ")
				}
			}
			for _, k := range tui.DefaultKeys() {
				if lines[k.ID] != k.Keys {
					t.Errorf("%s, keymap %q: %s has %q, want %q", lang, keymap, k.ID, lines[k.ID], k.Keys)
				}
			}
		}
	}
}
