package i18n

import "strings"

// Detect decides the display language (design.md chapter 2):
//
//  1. ASAGAO_LANG: ja or en (other values are ignored)
//  2. setting ([ui] language): ja or en; auto and "" go on
//  3. auto
//
// While the text is being moved to pairs (stages 1–13 of the i18n change),
// auto means Japanese, so the locale alone never shows half-English
// screens. Stage 14 makes auto follow the locale (localeLang).
func Detect(getenv func(string) string, setting string) Lang {
	return detect(getenv, setting, autoJa)
}

func autoJa(func(string) string) Lang { return Ja }

func detect(getenv func(string) string, setting string, auto func(func(string) string) Lang) Lang {
	if l, ok := parseLang(getenv("ASAGAO_LANG")); ok {
		return l
	}
	if l, ok := parseLang(setting); ok {
		return l
	}
	return auto(getenv)
}

// parseLang reads "ja" or "en" (case and spaces ignored).
func parseLang(s string) (Lang, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ja":
		return Ja, true
	case "en":
		return En, true
	}
	return Ja, false
}

// localeLang follows the first non-empty of LC_ALL, LC_MESSAGES and LANG:
// Japanese when it starts with "ja" (ja, ja_JP.UTF-8, ja-JP), English
// otherwise (C, POSIX, en_US.UTF-8) and when none is set.
func localeLang(getenv func(string) string) Lang {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(v), "ja") {
			return Ja
		}
		return En
	}
	return En
}
