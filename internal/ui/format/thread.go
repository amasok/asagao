package format

import (
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// A local thread of an Asana task (Issue #151, design 5 章) as the CLI and the TUI show
// it: each comment is a heading line (who wrote it, when, its gid) and its text, every line
// of which starts with desk.TextBar, so that no text can look like another heading.

// ThreadWho names who wrote a thread comment, on one line.
func ThreadWho(l i18n.Lang, by string) string { return desk.OneLine(DeskActor(l, by)) }

// ThreadWhen is when a thread comment was written (RFC 3339) as 12/03 15:04 in loc; the
// time as it is when it does not parse.
func ThreadWhen(at string, loc *time.Location) string {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return desk.OneLine(termsafe.String(at))
	}
	return t.In(loc).Format("01/02 15:04")
}

// ThreadHeading is the heading line of a thread comment.
func ThreadHeading(l i18n.Lang, by, at, g string, loc *time.Location) string {
	return ThreadWho(l, by) + "  " + ThreadWhen(at, loc) + "  " + desk.OneLine(termsafe.String(g))
}

// ThreadSent says where a thread comment's send to Asana is (Issue #151 段 4, design 7 章):
// state is readmodel.DeskCommentRow.SendState, at and by when and by whom it was sent. ""
// for one never sent.
func ThreadSent(l i18n.Lang, state, at, by string, loc *time.Location) string {
	switch state {
	case "sending":
		return tThreadSending.In(l)
	case "done":
		when := ""
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			when = " " + t.In(loc).Format("15:04")
		}
		who := ""
		if by != "" {
			who = " (" + ThreadWho(l, by) + ")"
		}
		return tThreadSent.F(l, when, who)
	case "maybe":
		return tThreadMaybe.In(l)
	case "returned":
		return tThreadReturned.In(l)
	}
	return ""
}

// NotAuthor says why a comment of author, of a thread (thread) or of a local-only task, was
// not changed (edit) or deleted (design 6 章, Issue #324): only who wrote it changes it.
// One the user wrote in the TUI is said to be the TUI user's, not "あなた": it is read by
// someone else (often an AI, which would take "you" as itself).
func NotAuthor(l i18n.Lang, author string, edit, thread bool) string {
	who := ThreadWho(l, author)
	if author == desk.ByTUI {
		who = tNotAuthorTUI.In(l)
	}
	switch {
	case edit:
		text := tNotAuthorEditTask
		if thread {
			text = tNotAuthorEdit
		}
		s := text.F(l, who)
		if author == desk.ByTUI {
			s += tNotAuthorEditTUI.In(l)
		}
		return s
	case thread:
		return tNotAuthorDel.F(l, who)
	}
	return tNotAuthorDelTask.F(l, who)
}

// ThreadText is the lines of a thread comment's text, each starting with desk.TextBar and
// a space, without terminal control characters (tabs become spaces).
func ThreadText(md string) []string {
	md = strings.ReplaceAll(termsafe.String(md), "\r\n", "\n")
	md = strings.ReplaceAll(md, "\r", "\n")
	md = strings.NewReplacer(" ", "\n", " ", "\n", "\u0085", "\n").Replace(md) // line breaks of their own: a bar too
	md = strings.ReplaceAll(md, "\t", "    ")
	lines := strings.Split(strings.TrimRight(md, "\n"), "\n")
	for i, l := range lines {
		lines[i] = desk.TextBar + " " + l
	}
	return lines
}
