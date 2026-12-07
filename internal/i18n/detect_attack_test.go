package i18n

import "testing"

// Detect's auto: the locale names a language needs to be read the way setlocale(3) names
// are written (case, separators, modifiers), without taking a longer language code for ja.
func TestDetectLocaleBoundariesAttack(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want Lang
	}{
		{"upper case JA_JP", map[string]string{"LANG": "JA_JP.UTF-8"}, Ja},
		{"mixed case Ja", map[string]string{"LANG": "Ja"}, Ja},
		{"JA-jp", map[string]string{"LANG": "JA-jp"}, Ja},
		{"spaces around", map[string]string{"LANG": "  ja_JP.UTF-8\t"}, Ja},
		{"ja@modifier", map[string]string{"LANG": "ja@euro"}, Ja},
		{"ja@modifier with territory after", map[string]string{"LANG": "ja@x_y"}, Ja},
		{"ja dot", map[string]string{"LANG": "ja."}, Ja},
		{"ja dash only", map[string]string{"LANG": "ja-"}, Ja},
		{"ja underscore only", map[string]string{"LANG": "ja_"}, Ja},
		{"ja.UTF-8@x", map[string]string{"LANG": "ja.UTF-8@x"}, Ja},
		{"jam_JM", map[string]string{"LANG": "jam_JM"}, En},
		{"jav (Javanese)", map[string]string{"LANG": "jv_ID"}, En},
		{"jaa", map[string]string{"LANG": "jaa"}, En},
		{"j alone", map[string]string{"LANG": "j"}, En},
		{"en_JA (ja is the territory)", map[string]string{"LANG": "en_JA"}, En},
		{"en-ja", map[string]string{"LANG": "en-ja"}, En},
		{"_ja", map[string]string{"LANG": "_ja"}, En},
		{".ja", map[string]string{"LANG": ".ja"}, En},
		{"C.UTF-8", map[string]string{"LANG": "C.UTF-8"}, En},
		{"C.UTF-8 in LC_ALL hides a Japanese LANG", map[string]string{"LC_ALL": "C.UTF-8", "LANG": "ja_JP.UTF-8"}, En},
		{"POSIX in LC_MESSAGES hides a Japanese LANG", map[string]string{"LC_MESSAGES": "POSIX", "LANG": "ja_JP.UTF-8"}, En},
		{"blank LC_ALL falls to LC_MESSAGES", map[string]string{"LC_ALL": "   ", "LC_MESSAGES": "ja_JP.UTF-8", "LANG": "C"}, Ja},
		{"blank LC_ALL and LC_MESSAGES fall to LANG", map[string]string{"LC_ALL": " \t", "LC_MESSAGES": "", "LANG": "ja"}, Ja},
		{"all blank", map[string]string{"LC_ALL": " ", "LC_MESSAGES": " ", "LANG": " "}, En},
		{"LC_CTYPE alone, Japanese", map[string]string{"LC_CTYPE": "ja_JP.UTF-8"}, En},
		{"LC_CTYPE does not beat a LANG in English", map[string]string{"LC_CTYPE": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, En},
		{"LC_CTYPE does not beat a LANG in Japanese", map[string]string{"LC_CTYPE": "C", "LANG": "ja_JP.UTF-8"}, Ja},
		{"LANGUAGE is not read", map[string]string{"LANGUAGE": "ja"}, En},
		{"LC_TIME is not read", map[string]string{"LC_TIME": "ja_JP.UTF-8"}, En},
		{"a NUL does not make ja", map[string]string{"LANG": "ja\x00_JP"}, En},
		{"full-width ja", map[string]string{"LANG": "ｊａ_JP"}, En},
	} {
		for _, setting := range []string{"", "auto", "AUTO", "fr", " "} {
			if got := Detect(env(c.env), setting); got != c.want {
				t.Errorf("%s (setting %q): Detect = %v, want %v", c.name, setting, got, c.want)
			}
		}
	}
}

// ASAGAO_LANG and the setting only count when they are exactly ja or en: whatever else is
// there (blank, a locale-like name) goes on to the next, and does not decide for itself.
func TestDetectPrecedenceAttack(t *testing.T) {
	for _, c := range []struct {
		name    string
		env     map[string]string
		setting string
		want    Lang
	}{
		{"ASAGAO_LANG blank goes on to the setting", map[string]string{"ASAGAO_LANG": "  ", "LANG": "ja_JP"}, "en", En},
		{"ASAGAO_LANG ja_JP is not ja: the setting", map[string]string{"ASAGAO_LANG": "ja_JP", "LANG": "ja_JP"}, "en", En},
		{"ASAGAO_LANG ja_JP is not ja: the locale", map[string]string{"ASAGAO_LANG": "ja_JP", "LANG": "en_US"}, "auto", En},
		{"ASAGAO_LANG auto goes on", map[string]string{"ASAGAO_LANG": "auto", "LANG": "ja"}, "", Ja},
		{"setting ja_JP is not ja: the locale", map[string]string{"LANG": "en_US"}, "ja_JP", En},
		{"setting JA", map[string]string{"LANG": "en_US"}, " JA ", Ja},
		{"ASAGAO_LANG EN beats everything", map[string]string{"ASAGAO_LANG": "EN", "LC_ALL": "ja_JP"}, "ja", En},
	} {
		if got := Detect(env(c.env), c.setting); got != c.want {
			t.Errorf("%s: Detect = %v, want %v", c.name, got, c.want)
		}
	}
}

// Detect reads only the names it needs and does not touch the process's environment: with
// no getenv answers it is English, and it asks each name at most a few times.
func TestDetectAsksOnlyLocaleNamesAttack(t *testing.T) {
	asked := map[string]int{}
	got := Detect(func(k string) string { asked[k]++; return "" }, "auto")
	if got != En {
		t.Errorf("Detect with nothing set = %v, want English", got)
	}
	for k := range asked {
		switch k {
		case "ASAGAO_LANG", "LC_ALL", "LC_MESSAGES", "LANG":
		default:
			t.Errorf("Detect asked for %q", k)
		}
	}
	// A decision made by ASAGAO_LANG does not look at the locale at all.
	asked = map[string]int{}
	Detect(func(k string) string {
		asked[k]++
		if k == "ASAGAO_LANG" {
			return "ja"
		}
		return ""
	}, "")
	if len(asked) != 1 {
		t.Errorf("Detect asked %v after ASAGAO_LANG decided", asked)
	}
}
