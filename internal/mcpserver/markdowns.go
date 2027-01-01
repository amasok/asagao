package mcpserver

import (
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
)

// A rich text can be hundreds of times as long as Markdown (many lines in a deep quote,
// Issue #427). In one answer each text may be markdownGrowth times as long as it is in
// Asana, which is more than ordinary ones take, and what is over that comes out of the
// markdownExtra bytes they all share.
const (
	markdownGrowth = 8
	markdownExtra  = 256 << 10 // (each ">" is 6 bytes in the answer's JSON)
)

// markdowns makes the texts of one answer editable Markdown. One that is too long is left
// out whole, never cut (the agent may write it back), and note says so.
type markdowns struct {
	extra int      // what is left of markdownExtra
	left  []string // the fields left out
}

func newMarkdowns() *markdowns { return &markdowns{extra: markdownExtra} }

// editableMarkdown is markdowns.text without the bound, for app.AskText, which cuts the whole
// text it makes to its own size (and says so).
func editableMarkdown(htmlText, plain string) string {
	if htmlText != "" {
		return richtext.ToEditableMarkdown(richtext.SafeHTML(htmlText))
	}
	return richtext.PlainToEditableMarkdown(plain)
}

// text is rich text (or plain text) as Markdown that update_task accepts back; field is what
// note calls it.
func (m *markdowns) text(field, htmlText, plain string) string {
	if htmlText == "" {
		return richtext.PlainToEditableMarkdown(plain)
	}
	return m.within(field, htmlText, richtext.ToEditableMarkdownMax)
}

// brief is a brief's body as editable Markdown (asana-html blocks kept).
func (m *markdowns) brief(field, htmlText, text string) string {
	if htmlText == "" {
		return richtext.PlainToEditableMarkdown(text)
	}
	return m.within(field, htmlText, richtext.BriefToEditableMarkdownMax)
}

func (m *markdowns) within(field, htmlText string, convert func(string, int) (string, bool)) string {
	free := markdownGrowth * len(htmlText)
	md, ok := convert(richtext.SafeHTML(htmlText), free+m.extra)
	if !ok {
		m.left = append(m.left, field)
		return ""
	}
	m.extra -= max(0, len(md)-free)
	return md
}

// note is note with the fields left out, if any.
func (m *markdowns) note(l i18n.Lang, note string) string {
	if len(m.left) == 0 {
		return note
	}
	return addNote(note, tNoteMarkdownTooLong.F(l, strings.Join(m.left, ", ")))
}
