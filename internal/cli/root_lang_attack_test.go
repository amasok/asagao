package cli

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// decideLang: precedence and auto following the locale (English with none), with odd inputs.
func TestDecideLangAttack(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	for _, c := range []struct {
		name    string
		env     map[string]string
		setting string
		want    i18n.Lang
	}{
		{"nothing", map[string]string{}, "", i18n.En},
		{"setting en", map[string]string{}, "en", i18n.En},
		{"setting ja with no locale", map[string]string{}, "ja", i18n.Ja},
		{"env ja beats setting en", map[string]string{"ASAGAO_LANG": "ja"}, "en", i18n.Ja},
		{"env garbage falls to setting", map[string]string{"ASAGAO_LANG": "xx"}, "en", i18n.En},
		{"env garbage, auto, English locale", map[string]string{"ASAGAO_LANG": "xx", "LC_ALL": "en_US.UTF-8"}, "auto", i18n.En},
		{"env garbage, auto, Japanese locale", map[string]string{"ASAGAO_LANG": "xx", "LC_ALL": "ja_JP.UTF-8"}, "auto", i18n.Ja},
		{"LC_ALL en with empty setting", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "ja_JP.UTF-8"}, "", i18n.En},
		{"upper case setting is read", map[string]string{}, "EN", i18n.En},
	} {
		a := &app{wiring: Wiring{Getenv: func(k string) string { return c.env[k] }}}
		// start from the other language so a missing SetDefault shows
		i18n.SetDefault(i18n.Lang(1 - int(c.want)))
		a.lang = i18n.Lang(1 - int(c.want))
		cfg := settings.Default()
		cfg.UI.Language = c.setting
		a.decideLang(cfg)
		if a.lang != c.want || i18n.Default() != c.want {
			t.Errorf("%s: a.lang=%v Default=%v, want %v", c.name, a.lang, i18n.Default(), c.want)
		}
	}
}

// A second run (the same process, another decision) replaces the first.
func TestDecideLangTwice(t *testing.T) {
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	a := &app{wiring: Wiring{Getenv: func(k string) string { return "" }}}
	cfg := settings.Default()
	cfg.UI.Language = "en"
	a.decideLang(cfg)
	cfg.UI.Language = "ja"
	a.decideLang(cfg)
	if a.lang != i18n.Ja || i18n.Default() != i18n.Ja {
		t.Errorf("lang=%v Default=%v, want ja", a.lang, i18n.Default())
	}
}

// Under hook the settings are not read: [ui] language = "en" is ignored (the environment
// alone decides, by the locale when ASAGAO_LANG is not set).
func TestHookIgnoresSettingsLanguage(t *testing.T) {
	a, def := runLang(t, "en", map[string]string{"LANG": "ja_JP.UTF-8"}, true)
	if a.lang != i18n.Ja || def != i18n.Ja {
		t.Errorf("hook with [ui] language=en and LANG ja: lang=%v Default=%v, want ja", a.lang, def)
	}
	a, def = runLang(t, "ja", map[string]string{"LANG": "en_US.UTF-8"}, true)
	if a.lang != i18n.En || def != i18n.En {
		t.Errorf("hook with [ui] language=ja and LANG en: lang=%v Default=%v, want en", a.lang, def)
	}
	a, def = runLang(t, "ja", map[string]string{"ASAGAO_LANG": "en"}, true)
	if a.lang != i18n.En || def != i18n.En {
		t.Errorf("hook with ASAGAO_LANG=en: lang=%v Default=%v, want en", a.lang, def)
	}
}

// Under the root, a bad ASAGAO_LANG falls back to the setting.
func TestRootBadEnvFallsBack(t *testing.T) {
	a, _ := runLang(t, "en", map[string]string{"ASAGAO_LANG": "klingon"}, false)
	if a.lang != i18n.En {
		t.Errorf("lang = %v, want en", a.lang)
	}
}
