// Package i18n holds the two languages asagao shows text in (Japanese and
// English) and the pairs of text written for both. Only the standard
// library is used, and the environment is read through a getenv function,
// so every layer (domain included) can import it.
//
// A pair is a package variable made with New or NewN; its name is the key:
//
//	var tMenuSync = i18n.New("今すぐ同期", "Sync now")
//	label := tMenuSync.In(m.lang)
//
// See openspec/changes/archive/2026-12-07-i18n/design.md (chapter 3).
package i18n

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Lang is a display language. The zero value is Japanese, so a struct that
// was not given a language (and every test written before #184) stays in
// Japanese.
type Lang int

const (
	Ja Lang = iota
	En
)

// String returns "ja" or "en".
func (l Lang) String() string {
	if l == En {
		return "en"
	}
	return "ja"
}

// Text is a pair of the same message in Japanese and English. Make it only
// with New or NewN (as a package variable).
type Text struct {
	ja, en, enOne string
	plural        bool
}

var (
	registryMu sync.Mutex
	registry   []Text
)

func newText(ja, en string) Text {
	return Text{ja: ja, en: en, enOne: en}
}

func newTextN(ja, enOne, enOther string) Text {
	return Text{ja: ja, en: enOther, enOne: enOne, plural: true}
}

func register(t Text) Text {
	registryMu.Lock()
	registry = append(registry, t)
	registryMu.Unlock()
	return t
}

// New makes a pair and adds it to the registry that Problems checks.
// Call it only in a package variable declaration.
func New(ja, en string) Text {
	return register(newText(ja, en))
}

// NewN makes a pair whose English has a singular (enOne, used when the count
// given to N is 1) and a plural (enOther). Japanese has one form.
func NewN(ja, enOne, enOther string) Text {
	return register(newTextN(ja, enOne, enOther))
}

// In returns the text in l as it is.
func (t Text) In(l Lang) string {
	if l == En {
		return t.en
	}
	return t.ja
}

// F formats the text in l with fmt.Sprintf. Do not use %w here (that is
// for Errorf).
func (t Text) F(l Lang, args ...any) string {
	return fmt.Sprintf(t.In(l), args...)
}

// N is F that picks the English singular when n is 1. n only chooses the
// form; pass the count again in args if the text shows it.
func (t Text) N(l Lang, n int, args ...any) string {
	return fmt.Sprintf(t.form(l, n), args...)
}

// form is the text in l for the count n (the English singular when n is 1).
func (t Text) form(l Lang, n int) string {
	if l == En && n == 1 {
		return t.enOne
	}
	return t.In(l)
}

var current atomic.Int32 // Ja at start

// SetDefault sets the language that Error() uses. Only internal/cli/root.go
// calls it (archtest), and the developers' tool scripts/demodata (-lang).
func SetDefault(l Lang) { current.Store(int32(l)) }

// Default returns the language set by SetDefault (Japanese until then).
func Default() Lang { return Lang(current.Load()) }

var (
	weekdaysJa = [7]string{"日", "月", "火", "水", "木", "金", "土"}
	weekdaysEn = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

// Weekday returns the short name of d ("日" / "Sun").
func Weekday(l Lang, d time.Weekday) string {
	if d < time.Sunday || d > time.Saturday {
		return ""
	}
	if l == En {
		return weekdaysEn[d]
	}
	return weekdaysJa[d]
}

// HasJapanese reports whether s has a hiragana, katakana (U+3040–U+30FF, with
// ・ and ー), CJK ideograph, CJK symbol or punctuation (U+3000–U+303F) or full-width form
// (U+FF00–U+FFEF). Symbols that English text also uses (…, →, ✓) are not
// counted.
func HasJapanese(s string) bool {
	for _, r := range s {
		if isJapanese(r) {
			return true
		}
	}
	return false
}

func isJapanese(r rune) bool {
	switch {
	// The hiragana and katakana blocks as a whole: ・ ー ゛ are in the Common script,
	// not in unicode.Hiragana / Katakana.
	case r >= 0x3000 && r <= 0x30FF, r >= 0xFF00 && r <= 0xFFEF:
		return true
	}
	return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han)
}

// Each calls f with every registered pair, in the order they were registered: the
// Japanese, then the English (both forms of a NewN pair, the singular first). For tests
// that check every text (mcp-tool-prefix, Issue #258).
func Each(f func(ja string, en ...string)) {
	registryMu.Lock()
	list := append([]Text(nil), registry...)
	registryMu.Unlock()
	for _, t := range list {
		if t.plural {
			f(t.ja, t.enOne, t.en)
		} else {
			f(t.ja, t.en)
		}
	}
}

// Problems checks every registered pair (see problems). allowed lists words
// that the English text may quote in Japanese (names of data, such as the
// default desk project name).
func Problems(allowed ...string) []string {
	registryMu.Lock()
	list := append([]Text(nil), registry...)
	registryMu.Unlock()
	return problems(list, allowed)
}

// problems returns one line per mistake: an empty language, Japanese in the
// English text (outside allowed), or arguments that differ in number or
// kind between the languages (and between the two English forms of NewN).
func problems(list []Text, allowed []string) []string {
	var out []string
	for _, t := range list {
		name := t.ja
		if name == "" {
			name = t.en
		}
		add := func(format string, args ...any) {
			out = append(out, fmt.Sprintf("%q: ", name)+fmt.Sprintf(format, args...))
		}
		if t.ja == "" {
			add("the Japanese text is empty")
		}
		if t.en == "" || t.enOne == "" {
			add("the English text is empty")
		}
		for _, en := range []string{t.en, t.enOne} {
			if hasJapaneseOutside(en, allowed) {
				add("the English text %q has Japanese", en)
			}
		}
		ja := argKinds(t.ja)
		if en := argKinds(t.en); ja != en {
			add("arguments differ: Japanese %s, English %s", ja, en)
		}
		if t.plural {
			if one, other := argKinds(t.enOne), argKinds(t.en); one != other {
				add("arguments differ: English singular %s, plural %s", one, other)
			}
		}
	}
	return out
}

func hasJapaneseOutside(s string, allowed []string) bool {
	for _, a := range allowed {
		if a != "" {
			s = strings.ReplaceAll(s, a, "")
		}
	}
	return HasJapanese(s)
}

// ArgCount returns how many arguments format takes (%w counts as one, like
// %v). archtest uses it to check the calls of F, N and Errorf.
func ArgCount(format string) int {
	return len(verbs(format))
}

// argKinds describes the arguments of format, such as "[1:s 2:d]".
func argKinds(format string) string {
	vs := verbs(format)
	parts := make([]string, len(vs))
	for i, k := range vs {
		parts[i] = fmt.Sprintf("%d:%s", i+1, k)
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// verbs returns, for each argument of format (in argument order), the kind
// of verb that uses it. It follows fmt: %[n] moves to argument n, and * takes
// an int argument. An argument used by different kinds gets them joined
// with "|"; an argument never used gets "?".
func verbs(format string) []string {
	kinds := map[int][]string{}
	maxArg := -1
	use := func(i int, k string) {
		for _, have := range kinds[i] {
			if have == k {
				return
			}
		}
		kinds[i] = append(kinds[i], k)
		if i > maxArg {
			maxArg = i
		}
	}
	arg := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			continue
		}
		// flags, width, precision, and argument indexes
		for i < len(format) {
			c := format[i]
			switch {
			case strings.IndexByte("+-# 0.", c) >= 0 || (c >= '0' && c <= '9'):
				i++
				continue
			case c == '[':
				end := strings.IndexByte(format[i:], ']')
				if end < 0 {
					i = len(format)
					continue
				}
				n := 0
				fmt.Sscanf(format[i+1:i+end], "%d", &n)
				if n > 0 {
					arg = n - 1
				}
				i += end + 1
				continue
			case c == '*':
				use(arg, "d")
				arg++
				i++
				continue
			}
			break
		}
		if i >= len(format) {
			break
		}
		use(arg, verbKind(format[i]))
		arg++
	}
	out := make([]string, maxArg+1)
	for i := range out {
		if ks, ok := kinds[i]; ok {
			out[i] = strings.Join(ks, "|")
		} else {
			out[i] = "?"
		}
	}
	return out
}

func verbKind(c byte) string {
	switch c {
	case 's', 'q', 'v':
		return "s"
	case 'd', 'c', 'U', 'b', 'o', 'O':
		return "d"
	case 'e', 'E', 'f', 'F', 'g', 'G':
		return "f"
	default: // w, x, X, t, p and unknown verbs are their own kind
		return string(c)
	}
}
