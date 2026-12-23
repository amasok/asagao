package tui

import (
	"strings"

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

// wrapText is ansi.Wrap for text that may be Japanese: a line may end between two
// characters of it too, not only at a space, which leaves lines half empty.
func wrapText(s string, limit int, breakpoints string) string {
	runes := []rune(s)
	var b strings.Builder
	any := false
	for i, r := range runes {
		b.WriteRune(r)
		if i+1 == len(runes) {
			break
		}
		next := runes[i+1]
		if !isWide(r) && !isWide(next) || next == ' ' || r == ' ' || r == '\n' || next == '\n' ||
			notAtStart(next) || notAtEnd(r) || !isWide(next) && strings.ContainsRune(")]},.!?:;", next) ||
			!isWide(r) && strings.ContainsRune("([{", r) || ansi.StringWidth(string(next)) == 0 && next != '\x1b' {
			continue
		}
		b.WriteString(breakHere)
		any = true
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

func isWide(r rune) bool { return r >= 0x1100 && ansi.StringWidth(string(r)) == 2 }
