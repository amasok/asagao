package i18n

import "strings"

// Detect decides the display language (design.md chapter 2):
//
//  1. ASAGAO_LANG: ja or en (other values are ignored)
//  2. setting ([ui] language): ja or en; auto and "" go on
//  3. auto: the locale (localeLang)
func Detect(getenv func(string) string, setting string) Lang {
	if l, ok := parseLang(getenv("ASAGAO_LANG")); ok {
		return l
	}
	if l, ok := parseLang(setting); ok {
		return l
	}
	return localeLang(getenv)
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
// Japanese when its language is "ja" (ja, ja_JP.UTF-8, ja-JP, ja.UTF-8,
// ja@x), English otherwise (C, POSIX, en_US.UTF-8, jam_JM) and when none
// is set. LC_CTYPE is not read: it says how to read bytes, not which
// language to speak.
func localeLang(getenv func(string) string) Lang {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(name))
		if v == "" {
			continue
		}
		if lang, _, _ := strings.Cut(strings.ToLower(v), "_"); localeLanguage(lang) == "ja" {
			return Ja
		}
		return En
	}
	return En
}

// localeLanguage is the language part of a locale name already cut at "_":
// what comes before "-", "." or "@".
func localeLanguage(s string) string {
	if i := strings.IndexAny(s, "-.@"); i >= 0 {
		return s[:i]
	}
	return s
}
