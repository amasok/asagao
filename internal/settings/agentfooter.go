package settings

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The line of [write] agent_comment_footer (Issue #248, openspec agent-comment-footer
// design.md 1 章): one line of characters that show, at most MaxAgentFooter of them.

// MaxAgentFooter is the most characters (runes) of the footer, without the spaces around it.
const MaxAgentFooter = 200

// AgentFooterBy is what is replaced with the writer's name in the footer (at most once).
const AgentFooterBy = "{by}"

// footerSpaces are the only spaces the footer may have, and what AgentFooter trims.
// (U+0020 and U+3000, by number so that the source shows no invisible character).
var footerSpaces = " " + string(ideographicSp)

const (
	zwj           = rune(0x200D)
	vs15          = rune(0xFE0E)
	vs16          = rune(0xFE0F)
	brailleBlank  = rune(0x2800)
	ideographicSp = rune(0x3000)
)

// CheckAgentFooter checks the value of [write] agent_comment_footer as written (before the
// spaces around it are trimmed): only characters that show (CheckAgentFooter's table in
// design.md 1 章), at most MaxAgentFooter of them once trimmed, and "{by}" at most once with
// no other "{" or "}". The error names the character as U+XXXX and where it is, never the
// character itself (it may be one that disturbs a terminal).
func CheckAgentFooter(s string) error {
	const name = "write.agent_comment_footer"
	if err := checkShown(name, s); err != nil {
		return err
	}
	rest := strings.Replace(s, AgentFooterBy, "", 1)
	if strings.ContainsAny(rest, "{}") {
		return fmt.Errorf("%s: only one %s may be written, and no other { or }", name, AgentFooterBy)
	}
	if n := utf8.RuneCountInString(strings.Trim(s, footerSpaces)); n > MaxAgentFooter {
		return fmt.Errorf("%s: %d characters (at most %d)", name, n, MaxAgentFooter)
	}
	return nil
}

// The most words of [local] send_warn_words, and characters (runes) of one, without the
// spaces around it.
const (
	MaxSendWarnWords    = 50
	MaxSendWarnWordSize = 40
)

// CheckSendWarnWords checks [local] send_warn_words (Issue #328): at most MaxSendWarnWords,
// each of at most MaxSendWarnWordSize characters that show, as CheckAgentFooter's, and none
// empty. The error says which word, and never shows it.
func CheckSendWarnWords(words []string) error {
	const name = "local.send_warn_words"
	if len(words) > MaxSendWarnWords {
		return fmt.Errorf("%s: %d words (at most %d)", name, len(words), MaxSendWarnWords)
	}
	for i, w := range words {
		at := fmt.Sprintf("%s: word %d", name, i+1)
		if err := checkShown(at, w); err != nil {
			return err
		}
		switch n := utf8.RuneCountInString(strings.Trim(w, footerSpaces)); {
		case n == 0:
			return fmt.Errorf("%s is empty", at)
		case n > MaxSendWarnWordSize:
			return fmt.Errorf("%s: %d characters (at most %d)", at, n, MaxSendWarnWordSize)
		}
	}
	return nil
}

// checkShown refuses s (the setting name) with a character that does not show
// (footerRuneOK), or not UTF-8.
func checkShown(name, s string) error {
	if !utf8.ValidString(s) {
		n := 1
		for i := 0; i < len(s); n++ {
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size <= 1 {
				return fmt.Errorf("%s: invalid UTF-8 at character %d", name, n)
			}
			i += size
		}
	}
	rs := []rune(s)
	for i := range rs {
		if !footerRuneOK(rs, i) {
			return fmt.Errorf("%s: U+%04X at character %d is not allowed (no line breaks, control, direction or invisible characters)",
				name, rs[i], i+1)
		}
	}
	return nil
}

// CleanAgentFooter is s (a footer with the writer's name put in it) with what
// CheckAgentFooter refuses taken out, cut to MaxAgentFooter characters, without the spaces
// around it: the name is the client's own, so the line is cleaned, not refused (a name does
// not stop a write). Braces are kept (the name put in has none).
func CleanAgentFooter(s string) string {
	rs := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r != utf8.RuneError || size > 1 {
			rs = append(rs, r)
		}
		i += size
	}
	rs = cleanFooterRunes(rs)
	if len(rs) > MaxAgentFooter {
		rs = cleanFooterRunes(rs[:MaxAgentFooter]) // a cut end may leave a lone U+200D
	}
	return strings.Trim(string(rs), footerSpaces)
}

// cleanFooterRunes drops the runes footerRuneOK refuses until none is left (dropping one
// may leave its neighbour without what it needs, as a U+200D after a dropped symbol).
func cleanFooterRunes(rs []rune) []rune {
	for {
		out := rs[:0:0]
		for i := range rs {
			if footerRuneOK(rs, i) {
				out = append(out, rs[i])
			}
		}
		if len(out) == len(rs) {
			return out
		}
		rs = out
	}
}

// footerRuneOK reports whether rs[i] may be in the footer, where it is (design.md 1 章).
func footerRuneOK(rs []rune, i int) bool {
	r := rs[i]
	switch r {
	case zwj: // joins two symbols of an emoji: after a symbol (or U+FE0F), before a symbol
		return i > 0 && i+1 < len(rs) && (isSymbol(rs[i-1]) || rs[i-1] == vs16) && unicode.Is(unicode.So, rs[i+1])
	case vs15, vs16: // once, right after a symbol or a keycap's 0-9 # *
		if i == 0 {
			return false
		}
		p := rs[i-1]
		return isSymbol(p) || '0' <= p && p <= '9' || p == '#' || p == '*'
	case brailleBlank:
		return false
	}
	if unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
		return false
	}
	if !unicode.IsGraphic(r) {
		return false
	}
	if unicode.Is(unicode.Zs, r) {
		return r == ' ' || r == ideographicSp
	}
	return true
}

// isSymbol: So or Sk (the skin tones U+1F3FB–U+1F3FF are Sk).
func isSymbol(r rune) bool { return unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) }
