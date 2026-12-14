package app

import (
	"errors"
	"fmt"
	stdhtml "html"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The line at the end of an agent's Asana comments (Issue #248, openspec
// agent-comment-footer design.md 1・3 章): [write] agent_comment_footer, with "{by}" filled
// with the writer's name, added after the Markdown is converted, as plain text.

var (
	// ErrFooterUnread refuses an agent's Asana comment while the settings cannot be read:
	// it would go without the footer (the error wraps it and says why).
	ErrFooterUnread = errors.New("the settings cannot be read")
	// errCommentEmpty is a comment with nothing but the footer (or nothing at all).
	errCommentEmpty = i18n.Errorf(tCommentEmptyPlan)
)

var tFooterUnread = i18n.New("設定を読めないため、コメントを書きません ([write] agent_comment_footer を付けずに送ることになるため): %w",
	"the settings cannot be read, so the comment is not written (it would go without [write] agent_comment_footer): %w")

// footerUnread is ErrFooterUnread for err, the settings' error.
func footerUnread(err error) error {
	return worded(ErrFooterUnread, i18n.Errorf(tFooterUnread, err),
		fmt.Sprintf("the settings cannot be read, so the comment is not written (it would go without [write] agent_comment_footer): %v", err))
}

// footerLine is the footer raw (as the settings have it, "{by}" not filled in) for writer
// by: "{by}" is by's name (desk.SignatureName), and the line is cleaned again, as the name
// is the client's own. "" when raw is.
func footerLine(raw, by string) string {
	if raw == "" {
		return ""
	}
	return settings.CleanAgentFooter(strings.Replace(raw, settings.AgentFooterBy, desk.SignatureName(by), 1))
}

// readFooter reads the footer for writer by with read (nil: none): "" for a person (the
// settings not read), the filled line for an agent, ErrFooterUnread when they cannot be read.
func readFooter(read func() (string, error), by string) (string, error) {
	if read == nil || !desk.IsAI(by) {
		return "", nil
	}
	raw, err := read()
	if err != nil {
		return "", footerUnread(err)
	}
	return footerLine(raw, by), nil
}

// footedComment converts comment md (Markdown) to Asana's html_text and text, ending with
// line ("": converted as it is). A last line that already is line, as written or as Asana's
// text of it (in emphasis, a link, a quote...), is taken out first, so the comment ends with
// exactly one plain line. A comment with nothing else is refused (errCommentEmpty).
func footedComment(text RichText, md, line string) (html, plain string, err error) {
	if line == "" {
		html, plain = text.Comment(md)
		return html, plain, nil
	}
	md = withoutFooter(text, md, line)
	html, plain = text.Comment(md)
	if strings.TrimSpace(plain) == "" {
		return "", "", errCommentEmpty
	}
	return appendLine(html, plain, line)
}

// withoutFooter is md without its last lines that are line (and the blank lines before them).
// md is split once and walked back, so many such lines cost linear time.
func withoutFooter(text RichText, md, line string) string {
	lines := strings.Split(md, "\n")
	end, cut := len(lines), false // lines[:end] is what is kept
	for {
		k := end - 1
		for k >= 0 && strings.TrimSpace(lines[k]) == "" {
			k--
		}
		if k < 0 {
			break
		}
		last := strings.TrimSpace(lines[k])
		if last != line {
			if _, p := text.Comment(last); strings.TrimSpace(p) != line {
				break
			}
		}
		end, cut = k, true
	}
	if !cut {
		return md
	}
	return strings.TrimRight(strings.Join(lines[:end], "\n"), "\n")
}

// appendLine adds line to a converted comment: after a blank line, as plain text (escaped
// in the html_text, so never a link, emphasis nor mention).
func appendLine(html, plain, line string) (string, string, error) {
	plain = strings.TrimRight(plain, "\n") + "\n\n" + line
	body, ok := strings.CutSuffix(strings.TrimRight(html, "\n"), "</body>")
	if !ok {
		return "", "", fmt.Errorf("the comment's html_text does not end with </body>: %.40q", html)
	}
	return strings.TrimRight(body, "\n") + "\n\n" + stdhtml.EscapeString(line) + "</body>", plain, nil
}
