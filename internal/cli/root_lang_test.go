package cli

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// runLang runs a command that does nothing under the root (or under hook) with the
// settings and environment given, and returns the language the root decided.
func runLang(t *testing.T, language string, env map[string]string, underHook bool) (*app, i18n.Lang) {
	t.Helper()
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	w := Wiring{
		MigrateLegacyDirs: func() error { return nil },
		LoadSettings: func() (settings.Config, error) {
			cfg := settings.Default()
			cfg.UI.Language = language
			return cfg, nil
		},
	}
	if env != nil {
		w.Getenv = func(k string) string { return env[k] }
	}
	a := &app{wiring: w}
	root := newRoot(a)
	parent := root
	if underHook {
		for _, c := range root.Commands() {
			if c.Name() == "hook" {
				parent = c
			}
		}
	}
	var ran bool
	parent.AddCommand(&cobra.Command{Use: "noop", RunE: func(*cobra.Command, []string) error {
		ran = true
		return nil
	}})
	args := []string{"noop"}
	if underHook {
		args = []string{"hook", "noop"}
	}
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("the command did not run")
	}
	return a, i18n.Default()
}

func TestRootDecidesLanguage(t *testing.T) {
	cases := []struct {
		name     string
		language string
		env      map[string]string
		want     i18n.Lang
	}{
		{"ASAGAO_LANG en", "", map[string]string{"ASAGAO_LANG": "en"}, i18n.En},
		{"ASAGAO_LANG beats language ja", "ja", map[string]string{"ASAGAO_LANG": "en"}, i18n.En},
		{"language en", "en", map[string]string{}, i18n.En},
		{"language ja with LANG en", "ja", map[string]string{"LANG": "en_US.UTF-8"}, i18n.Ja},
		{"auto follows LANG en", "auto", map[string]string{"LANG": "en_US.UTF-8"}, i18n.En},
		{"auto follows LANG ja", "auto", map[string]string{"LANG": "ja_JP.UTF-8"}, i18n.Ja},
		{"empty follows LC_ALL ja", "", map[string]string{"LC_ALL": "ja_JP.UTF-8", "LANG": "C"}, i18n.Ja},
		{"auto with no locale is English", "auto", map[string]string{}, i18n.En},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, def := runLang(t, c.language, c.env, false)
			if a.lang != c.want {
				t.Errorf("a.lang = %v, want %v", a.lang, c.want)
			}
			if def != c.want {
				t.Errorf("i18n.Default() = %v, want %v", def, c.want)
			}
		})
	}
}

// With no Wiring.Getenv, the root reads the process's environment.
func TestRootReadsTheEnvironment(t *testing.T) {
	t.Setenv("ASAGAO_LANG", "en")
	a, def := runLang(t, "ja", nil, false)
	if a.lang != i18n.En || def != i18n.En {
		t.Errorf("a.lang = %v, Default = %v, want en", a.lang, def)
	}
}

// hook replaces the root's PersistentPreRunE (it reads no settings) but still decides the
// language, from the environment.
func TestHookDecidesLanguage(t *testing.T) {
	a, def := runLang(t, "ja", map[string]string{"ASAGAO_LANG": "en"}, true)
	if a.lang != i18n.En || def != i18n.En {
		t.Errorf("a.lang = %v, Default = %v, want en", a.lang, def)
	}
}
