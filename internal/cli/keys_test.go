package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/tui"
)

// The keys that send and discard what waits (Issue #455) can be named in [keys], are listed,
// and a key they do not take is told of.
func TestKeysTellsTheKeysThatSend(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for _, tc := range []struct {
		lang string
		keys map[string]any
		want []string
	}{
		{"ja", nil, nil},
		{"ja", map[string]any{"waiting_send": "a", "waiting_discard": "d"}, nil},
		{"ja", map[string]any{"waiting_send": "e"}, []string{"[keys] waiting_send に「e」は使えません（使える字は y・a）"}},
		{"en", map[string]any{"waiting_discard": []any{"d", "q"}}, []string{`[keys] waiting_discard cannot be "q" (it takes x or d)`}},
	} {
		cfg := settings.Default()
		cfg.Keys = tc.keys
		keys, err := cfg.KeyBindings()
		if err != nil {
			t.Fatal(err)
		}
		if err := knownKeys(keys); err != nil {
			t.Errorf("%v: %v", tc.keys, err)
		}
		root := newRoot(&app{wiring: Wiring{
			MigrateLegacyDirs: func() error { return nil },
			LoadSettings:      func() (settings.Config, error) { return cfg, nil },
			Getenv:            func(k string) string { return map[string]string{"ASAGAO_LANG": tc.lang}[k] },
		}})
		var out, said bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&said)
		root.SetArgs([]string{"keys"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"waiting_send", "waiting_discard"} {
			if !strings.Contains(out.String(), id) {
				t.Errorf("%v: %s is not listed:\n%s", tc.keys, id, out.String())
			}
		}
		for _, want := range tc.want {
			if !strings.Contains(said.String(), want) {
				t.Errorf("%v: said %q, not %q", tc.keys, said.String(), want)
			}
		}
		if len(tc.want) == 0 && said.Len() > 0 {
			t.Errorf("%v: said %q", tc.keys, said.String())
		}
	}
	if err := knownKeys(map[string][]string{"waiting_sent": {"y"}}); err == nil {
		t.Error("an unknown name is taken")
	}
}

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
