package richtext

import (
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What a screen that is read to decide something (an approval's) shows of a rich text: its
// Markdown with the people mentioned by name, and whether the plain text sent along says
// anything else.

// maxTwin is the longest rich text Twin reads back: a longer one is said to differ.
const maxTwin = 256 << 10

// Twin reports whether the Markdown htmlText is shown as (ToEditableMarkdown) says all of
// htmlText and of plain, the plain text beside it: written again for the target, it makes
// both, to the letter. Then plain need not be shown too. Whatever the Markdown does not
// keep, or plain says on its own, makes it false.
//
// The rich text has only the gid of whom it mentions, the plain one what the writer called
// them: the name people (gid → name) has for the gid is the same, any other is not.
func (t Target) Twin(people map[string]string, htmlText, plain string) bool {
	if htmlText == "" {
		return plain == ""
	}
	if len(htmlText) > maxTwin || len(plain) > maxTwin {
		return false
	}
	md, ok := ToEditableMarkdownMax(htmlText, 2*maxTwin)
	if !ok || t.FromMarkdown(md) != htmlText {
		return false
	}
	if t.PlainFromMarkdown(md) == plain {
		return true
	}
	md, ok = convertNaming(htmlText, true, nil, 2*maxTwin, func(g string) string {
		if people[g] == "" {
			return ""
		}
		return "[" + escape("@"+people[g], false) + "](" + mentionScheme + g + ")"
	})
	return ok && t.FromMarkdown(md) == htmlText && t.PlainFromMarkdown(md) == plain
}

// Kept reports whether the Markdown htmlText is shown as says all of it: written again for
// one of the targets, it makes htmlText to the letter.
func Kept(htmlText string) bool {
	if htmlText == "" {
		return true
	}
	if len(htmlText) > maxTwin {
		return false
	}
	md, ok := ToEditableMarkdownMax(htmlText, 2*maxTwin)
	return ok && slices.ContainsFunc([]Target{TaskNotes, Comment, StatusUpdate}, func(t Target) bool { return t.FromMarkdown(md) == htmlText })
}

// Source is a text as Asana or an entry has it: rich, or only plain (HTML "").
type Source struct{ HTML, Plain string }

// markdown is s as Markdown, each mention as as writes it ("" as ToEditableMarkdown does).
func (s Source) markdown(as func(gid string) string) string {
	if s.HTML == "" {
		return s.Plain
	}
	md, ok := convertNaming(s.HTML, true, nil, 2*maxTwin, as)
	if !ok { // (Markdown far longer than it: the HTML as it is)
		return s.HTML
	}
	return md
}

// named is s as Markdown, whom it mentions by their names of names: with the gid too
// where the text goes on at once, so that it is not read as the rest of a longer name.
func (s Source) named(names map[string]string) string {
	if strings.Contains(s.HTML, "\x00") {
		return s.markdown(nil)
	}
	md := s.markdown(func(g string) string {
		if names[g] == "" {
			return ""
		}
		return "\x00" + g + "\x00"
	})
	if s.HTML == "" {
		return md
	}
	parts := strings.Split(md, "\x00") // (text, gid, text, gid, …, text)
	for i := 1; i+1 < len(parts); i += 2 {
		g := parts[i]
		parts[i] = names[g]
		if r, _ := utf8.DecodeRuneInString(parts[i+1]); parts[i+1] != "" && !unicode.IsSpace(r) && !unicode.IsPunct(r) {
			parts[i] += " (" + g + ")"
		}
	}
	return strings.Join(parts, "")
}

// ShownPair is a text before and after a change as Markdown to be read, not to be written
// back: a mention is @name when people (gid → name) has the name, else
// [@gid](asana:user:gid) as ToEditableMarkdown writes it. So it stays when the name could
// be taken for something else: another person's name starts with it, or one of the texts
// says @name without mentioning anyone. In after, only those of listed, whom the screen
// names with their gid beside the text, are shown by name.
func ShownPair(people map[string]string, listed []string, before, after Source) (b, a string) {
	names := mentionNames(people, before, after)
	b = before.named(names)
	maps.DeleteFunc(names, func(g, _ string) bool { return !slices.Contains(listed, g) })
	return b, after.named(names)
}

// mentionNames are the names of people that mean one person in texts, as "@name", by gid.
func mentionNames(people map[string]string, texts ...Source) map[string]string {
	named := map[string]string{}
	for g, n := range people {
		if n = strings.Join(strings.Fields(n), " "); n != "" {
			named[g] = "@" + n
		}
	}
	if len(named) == 0 {
		return nil
	}
	var b strings.Builder // what the texts say besides their mentions
	for _, s := range texts {
		b.WriteString(s.markdown(func(string) string { return "\x00" }))
		b.WriteByte(0)
	}
	said := b.String()
	out := map[string]string{}
	for g, n := range named {
		clash := strings.Contains(said, n) || strings.Contains(said, escape(n, false))
		for other, o := range named {
			clash = clash || other != g && strings.HasPrefix(o, n)
		}
		if !clash {
			out[g] = n
		}
	}
	return out
}
