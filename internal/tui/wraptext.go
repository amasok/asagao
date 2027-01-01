package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// breakHere is put where a line may end in text that has no spaces, and taken out again.
const breakHere = "\u200b"

// notAtStart reports whether a line does not start with r in Japanese.
func notAtStart(r rune) bool {
	switch r {
	case '、', '。', '，', '．', '・', '：', '；', '？', '！', 'ー', '～', '…', '％', '）', '」', '』', '】', '〉', '》', '］', '｝',
		'ぁ', 'ぃ', 'ぅ', 'ぇ', 'ぉ', 'っ', 'ゃ', 'ゅ', 'ょ', 'ゎ', 'ァ', 'ィ', 'ゥ', 'ェ', 'ォ', 'ッ', 'ャ', 'ュ', 'ョ', 'ヮ', 'ヵ', 'ヶ',
		'々', '゛', '゜', 'ゝ', 'ゞ', 'ヽ', 'ヾ':
		return true
	}
	return false
}

// notAtEnd reports whether a line does not end with r in Japanese.
func notAtEnd(r rune) bool {
	switch r {
	case '（', '「', '『', '【', '〈', '《', '［', '｛':
		return true
	}
	return false
}

// breaksBetween reports whether a line may end between a and b, two characters (grapheme
// clusters) side by side, where there is no space: one of them is wide, and neither is
// one that stays with the other.
func breaksBetween(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	wideA, wideB := isWide(a), isWide(b)
	if !wideA && !wideB {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(a)
	next, _ := utf8.DecodeRuneInString(b)
	switch {
	case next == ' ' || r == ' ' || r == '\n' || next == '\n',
		notAtStart(next) || notAtEnd(r),
		!wideB && strings.ContainsRune(")]},.!?:;", next),
		!wideA && strings.ContainsRune("([{", r),
		ansi.StringWidth(b) == 0 && next != '\x1b':
		return false
	}
	return true
}

// wrapText is ansi.Wrap for text that may be Japanese: a line may end between two
// characters of it too, not only at a space, which leaves lines half empty.
func wrapText(s string, limit int, breakpoints string) string {
	var b strings.Builder
	any := false
	last := ""
	for rest := s; rest != ""; {
		c, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(c):]
		if breaksBetween(last, c) {
			b.WriteString(breakHere)
			any = true
		}
		b.WriteString(c)
		last = c
	}
	if !any {
		return ansi.Wrap(s, limit, breakpoints)
	}
	lines := strings.Split(strings.ReplaceAll(ansi.Wrap(b.String(), limit, breakpoints+breakHere), breakHere, ""), "\n")
	for i, l := range lines[:len(lines)-1] { // (the spaces a line was ended at)
		if ansi.StringWidth(l) > limit {
			lines[i] = strings.TrimRight(l, " ")
		}
	}
	return strings.Join(lines, "\n")
}

// isWide reports whether the character c takes two cells.
func isWide(c string) bool {
	r, _ := utf8.DecodeRuneInString(c)
	return r >= 0x1100 && ansi.StringWidth(c) == 2
}
